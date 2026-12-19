// Package release talks to the GitHub releases API and downloads release
// assets. Both self-update and `proton download` use it.
package release

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"time"
)

// Asset is a file attached to a release.
type Asset struct {
	Name               string `json:"name"`
	ContentType        string `json:"content_type"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

// Release is the subset of GitHub's release object steamy uses. The struct
// tags tell encoding/json which JSON field fills which Go field.
type Release struct {
	ID          int64     `json:"id"`
	TagName     string    `json:"tag_name"`
	PublishedAt time.Time `json:"published_at"`
	Body        string    `json:"body"`
	HTMLURL     string    `json:"html_url"`
	Assets      []Asset   `json:"assets"`
}

// FindAsset returns the asset with the given name.
func (r *Release) FindAsset(name string) (Asset, bool) {
	for _, a := range r.Assets {
		if a.Name == name {
			return a, true
		}
	}
	return Asset{}, false
}

// Client fetches release information. The zero value is not usable; use
// NewClient.
type Client struct {
	HTTP    *http.Client
	BaseURL string // https://api.github.com, overridden in tests
}

// NewClient returns a Client for api.github.com.
func NewClient(httpClient *http.Client) *Client {
	return &Client{HTTP: httpClient, BaseURL: "https://api.github.com"}
}

// Latest returns the latest stable release (no drafts or pre-releases).
func (c *Client) Latest(ctx context.Context, owner, repo string) (*Release, error) {
	var r Release
	if err := c.getJSON(ctx, fmt.Sprintf("%s/repos/%s/%s/releases/latest", c.BaseURL, owner, repo), &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// Newest returns the most recently published release, pre-releases included.
// Proton GE sometimes ships release candidates this way.
func (c *Client) Newest(ctx context.Context, owner, repo string) (*Release, error) {
	var rs []Release
	if err := c.getJSON(ctx, fmt.Sprintf("%s/repos/%s/%s/releases", c.BaseURL, owner, repo), &rs); err != nil {
		return nil, err
	}
	if len(rs) == 0 {
		return nil, fmt.Errorf("%s/%s has no releases", owner, repo)
	}
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].PublishedAt.After(rs[j].PublishedAt) })
	return &rs[0], nil
}

func (c *Client) getJSON(ctx context.Context, url string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "steamy")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	// defer runs when the function returns, however it returns: the Go way
	// to make sure the response body is always closed.
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(v)
}
