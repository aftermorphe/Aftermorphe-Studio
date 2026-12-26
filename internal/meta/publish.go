package meta

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Instagram content publishing: create a container per image or video (a
// carousel container for several), wait until Meta has fetched the media,
// then publish. Media must be at public URLs and images must be JPEG.

// MediaItem is one image or video to post.
type MediaItem struct {
	URL   string
	Video bool
}

// Post is what to publish.
type Post struct {
	Caption string
	Items   []MediaItem // 1 image, 1 video (reel) or 2–10 for a carousel
	Story   bool        // post a single item as a story
	AI      bool        // label as AI-generated (Meta's "AI info")
	// A reel's cover: an image (CoverURL, a public JPEG) or a frame of the
	// video (ThumbOffset, milliseconds in). Neither: Instagram picks.
	CoverURL    string
	ThumbOffset int
}

// Published is the result.
type Published struct {
	ID        string `json:"id"`
	Permalink string `json:"permalink"`
}

// PollEvery and PollFor control how long Publish waits for a container.
var (
	PollEvery = 3 * time.Second
	PollFor   = 4 * time.Minute
)

// MaxCaption is Instagram's caption limit.
const MaxCaption = 2200

// Kind describes how a post will be published.
func (p Post) Kind() string {
	switch {
	case len(p.Items) > 1:
		return "carousel"
	case p.Story:
		return "story"
	case len(p.Items) == 1 && p.Items[0].Video:
		return "reel"
	default:
		return "image"
	}
}

// Check reports what's wrong with a post before anything is sent.
func (p Post) Check() error {
	switch {
	case len(p.Items) == 0:
		return errors.New("add at least one image or video")
	case len(p.Items) > 10:
		return errors.New("a carousel holds at most 10 images or videos")
	case len([]rune(p.Caption)) > MaxCaption:
		return fmt.Errorf("the caption is %d characters; Instagram allows %d", len([]rune(p.Caption)), MaxCaption)
	case p.Story && len(p.Items) > 1:
		return errors.New("a story takes one image or video")
	}
	if n := strings.Count(p.Caption, "#"); n > 30 {
		return fmt.Errorf("the caption has %d hashtags; Instagram allows 30", n)
	}
	return nil
}

func (c *Client) container(ctx context.Context, igID string, v url.Values) (string, error) {
	var r struct{ ID string }
	if err := c.post(ctx, igID+"/media", v, &r); err != nil {
		return "", err
	}
	if r.ID == "" {
		return "", errors.New("Meta didn't return a media container")
	}
	return r.ID, nil
}

// waitReady polls a container until Meta has processed its media.
func (c *Client) waitReady(ctx context.Context, id string) error {
	deadline := time.Now().Add(PollFor)
	for {
		var r struct {
			Status     string `json:"status_code"`
			StatusText string `json:"status"`
		}
		if err := c.get(ctx, id, url.Values{"fields": {"status_code,status"}}, &r); err != nil {
			return err
		}
		switch r.Status {
		case "FINISHED", "PUBLISHED", "":
			return nil
		case "ERROR", "EXPIRED":
			msg := strings.TrimSpace(r.StatusText)
			if msg == "" {
				msg = r.Status
			}
			return fmt.Errorf("Instagram couldn't use the media: %s", msg)
		}
		if time.Now().After(deadline) {
			return errors.New("Instagram is still processing the video; try publishing again in a few minutes")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(PollEvery):
		}
	}
}

func item(it MediaItem, v url.Values) url.Values {
	if it.Video {
		v.Set("video_url", it.URL)
	} else {
		v.Set("image_url", it.URL)
	}
	return v
}

// Publish posts to an Instagram account the token can publish to.
func (c *Client) Publish(ctx context.Context, igID string, p Post) (Published, error) {
	if err := p.Check(); err != nil {
		return Published{}, err
	}
	base := url.Values{}
	if p.AI {
		base.Set("is_ai_generated", "true")
	}
	clone := func() url.Values {
		v := url.Values{}
		for k, x := range base {
			v[k] = x
		}
		return v
	}
	var id string
	var err error
	switch p.Kind() {
	case "carousel":
		var kids []string
		for _, it := range p.Items {
			v := item(it, url.Values{"is_carousel_item": {"true"}})
			if it.Video {
				v.Set("media_type", "VIDEO")
			}
			kid, err := c.container(ctx, igID, v)
			if err != nil {
				return Published{}, err
			}
			kids = append(kids, kid)
		}
		for _, kid := range kids {
			if err := c.waitReady(ctx, kid); err != nil {
				return Published{}, err
			}
		}
		v := clone()
		v.Set("media_type", "CAROUSEL")
		v.Set("children", strings.Join(kids, ","))
		v.Set("caption", p.Caption)
		id, err = c.container(ctx, igID, v)
	case "story":
		v := item(p.Items[0], clone())
		v.Set("media_type", "STORIES")
		id, err = c.container(ctx, igID, v)
	case "reel":
		v := item(p.Items[0], clone())
		v.Set("media_type", "REELS")
		v.Set("caption", p.Caption)
		if p.CoverURL != "" {
			v.Set("cover_url", p.CoverURL)
		} else if p.ThumbOffset > 0 {
			v.Set("thumb_offset", strconv.Itoa(p.ThumbOffset))
		}
		id, err = c.container(ctx, igID, v)
	default:
		v := item(p.Items[0], clone())
		v.Set("caption", p.Caption)
		id, err = c.container(ctx, igID, v)
	}
	if err != nil {
		return Published{}, err
	}
	if err := c.waitReady(ctx, id); err != nil {
		return Published{}, err
	}
	var r struct{ ID string }
	if err := c.post(ctx, igID+"/media_publish", url.Values{"creation_id": {id}}, &r); err != nil {
		return Published{}, err
	}
	out := Published{ID: r.ID}
	var m struct {
		Permalink string `json:"permalink"`
	}
	if c.get(ctx, r.ID, url.Values{"fields": {"permalink"}}, &m) == nil {
		out.Permalink = m.Permalink
	}
	return out, nil
}

// Limit is today's API publishing usage for an account.
type Limit struct {
	Used  int `json:"used"`
	Total int `json:"total"`
}

// PublishLimit reads how many posts the account published through the API in the last 24 hours.
func (c *Client) PublishLimit(ctx context.Context, igID string) (Limit, error) {
	var r struct {
		Data []struct {
			Usage  int `json:"quota_usage"`
			Config struct {
				Total int `json:"quota_total"`
			} `json:"config"`
		} `json:"data"`
	}
	if err := c.get(ctx, igID+"/content_publishing_limit", url.Values{"fields": {"quota_usage,config"}}, &r); err != nil {
		return Limit{}, err
	}
	l := Limit{Total: 100}
	if len(r.Data) > 0 {
		l.Used = r.Data[0].Usage
		if r.Data[0].Config.Total > 0 {
			l.Total = r.Data[0].Config.Total
		}
	}
	return l, nil
}

// Profile is an Instagram account's public numbers.
type Profile struct {
	ID        string `json:"id"`
	Username  string `json:"username"`
	Name      string `json:"name"`
	Followers int    `json:"followers"`
	Posts     int    `json:"posts"`
	Picture   string `json:"picture,omitempty"`
}

// Profile reads an account the token can see.
func (c *Client) Profile(ctx context.Context, igID string) (Profile, error) {
	var r struct {
		ID        string `json:"id"`
		Username  string `json:"username"`
		Name      string `json:"name"`
		Followers int    `json:"followers_count"`
		Media     int    `json:"media_count"`
		Picture   string `json:"profile_picture_url"`
	}
	if err := c.get(ctx, igID, url.Values{"fields": {"id,username,name,followers_count,media_count,profile_picture_url"}}, &r); err != nil {
		return Profile{}, err
	}
	return Profile{ID: r.ID, Username: r.Username, Name: r.Name, Followers: r.Followers, Posts: r.Media, Picture: r.Picture}, nil
}

// Slide is one image or video of a published post.
type Slide struct {
	Type string `json:"media_type"`
	URL  string `json:"media_url"`
}

// Slides lists a post's images and videos in order (one for a single post).
func (c *Client) Slides(ctx context.Context, mediaID string) ([]Slide, error) {
	var one struct {
		Slide
		Children struct {
			Data []Slide `json:"data"`
		} `json:"children"`
	}
	if err := c.get(ctx, mediaID, url.Values{"fields": {"media_type,media_url,children{media_type,media_url}"}}, &one); err != nil {
		return nil, err
	}
	if len(one.Children.Data) > 0 {
		return one.Children.Data, nil
	}
	return []Slide{one.Slide}, nil
}
