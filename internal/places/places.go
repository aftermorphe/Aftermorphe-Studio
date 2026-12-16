// Package places searches Google Maps for businesses with the Places API
// (New) Text Search. Asking for phone and website bills the request at the
// Text Search Enterprise rate, so callers keep searches small.
package places

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client calls the Places API with an API key.
type Client struct {
	Key  func() string
	Base string // tests; default https://places.googleapis.com/v1
	HTTP *http.Client
}

// Configured reports whether a key is set.
func (c *Client) Configured() bool {
	return c != nil && c.Key != nil && strings.TrimSpace(c.Key()) != ""
}

// Place is one business found.
type Place struct {
	ID       string  `json:"placeId"`
	Name     string  `json:"name"`
	Address  string  `json:"address"`
	Phone    string  `json:"phone"`
	Website  string  `json:"website"`
	Rating   float64 `json:"rating"`
	Reviews  float64 `json:"reviews"`
	MapsURL  string  `json:"maps"`
	Business string  `json:"status"`
}

// ErrNoKey means no Google Maps key is set.
var ErrNoKey = errors.New("add a Google Maps API key in Connections → API keys → Google Maps")

const fields = "places.id,places.displayName,places.formattedAddress,places.nationalPhoneNumber,places.internationalPhoneNumber,places.websiteUri,places.rating,places.userRatingCount,places.googleMapsUri,places.businessStatus,nextPageToken"

// Search runs a text search ("gyms in Ahmedabad") and returns up to max
// operating businesses (max ≤ 60: Google returns at most 3 pages of 20).
func (c *Client) Search(ctx context.Context, query string, max int) ([]Place, error) {
	if !c.Configured() {
		return nil, ErrNoKey
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("type what to search for, like “gyms in Ahmedabad”")
	}
	if max <= 0 || max > 60 {
		max = 60
	}
	base := strings.TrimRight(c.Base, "/")
	if base == "" {
		base = "https://places.googleapis.com/v1"
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	var out []Place
	token := ""
	for page := 0; page < 3 && len(out) < max; page++ {
		body := map[string]any{"textQuery": query, "pageSize": min(20, max-len(out)+5), "languageCode": "en", "regionCode": "IN"}
		if token != "" {
			body["pageToken"] = token
		}
		b, _ := json.Marshal(body)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/places:searchText", bytes.NewReader(b))
		if err != nil {
			return out, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Goog-Api-Key", strings.TrimSpace(c.Key()))
		req.Header.Set("X-Goog-FieldMask", fields)
		res, err := hc.Do(req)
		if err != nil {
			return out, fmt.Errorf("couldn't reach Google Maps: %w", err)
		}
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
		_ = res.Body.Close()
		if res.StatusCode != http.StatusOK {
			var e struct {
				Error struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			_ = json.Unmarshal(raw, &e)
			msg := e.Error.Message
			if msg == "" {
				msg = res.Status
			}
			return out, fmt.Errorf("Google Maps: %s", msg)
		}
		var r struct {
			Places []struct {
				ID   string `json:"id"`
				Name struct {
					Text string `json:"text"`
				} `json:"displayName"`
				Address  string  `json:"formattedAddress"`
				Phone    string  `json:"nationalPhoneNumber"`
				Intl     string  `json:"internationalPhoneNumber"`
				Website  string  `json:"websiteUri"`
				Rating   float64 `json:"rating"`
				Reviews  float64 `json:"userRatingCount"`
				Maps     string  `json:"googleMapsUri"`
				Business string  `json:"businessStatus"`
			} `json:"places"`
			Next string `json:"nextPageToken"`
		}
		if err := json.Unmarshal(raw, &r); err != nil {
			return out, errors.New("Google Maps sent an answer Studio couldn't read")
		}
		for _, p := range r.Places {
			if p.Business != "" && p.Business != "OPERATIONAL" {
				continue
			}
			ph := p.Intl
			if ph == "" {
				ph = p.Phone
			}
			out = append(out, Place{ID: p.ID, Name: p.Name.Text, Address: p.Address, Phone: ph, Website: p.Website,
				Rating: p.Rating, Reviews: p.Reviews, MapsURL: p.Maps, Business: p.Business})
			if len(out) >= max {
				break
			}
		}
		if r.Next == "" {
			break
		}
		token = r.Next
	}
	return out, nil
}
