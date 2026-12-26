package google

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Resumable uploads send a large file to Drive in pieces, so no single
// request to Studio is bigger than one piece (Cloud Run refuses requests over
// 32 MB). StartUpload opens a session; UploadChunk sends each piece in order;
// UploadStatus asks how much has arrived, to carry on after a dropped piece.

// ChunkSize is a multiple of 256 KiB, as Drive requires for every piece but the last.
const ChunkSize = 8 << 20

// StartUpload opens a resumable upload of size bytes into folder and returns
// the session URL to send the pieces to.
func (c *Client) StartUpload(ctx context.Context, folder, name, mimeType string, size int64) (string, error) {
	c.init()
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	meta, _ := json.Marshal(map[string]any{"name": name, "parents": []string{folder}})
	res, err := c.send(ctx, http.MethodPost, c.UploadURL+"/files?uploadType=resumable&fields="+url.QueryEscape(fileFields), bytes.NewReader(meta), int64(len(meta)), map[string]string{
		"Content-Type":            "application/json; charset=UTF-8",
		"X-Upload-Content-Type":   mimeType,
		"X-Upload-Content-Length": strconv.FormatInt(size, 10),
	})
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if err := apiErr(res); err != nil {
		return "", err
	}
	loc := res.Header.Get("Location")
	if !c.sessionURL(loc) {
		return "", errors.New("google: Drive didn't open an upload session")
	}
	return loc, nil
}

// sessionURL reports whether u is an upload session on Drive's upload host,
// so a session can't point Studio's requests anywhere else.
func (c *Client) sessionURL(u string) bool {
	_, ok := c.sessionTarget(u)
	return ok
}

var uploadIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,512}$`)

// sessionTarget rebuilds a session URL from its upload id on Drive's own
// upload address, after checking the id is only letters, digits, - and _.
func (c *Client) sessionTarget(u string) (string, bool) {
	c.init()
	base, err1 := url.Parse(c.UploadURL)
	s, err2 := url.Parse(u)
	if err1 != nil || err2 != nil || s.Scheme != base.Scheme || s.Host != base.Host || s.Path != base.Path+"/files" {
		return "", false
	}
	id := s.Query().Get("upload_id")
	if !uploadIDRe.MatchString(id) {
		return "", false
	}
	return c.UploadURL + "/files?uploadType=resumable&upload_id=" + id, true
}

// UploadChunk sends n bytes starting at offset of a total-byte file. It
// returns the offset Drive expects next, and the file once the last piece is in.
func (c *Client) UploadChunk(ctx context.Context, session string, offset, total int64, data io.Reader, n int64) (int64, *File, error) {
	target, ok := c.sessionTarget(session)
	if !ok {
		return 0, nil, errors.New("google: not a Drive upload session")
	}
	if n <= 0 || offset < 0 || offset+n > total {
		return 0, nil, errors.New("google: that piece doesn't fit the file")
	}
	res, err := c.send(ctx, http.MethodPut, target, data, n, map[string]string{
		"Content-Range": fmt.Sprintf("bytes %d-%d/%d", offset, offset+n-1, total),
	})
	if err != nil {
		return 0, nil, err
	}
	return readProgress(res)
}

// UploadStatus returns how many bytes of the file Drive has, and the file if
// the upload is already complete.
func (c *Client) UploadStatus(ctx context.Context, session string, total int64) (int64, *File, error) {
	target, ok := c.sessionTarget(session)
	if !ok {
		return 0, nil, errors.New("google: not a Drive upload session")
	}
	res, err := c.send(ctx, http.MethodPut, target, http.NoBody, 0, map[string]string{
		"Content-Range": fmt.Sprintf("bytes */%d", total),
	})
	if err != nil {
		return 0, nil, err
	}
	return readProgress(res)
}

func readProgress(res *http.Response) (int64, *File, error) {
	defer res.Body.Close()
	if res.StatusCode == http.StatusPermanentRedirect { // 308: more to send
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
		// "bytes=0-1048575": the next byte Drive wants is 1048576. No Range: nothing yet.
		rng := strings.TrimPrefix(res.Header.Get("Range"), "bytes=")
		if i := strings.LastIndexByte(rng, '-'); i >= 0 {
			if last, err := strconv.ParseInt(rng[i+1:], 10, 64); err == nil {
				return last + 1, nil, nil
			}
		}
		return 0, nil, nil
	}
	if err := apiErr(res); err != nil {
		return 0, nil, err
	}
	var f File
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&f); err != nil || f.ID == "" {
		return 0, nil, errors.New("google: Drive didn't say what it saved")
	}
	return -1, &f, nil
}

// send makes an authorised request and returns the response unread.
func (c *Client) send(ctx context.Context, method, u string, body io.Reader, n int64, headers map[string]string) (*http.Response, error) {
	c.init()
	tok, _, err := c.accessToken(ctx)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, err
	}
	req.ContentLength = n
	req.Header.Set("Authorization", "Bearer "+tok)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("google: %w", err)
	}
	return res, nil
}

func apiErr(res *http.Response) error {
	if res.StatusCode/100 == 2 {
		return nil
	}
	b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	var e struct {
		Error struct{ Message string } `json:"error"`
	}
	_ = json.Unmarshal(b, &e)
	msg := e.Error.Message
	if msg == "" {
		msg = res.Status
	}
	return &APIError{Status: res.StatusCode, Message: msg}
}

// MediaSource returns a URL and request header that read a Drive file's
// bytes, for ffprobe to look inside a large upload without downloading it all.
func (c *Client) MediaSource(ctx context.Context, id string) (string, string, error) {
	c.init()
	tok, _, err := c.accessToken(ctx)
	if err != nil {
		return "", "", err
	}
	return c.DriveURL + "/files/" + url.PathEscape(id) + "?alt=media", "Authorization: Bearer " + tok + "\r\n", nil
}
