package google

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

var reSheetID = regexp.MustCompile(`/spreadsheets/d/([a-zA-Z0-9_-]{20,})`)

// SheetID takes a Google Sheets link or a bare ID.
func SheetID(s string) string {
	s = strings.TrimSpace(s)
	if m := reSheetID.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	if regexp.MustCompile(`^[a-zA-Z0-9_-]{20,}$`).MatchString(s) {
		return s
	}
	return ""
}

// ErrNoSheetsAccess means the Google connection was made before Studio
// asked for Sheets access.
var ErrNoSheetsAccess = errors.New("Studio can't open your sheets yet: reconnect Google in Connections and allow Google Sheets")

func sheetErr(err error) error {
	var ae *APIError
	if errors.As(err, &ae) {
		switch {
		case ae.Status == http.StatusForbidden && strings.Contains(strings.ToLower(ae.Message), "scope"):
			return ErrNoSheetsAccess
		case ae.Status == http.StatusForbidden:
			return errors.New("the connected Google account can't open that sheet: share it with that account")
		case ae.Status == http.StatusNotFound:
			return errors.New("no sheet at that link")
		case ae.Status == http.StatusBadRequest && strings.Contains(ae.Message, "Unable to parse range"):
			return errors.New("that sheet has no tab with that name")
		}
	}
	return err
}

func quoteTab(tab string) string {
	if tab == "" {
		return ""
	}
	return "'" + strings.ReplaceAll(tab, "'", "''") + "'"
}

// Tabs lists a spreadsheet's tab names.
func (c *Client) Tabs(ctx context.Context, id string) ([]string, error) {
	c.init()
	var r struct {
		Sheets []struct {
			Properties struct {
				Title string `json:"title"`
			} `json:"properties"`
		} `json:"sheets"`
	}
	if err := c.callJSON(ctx, http.MethodGet, c.SheetsURL+"/spreadsheets/"+url.PathEscape(id)+"?fields=sheets.properties.title", nil, &r); err != nil {
		return nil, sheetErr(err)
	}
	var out []string
	for _, s := range r.Sheets {
		out = append(out, s.Properties.Title)
	}
	return out, nil
}

// EnsureTab adds a tab when the spreadsheet doesn't have it.
func (c *Client) EnsureTab(ctx context.Context, id, tab string) error {
	tabs, err := c.Tabs(ctx, id)
	if err != nil {
		return err
	}
	for _, t := range tabs {
		if strings.EqualFold(t, tab) {
			return nil
		}
	}
	err = c.callJSON(ctx, http.MethodPost, c.SheetsURL+"/spreadsheets/"+url.PathEscape(id)+":batchUpdate",
		map[string]any{"requests": []any{map[string]any{"addSheet": map[string]any{"properties": map[string]any{"title": tab}}}}}, nil)
	return sheetErr(err)
}

// ReadSheet returns a tab's rows as text (the first tab when tab is "").
func (c *Client) ReadSheet(ctx context.Context, id, tab string) ([][]string, error) {
	c.init()
	rng := quoteTab(tab)
	if rng == "" {
		tabs, err := c.Tabs(ctx, id)
		if err != nil {
			return nil, err
		}
		if len(tabs) == 0 {
			return nil, errors.New("that spreadsheet has no tabs")
		}
		rng = quoteTab(tabs[0])
	}
	var r struct {
		Values [][]any `json:"values"`
	}
	u := c.SheetsURL + "/spreadsheets/" + url.PathEscape(id) + "/values/" + url.PathEscape(rng) + "?majorDimension=ROWS&valueRenderOption=FORMATTED_VALUE"
	if err := c.callJSON(ctx, http.MethodGet, u, nil, &r); err != nil {
		return nil, sheetErr(err)
	}
	out := make([][]string, len(r.Values))
	for i, row := range r.Values {
		out[i] = make([]string, len(row))
		for j, v := range row {
			out[i][j] = fmt.Sprint(v)
		}
	}
	return out, nil
}

// AppendRows adds rows after the last row of a tab.
func (c *Client) AppendRows(ctx context.Context, id, tab string, rows [][]any) error {
	c.init()
	u := c.SheetsURL + "/spreadsheets/" + url.PathEscape(id) + "/values/" + url.PathEscape(quoteTab(tab)+"!A1") + ":append?valueInputOption=USER_ENTERED&insertDataOption=INSERT_ROWS"
	return sheetErr(c.callJSON(ctx, http.MethodPost, u, map[string]any{"values": rows}, nil))
}

// WriteRows sets rows starting at a 1-based row number (A column).
func (c *Client) WriteRows(ctx context.Context, id, tab string, row int, rows [][]any) error {
	c.init()
	u := c.SheetsURL + "/spreadsheets/" + url.PathEscape(id) + "/values/" + url.PathEscape(fmt.Sprintf("%s!A%d", quoteTab(tab), row)) + "?valueInputOption=USER_ENTERED"
	return sheetErr(c.callJSON(ctx, http.MethodPut, u, map[string]any{"values": rows}, nil))
}

// SheetUpdate is one row to overwrite.
type SheetUpdate struct {
	Row    int // 1-based
	Values []any
}

// UpdateRows overwrites several rows in one request.
func (c *Client) UpdateRows(ctx context.Context, id, tab string, ups []SheetUpdate) error {
	if len(ups) == 0 {
		return nil
	}
	c.init()
	var data []any
	for _, u := range ups {
		data = append(data, map[string]any{"range": fmt.Sprintf("%s!A%d", quoteTab(tab), u.Row), "values": [][]any{u.Values}})
	}
	return sheetErr(c.callJSON(ctx, http.MethodPost, c.SheetsURL+"/spreadsheets/"+url.PathEscape(id)+"/values:batchUpdate",
		map[string]any{"valueInputOption": "USER_ENTERED", "data": data}, nil))
}

// NewSheet is a spreadsheet Studio created.
type NewSheet struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

// CreateSheet makes a spreadsheet with the given tabs and header rows.
// Tabs are created in order; headers may be empty for a tab.
func (c *Client) CreateSheet(ctx context.Context, title string, tabs []string, headers [][]string) (NewSheet, error) {
	c.init()
	var sheets []any
	for _, t := range tabs {
		sheets = append(sheets, map[string]any{"properties": map[string]any{"title": t}})
	}
	var r struct {
		ID  string `json:"spreadsheetId"`
		URL string `json:"spreadsheetUrl"`
	}
	if err := c.callJSON(ctx, http.MethodPost, c.SheetsURL+"/spreadsheets", map[string]any{"properties": map[string]any{"title": title}, "sheets": sheets}, &r); err != nil {
		return NewSheet{}, sheetErr(err)
	}
	if r.URL == "" {
		r.URL = "https://docs.google.com/spreadsheets/d/" + r.ID + "/edit"
	}
	for i, t := range tabs {
		if i >= len(headers) || len(headers[i]) == 0 {
			continue
		}
		row := make([]any, len(headers[i]))
		for j, h := range headers[i] {
			row[j] = h
		}
		if err := c.WriteRows(ctx, r.ID, t, 1, [][]any{row}); err != nil {
			return NewSheet{ID: r.ID, URL: r.URL}, err
		}
	}
	return NewSheet{ID: r.ID, URL: r.URL}, nil
}
