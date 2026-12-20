package emberops

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
)

// ErrNoPerson is what a search of EmberOps answers when nobody is signed in to it: the call is never made as the service account,
// because that account sees what no person asking is entitled to.
var ErrNoPerson = errors.New("emberops: a search needs the signed-in person's own EmberOps sign-in")

// SearchHit is one EmberOps record the person may read.
type SearchHit struct {
	Doctype  string `json:"doctype"`
	Name     string `json:"name"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle"`
	Snippet  string `json:"snippet"`
	// Route is the record's address on the site: the Desk, "/app/<doctype>/<name>", or the University, "/lms/...".
	Route string `json:"route"`
	// Area is "ops" for the Desk and "university" for the LMS; an older addon sends none, which reads as ops.
	Area     string `json:"area"`
	Modified string `json:"modified"`
}

// GlobalSearch finds records across EmberOps for the person on ctx, with their EmberOps permissions: the addon checks every record
// before it is returned. A context with no person on it is refused, never answered from the service account.
func (c *Client) GlobalSearch(ctx context.Context, text string, limit int) ([]SearchHit, error) {
	if UserFrom(ctx) == nil {
		return nil, ErrNoPerson
	}
	q := url.Values{"text": {strings.TrimSpace(text)}, "limit": {strconv.Itoa(limit)}}
	var hits []SearchHit
	if err := c.CallGet(ctx, "emberops_hearth.api.global_search", q, &hits); err != nil {
		return nil, err
	}
	return hits, nil
}
