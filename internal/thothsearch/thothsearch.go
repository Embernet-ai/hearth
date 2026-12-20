// Package thothsearch is Hearth's side of the unified search into Thoth: GET /api/v1/search, asked as the signed-in person with their
// own Vord access token (audience thoth-api), so Thoth applies its own rules to every ticket, reply and article. It is never asked as
// a service account.
package thothsearch

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/emberops"
	"github.com/Embernet-ai/hearth/internal/usearch"
)

// Client searches Thoth.
type Client struct {
	base *url.URL
	hc   *http.Client
}

// New builds a client for the Thoth site at base. An empty or unusable address returns nil, which is "no Thoth on this install".
func New(base string) *Client {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(base), "/"))
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil
	}
	return &Client{base: u, hc: &http.Client{Timeout: 5 * time.Second}}
}

// refused is Thoth turning the person's token down: the session predates the Thoth audience, or the person has no Thoth account.
var refused = usearch.Unavailable("sign in again to search Thoth, or you have no Thoth account")

type answer struct {
	Hits []struct {
		Type, ID, Title, Snippet, URL, Status, Owner, Place, Updated string
	} `json:"hits"`
}

// Search implements usearch.ThothFinder.
func (c *Client) Search(ctx context.Context, text string, limit int) ([]usearch.ThothHit, error) {
	ts := emberops.UserFrom(ctx)
	if ts == nil {
		return nil, emberops.ErrNoPerson
	}
	tok, err := ts.Token(ctx)
	if err != nil {
		return nil, err
	}
	u := *c.base
	u.Path = strings.TrimRight(u.Path, "/") + "/api/v1/search"
	u.RawQuery = url.Values{"q": {text}, "limit": {strconv.Itoa(limit)}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "application/json")
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, refused
	default:
		return nil, fmt.Errorf("thothsearch: Thoth answered %d", resp.StatusCode)
	}
	var a answer
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&a); err != nil {
		return nil, fmt.Errorf("thothsearch: %w", err)
	}
	out := make([]usearch.ThothHit, 0, len(a.Hits))
	for _, h := range a.Hits {
		if !c.ours(h.URL) {
			continue // an address that is not on the Thoth site is dropped, never followed
		}
		t, _ := time.Parse(time.RFC3339, h.Updated)
		out = append(out, usearch.ThothHit{Type: h.Type, ID: h.ID, Title: h.Title, Snippet: h.Snippet, URL: h.URL, Status: h.Status,
			Owner: h.Owner, Place: h.Place, Updated: t})
	}
	return out, nil
}

// ours is whether an address is an https or http page on the Thoth site's own host.
func (c *Client) ours(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Host == c.base.Host && u.Scheme == c.base.Scheme && !strings.ContainsAny(raw, "\n\r\\")
}
