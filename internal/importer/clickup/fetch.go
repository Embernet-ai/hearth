package clickup

// Pulling straight from the API, instead of waiting for somebody to click
// Export.
//
// The file path stays -- an export somebody already has is the fastest way to
// try this, and it works with no credential. But it cannot be the only path.
// An export is a photograph: it is stale the moment it is taken, it covers
// whatever the person happened to select, and re-running the migration means
// asking them to do it again. A token walks the whole workspace and can be run
// twice.
//
// Read-only by construction: every method here is a GET, and there is no
// function in this file that writes to ClickUp. A migration that can modify the
// system it is migrating away from is a migration nobody is willing to rehearse.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// api is ClickUp's v2 base. v3 exists and covers less.
const api = "https://api.clickup.com/api/v2"

// HTTPError is ClickUp answering with something other than 200. It is a type so a caller can tell "this one thing is not
// readable with this key" (403, 404) from "ClickUp is having a bad moment" (5xx), and treat them differently.
type HTTPError struct {
	Path   string
	Status int
	Text   string
}

func (e *HTTPError) Error() string { return fmt.Sprintf("clickup: GET %s returned %s", e.Path, e.Text) }

// Client reads a ClickUp workspace.
type Client struct {
	Token string
	HTTP  *http.Client
	// Archived includes archived folders and lists in the walk.
	Archived bool
	// MinInterval spaces requests out. ClickUp allows 100 a minute, and a pass
	// that reads every task's comments and attachments sits right on it; with
	// 700ms between calls it stays under without leaning on 429 retries.
	MinInterval time.Duration
	// Backoff5xx is the base wait before trying a 5xx again. Zero means eight seconds; a test sets it small.
	Backoff5xx time.Duration
	// Base replaces ClickUp's own address, for a test that serves its own.
	Base string

	mu   sync.Mutex
	last time.Time
}

// retries5xx is how many times a 502, 503 or 504 is tried again.
func (c *Client) retries5xx() int { return 5 }

// backoff5xx is the base wait between those tries, longer on each.
func (c *Client) backoff5xx() time.Duration {
	if c.Backoff5xx > 0 {
		return c.Backoff5xx
	}
	return 8 * time.Second
}

// pace waits until at least MinInterval has passed since the last request.
func (c *Client) pace() {
	if c.MinInterval <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if wait := c.MinInterval - time.Since(c.last); wait > 0 {
		time.Sleep(wait)
	}
	c.last = time.Now()
}

// NewClient returns a client with a timeout that is generous rather than
// absent. A migration reading 167 lists behind a hung connection with no
// deadline is a job that never finishes and never says why.
func NewClient(token string) *Client {
	return &Client{Token: token, HTTP: &http.Client{Timeout: 60 * time.Second}}
}

// List is one ClickUp list, carrying the space it belongs to so the caller can
// decide what its tasks become. The space is the unit people organise by, and
// it is what a per-space kind mapping keys on.
type List struct {
	ID     string
	Name   string
	Space  string
	Folder string
	Tasks  int
}

func (c *Client) get(ctx context.Context, path string, into any) error {
	// The docs API is v3 while everything else is v2, and they differ only in
	// that path segment. A caller asking for "/v3/..." gets it verbatim rather
	// than glued onto the v2 base.
	base := api
	if c.Base != "" {
		base = c.Base
	}
	full := base + path
	if strings.HasPrefix(path, "/v3/") {
		full = strings.TrimSuffix(base, "/v2") + path
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, full, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", c.Token)
	c.pace()

	// One retry, and only for 429. ClickUp rate limits per minute and a
	// workspace walk sits right on that boundary; everything else that fails is
	// reported rather than hidden behind a retry loop that turns a wrong token
	// into a four-minute wait.
	for attempt := 0; ; attempt++ {
		resp, err := c.HTTP.Do(req)
		if err != nil {
			return fmt.Errorf("clickup: GET %s: %w", path, err)
		}
		if resp.StatusCode == http.StatusTooManyRequests && attempt < 3 {
			resp.Body.Close()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt+1) * 10 * time.Second):
			}
			continue
		}
		// ClickUp answers a busy moment with 500, 502, 503 or 504 and the same request works a few seconds later.
		// A read of 220 lists meets a few of those, and each one used to leave a whole list out of the snapshot.
		if (resp.StatusCode == http.StatusInternalServerError || resp.StatusCode == http.StatusBadGateway || resp.StatusCode == http.StatusServiceUnavailable ||
			resp.StatusCode == http.StatusGatewayTimeout) && attempt < c.retries5xx() {
			resp.Body.Close()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt+1) * c.backoff5xx()):
			}
			continue
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusUnauthorized {
			return fmt.Errorf("clickup: the token was refused. A personal token " +
				"starts pk_ and is made at Settings, Apps, API Token")
		}
		if resp.StatusCode != http.StatusOK {
			return &HTTPError{Path: path, Status: resp.StatusCode, Text: resp.Status}
		}
		return json.NewDecoder(resp.Body).Decode(into)
	}
}

// Lists walks the workspace and returns every list in it.
//
// Folderless lists are fetched separately because ClickUp models them
// separately, and a walk that only reads folders silently misses them. In the
// workspace this was written against that would have lost whole spaces.
// Lists walks the workspace.
//
// When Archived is set it walks TWICE and merges, and that is not tidiness:
// ClickUp's `archived` parameter is a FILTER, not an inclusion flag.
// archived=true returns ONLY archived items, so a single walk with it set
// returns no live lists at all -- the first run of this reported "0 lists, 0
// tasks" against a workspace of 167 and would have imported nothing while
// looking like it succeeded.
//
// Deduplicated by list id, because a list can appear in both passes if it is
// archived between them.
func (c *Client) Lists(ctx context.Context) ([]List, error) {
	live, err := c.lists(ctx, false)
	if err != nil || !c.Archived {
		return live, err
	}
	old, err := c.lists(ctx, true)
	if err != nil {
		// The live walk succeeded, so return it rather than losing everything
		// because the archive could not be read.
		return live, nil
	}
	seen := make(map[string]bool, len(live))
	for _, l := range live {
		seen[l.ID] = true
	}
	for _, l := range old {
		if !seen[l.ID] {
			live = append(live, l)
		}
	}
	return live, nil
}

// lists walks the workspace. With archived false it reads the live spaces' live folders and lists. With archived true it
// reads the archived folders and lists of the live spaces and of the archived spaces too: ClickUp's space listing
// with archived=true returns only archived spaces, so walking those alone never reaches an archived folder inside a live
// space (Ops/Sales Support, Embernet, Sales and White Team Projects each hold one).
func (c *Client) lists(ctx context.Context, archived bool) ([]List, error) {
	w, err := c.walk(ctx, archived)
	if err != nil {
		return nil, err
	}
	out := make([]List, 0, len(w.Lists))
	for _, l := range w.Lists {
		out = append(out, List{ID: l.ID, Name: l.Name, Space: l.Space, Folder: l.Folder, Tasks: l.Tasks})
	}
	return out, nil
}

// Walked is one pass over the workspace's hierarchy with ClickUp's own ids: every space and folder seen, and every list
// with the space and folder it sits in. A folder with no lists is still a folder, which is how a customer is kept.
type Walked struct {
	Spaces  []Node
	Folders []Node
	Lists   []WalkedList
}

// WalkedList is a list with where it sits.
type WalkedList struct {
	ID, Name, Space, SpaceID, Folder, FolderID string
	Tasks                                      int
}

// walk reads the hierarchy. See lists for what each pass covers; the customer snapshot uses the same walk, so the two
// cannot disagree about what is in the workspace.
func (c *Client) walk(ctx context.Context, archived bool) (*Walked, error) {
	var teams struct {
		Teams []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"teams"`
	}
	if err := c.get(ctx, "/team", &teams); err != nil {
		return nil, err
	}

	type listJSON struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		TaskCount int    `json:"task_count"`
	}

	out := &Walked{}
	for _, t := range teams.Teams {
		var spaces struct {
			Spaces []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"spaces"`
		}
		if err := c.get(ctx, "/team/"+t.ID+"/space?archived="+boolParam(archived), &spaces); err != nil {
			return nil, err
		}
		// Each space and which variants of its folders and lists to read. A live space gives its archived folders in the
		// archived pass. An archived space gives both its archived folders and its ordinary ones: archiving a space does not
		// archive what is inside it, so Shepherd Boy, Customer Requests, Sales Pipeline and Ember Scrum each hold live folders.
		type target struct {
			ID, Name string
			variants []bool
		}
		var targets []target
		for _, sp := range spaces.Spaces {
			v := []bool{archived}
			if archived {
				v = []bool{true, false}
			}
			targets = append(targets, target{sp.ID, sp.Name, v})
		}
		if archived {
			var live struct {
				Spaces []struct {
					ID   string `json:"id"`
					Name string `json:"name"`
				} `json:"spaces"`
			}
			if err := c.get(ctx, "/team/"+t.ID+"/space?archived=false", &live); err != nil {
				return nil, err
			}
			// A live space is read for its ordinary folders too in this pass, because an archived LIST can sit inside a
			// live folder (Red Team (IT) holds four of them, 37 tasks), and only the folder's list endpoint with
			// archived=true shows it.
			for _, sp := range live.Spaces {
				targets = append(targets, target{sp.ID, sp.Name, []bool{true, false}})
			}
		}
		for _, sp := range targets {
			out.Spaces = append(out.Spaces, Node{ID: sp.ID, Name: strings.TrimSpace(sp.Name), Kind: NodeSpace, Archived: archived})
			for _, variant := range sp.variants {
				var folders struct {
					Folders []struct {
						ID    string     `json:"id"`
						Name  string     `json:"name"`
						Lists []listJSON `json:"lists"`
					} `json:"folders"`
				}
				// A space this token cannot open (a private one) is skipped, not allowed to end the whole walk.
				if err := c.get(ctx, "/space/"+sp.ID+"/folder?archived="+boolParam(variant), &folders); err == nil {
					for _, f := range folders.Folders {
						out.Folders = append(out.Folders, Node{ID: f.ID, Name: strings.TrimSpace(f.Name), Kind: NodeFolder, ParentID: sp.ID, Archived: variant})
						have := map[string]bool{}
						for _, l := range f.Lists {
							have[l.ID] = true
							out.Lists = append(out.Lists, WalkedList{ID: l.ID, Name: l.Name, Space: sp.Name, SpaceID: sp.ID,
								Folder: f.Name, FolderID: f.ID, Tasks: l.TaskCount})
						}
						// The folder listing's own "lists" array leaves some lists out (Red Team's Troubleshooting, Website
						// and Business Automation, Ops' Pointdexter by Design: 42 tasks), while the folder's list endpoint
						// has them all. Ask it too and add what the array missed.
						var more struct {
							Lists []listJSON `json:"lists"`
						}
						if err := c.get(ctx, "/folder/"+f.ID+"/list?archived="+boolParam(archived), &more); err == nil {
							for _, l := range more.Lists {
								if !have[l.ID] {
									out.Lists = append(out.Lists, WalkedList{ID: l.ID, Name: l.Name, Space: sp.Name, SpaceID: sp.ID,
										Folder: f.Name, FolderID: f.ID, Tasks: l.TaskCount})
								}
							}
						}
					}
				}
				var loose struct {
					Lists []listJSON `json:"lists"`
				}
				if err := c.get(ctx, "/space/"+sp.ID+"/list?archived="+boolParam(variant), &loose); err == nil {
					for _, l := range loose.Lists {
						out.Lists = append(out.Lists, WalkedList{ID: l.ID, Name: l.Name, Space: sp.Name, SpaceID: sp.ID, Tasks: l.TaskCount})
					}
				}
			}
		}
	}
	return out, nil
}

// TasksIn returns every task in a list, closed ones and subtasks included.
//
// include_closed matters more than it looks. The default omits closed tasks, so
// a migration run without it imports the open work and quietly loses the
// history -- which is the half that makes the rest make sense.
func (c *Client) TasksIn(ctx context.Context, listID string) ([]Task, error) {
	live, err := c.tasksIn(ctx, listID, false)
	if err != nil || !c.Archived {
		return live, err
	}
	// Archived tasks are left out unless asked for, and they are most of what a team tidies away.
	old, err := c.tasksIn(ctx, listID, true)
	if err != nil {
		return live, nil
	}
	seen := make(map[string]bool, len(live))
	for _, tk := range live {
		seen[tk.ExternalID] = true
	}
	for _, tk := range old {
		if !seen[tk.ExternalID] {
			live = append(live, tk)
		}
	}
	return live, nil
}

func (c *Client) tasksIn(ctx context.Context, listID string, archived bool) ([]Task, error) {
	var all []Task
	for page := 0; ; page++ {
		q := url.Values{}
		q.Set("include_closed", "true")
		q.Set("subtasks", "true")
		q.Set("include_markdown_description", "true")
		if archived {
			q.Set("archived", "true")
		}
		q.Set("page", fmt.Sprint(page))

		var body json.RawMessage
		if err := c.get(ctx, "/list/"+listID+"/task?"+q.Encode(), &body); err != nil {
			return nil, err
		}
		tasks, err := Parse(strings.NewReader(string(body)))
		if err != nil {
			// An empty page parses as no tasks rather than an error shape, so
			// reaching here means the response was genuinely unexpected.
			return all, nil
		}
		if len(tasks) == 0 {
			return all, nil
		}
		all = append(all, tasks...)

		// ClickUp pages at 100 and reports last_page, but the flag has been
		// unreliable across export shapes; a short page is the dependable
		// signal that there is nothing after it.
		if len(tasks) < 100 {
			return all, nil
		}
		if page > 200 {
			// 20,000 tasks in one list is not a list, it is a runaway loop.
			return all, fmt.Errorf("clickup: list %s did not stop paginating", listID)
		}
	}
}

// Members returns everybody in the workspace.
//
// Fetched so assignees have somebody to resolve to. A workspace with 23 members
// importing into a Hearth with one account leaves 67% of tasks unassigned, and
// "who is this for" is the first question anybody asks of a queue.
func (c *Client) Members(ctx context.Context) ([]Person, error) {
	var teams struct {
		Teams []struct {
			Members []struct {
				User struct {
					ID       int64  `json:"id"`
					Username string `json:"username"`
					Email    string `json:"email"`
				} `json:"user"`
			} `json:"members"`
		} `json:"teams"`
	}
	if err := c.get(ctx, "/team", &teams); err != nil {
		return nil, err
	}

	seen := map[string]bool{}
	var out []Person
	for _, t := range teams.Teams {
		for _, m := range t.Members {
			email := strings.ToLower(strings.TrimSpace(m.User.Email))
			// No address, nothing to match on and nothing to adopt later.
			// Skipped rather than invented.
			if email == "" || seen[email] {
				continue
			}
			seen[email] = true
			out = append(out, Person{
				ExternalID:  fmt.Sprint(m.User.ID),
				DisplayName: strings.TrimSpace(m.User.Username),
				Email:       email,
			})
		}
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Docs
// ---------------------------------------------------------------------------

// Doc is a ClickUp document: a page of prose rather than a unit of work.
//
// These are the knowledge base -- "Getting Started Guide", "Embedded Devices",
// "Knowledge Base Guide" -- and they live behind a different API from tasks, in
// a different version of it, which is why an import that only walks lists
// misses them entirely.
type Doc struct {
	ID        string
	Name      string
	Content   string
	CreatedAt *time.Time
	UpdatedAt *time.Time
	Creator   string
	// ParentID and ParentType say where the doc lives in ClickUp: type 4 is a
	// space, 5 a folder, 6 a list, 1 a task, and 7 or 12 the workspace itself.
	ParentID   string
	ParentType int
	// Pages is how many pages the doc has in ClickUp, counting every nested one, and PagesError says why its body could
	// not be read when it could not (a 403 on a private doc). A doc with PagesError set has an empty body that means
	// "not read", never "empty".
	Pages      int
	PagesError string
	// PageTitles are the names of those pages, in reading order, so a copy can be checked page for page.
	PageTitles []string
}

// Docs returns every document in the workspace, with its pages already joined.
//
// The page limit is 50 and this is not documented anywhere useful: asking for
// 100 returns an empty list rather than an error or a clamped page, so a naive
// "give me everything" reads as "there are no documents here" and the whole
// knowledge base is silently skipped. Verified against this workspace.
func (c *Client) Docs(ctx context.Context, teamID string) ([]Doc, error) {
	var out []Doc
	cursor := ""
	for page := 0; ; page++ {
		q := url.Values{}
		q.Set("limit", "50")
		if cursor != "" {
			q.Set("next_cursor", cursor)
		}
		var listing struct {
			Docs []struct {
				ID          string    `json:"id"`
				Name        string    `json:"name"`
				DateCreated int64     `json:"date_created"`
				DateUpdated int64     `json:"date_updated"`
				Deleted     bool      `json:"deleted"`
				Creator     numString `json:"creator"`
				Parent      struct {
					ID   numString `json:"id"`
					Type int       `json:"type"`
				} `json:"parent"`
			} `json:"docs"`
			NextCursor string `json:"next_cursor"`
		}
		if err := c.get(ctx, "/v3/workspaces/"+teamID+"/docs?"+q.Encode(), &listing); err != nil {
			return out, err
		}
		for _, d := range listing.Docs {
			if d.Deleted {
				continue
			}
			doc := Doc{ID: d.ID, Name: strings.TrimSpace(d.Name)}
			doc.ParentID, doc.ParentType = string(d.Parent.ID), d.Parent.Type
			doc.CreatedAt = millisToTime(d.DateCreated)
			doc.UpdatedAt = millisToTime(d.DateUpdated)
			body, creator, titles, err := c.docPages(ctx, teamID, d.ID)
			if err != nil {
				var he *HTTPError
				if errors.As(err, &he) && (he.Status == http.StatusUnauthorized || he.Status == http.StatusForbidden || he.Status == http.StatusNotFound) {
					// Not readable with this key. The doc is kept with its name and a note that says so, and the caller
					// is told: an empty body must never pass for an empty doc.
					doc.PagesError = he.Text
					out = append(out, doc)
					continue
				}
				return out, fmt.Errorf("clickup: pages of doc %s (%s): %w", d.ID, doc.Name, err)
			}
			doc.Pages, doc.PageTitles = len(titles), titles
			// The listing names who made the doc; a page's author is the fallback.
			doc.Content, doc.Creator = body, string(d.Creator)
			if doc.Creator == "" || doc.Creator == "0" {
				doc.Creator = creator
			}
			out = append(out, doc)
		}
		if listing.NextCursor == "" || len(listing.Docs) == 0 {
			return out, nil
		}
		cursor = listing.NextCursor
		if page > 200 {
			return out, fmt.Errorf("clickup: docs did not stop paginating")
		}
	}
}

// DocCreators returns who made each doc, by the doc's ClickUp id, from the listing alone: one request per fifty
// docs, no pages. It is how a doc brought in under whoever ran the import is found its owner afterwards.
func (c *Client) DocCreators(ctx context.Context, teamID string) (map[string]string, error) {
	out := map[string]string{}
	cursor := ""
	for page := 0; page < 200; page++ {
		q := url.Values{}
		q.Set("limit", "50")
		if cursor != "" {
			q.Set("next_cursor", cursor)
		}
		var listing struct {
			Docs []struct {
				ID      string    `json:"id"`
				Deleted bool      `json:"deleted"`
				Creator numString `json:"creator"`
			} `json:"docs"`
			NextCursor string `json:"next_cursor"`
		}
		if err := c.get(ctx, "/v3/workspaces/"+teamID+"/docs?"+q.Encode(), &listing); err != nil {
			return out, err
		}
		for _, d := range listing.Docs {
			if !d.Deleted {
				out[d.ID] = string(d.Creator)
			}
		}
		if listing.NextCursor == "" || len(listing.Docs) == 0 {
			return out, nil
		}
		cursor = listing.NextCursor
	}
	return out, fmt.Errorf("clickup: docs did not stop paginating")
}

// pageNode is one page of a ClickUp doc and the pages nested under it.
type pageNode struct {
	Name      string     `json:"name"`
	Content   string     `json:"content"`
	CreatorID int64      `json:"creator_id"`
	Archived  bool       `json:"archived"`
	Deleted   bool       `json:"deleted"`
	Pages     []pageNode `json:"pages"`
}

// docPages joins a document's pages, nested ones included, into one body, and says how many pages it found.
//
// ClickUp returns a doc's pages as a tree: the top-level pages, each with its own children in "pages". Reading only the
// top level kept a doc's root page and dropped everything under it, so the 18-page PLC Programming Manual came across
// as its 973-character first page. A doc with more than one page gets a heading per page, deeper for deeper pages, so
// the structure survives; a doc with one page is its text, as before. An error is returned, never turned into an empty
// body.
func (c *Client) docPages(ctx context.Context, teamID, docID string) (string, string, []string, error) {
	var pages []pageNode
	if err := c.get(ctx, "/v3/workspaces/"+teamID+"/docs/"+docID+"/pages?max_page_depth=-1&content_format=text%2Fmd", &pages); err != nil {
		return "", "", nil, err
	}
	type flatPage struct {
		pageNode
		depth int
	}
	var flat []flatPage
	var walk func(ps []pageNode, depth int)
	walk = func(ps []pageNode, depth int) {
		for _, p := range ps {
			if p.Deleted || p.Archived {
				continue
			}
			flat = append(flat, flatPage{p, depth})
			walk(p.Pages, depth+1)
		}
	}
	walk(pages, 0)
	var b strings.Builder
	creator := ""
	var titles []string
	for _, p := range flat {
		titles = append(titles, strings.TrimSpace(p.Name))
		if creator == "" && p.CreatorID != 0 {
			creator = fmt.Sprint(p.CreatorID)
		}
		if n := strings.TrimSpace(p.Name); n != "" && len(flat) > 1 {
			level := 2 + p.depth
			if level > 6 {
				level = 6
			}
			b.WriteString(strings.Repeat("#", level) + " " + n + "\n\n")
		}
		b.WriteString(strings.TrimSpace(p.Content))
		b.WriteString("\n\n")
	}
	return strings.TrimSpace(b.String()), creator, titles, nil
}

func millisToTime(ms int64) *time.Time {
	if ms <= 0 {
		return nil
	}
	t := time.UnixMilli(ms).UTC()
	return &t
}

// TeamID returns the workspace's id.
//
// The docs API needs it in the path where the task API infers it from the
// token, so it is fetched once rather than threaded through every caller.
// Refuses on more than one, rather than silently picking the first: importing
// the wrong workspace is not something to discover afterwards.
func (c *Client) TeamID(ctx context.Context) (string, error) {
	var teams struct {
		Teams []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"teams"`
	}
	if err := c.get(ctx, "/team", &teams); err != nil {
		return "", err
	}
	// A token that sees more than one workspace says which to read with CLICKUP_TEAM_ID. It must be one of them.
	if want := strings.TrimSpace(os.Getenv("CLICKUP_TEAM_ID")); want != "" {
		for _, t := range teams.Teams {
			if t.ID == want {
				return t.ID, nil
			}
		}
		return "", fmt.Errorf("clickup: CLICKUP_TEAM_ID %s is not a workspace this token can see", want)
	}
	switch len(teams.Teams) {
	case 0:
		return "", fmt.Errorf("clickup: this token can see no workspace")
	case 1:
		return teams.Teams[0].ID, nil
	default:
		names := make([]string, 0, len(teams.Teams))
		for _, t := range teams.Teams {
			names = append(names, t.Name)
		}
		return "", fmt.Errorf("clickup: this token can see %d workspaces (%s); "+
			"refusing to guess which to import", len(teams.Teams), strings.Join(names, ", "))
	}
}

// Comment is one thing somebody said on a task.
type Comment struct {
	ID       string
	Body     string
	Author   string
	AuthorID string
	At       *time.Time
	// ParentID is set on a threaded reply.
	ParentID string
}

// CommentsOn returns a task's comments, replies included.
//
// One request per task, which is the whole cost of this: a workspace of 1,132
// tasks is 1,132 requests against a limit of 100 a minute. That is why it is
// optional and why it is the last thing the import does -- so a run that is
// killed part way through has already brought the work across, and only the
// discussion is missing.
func (c *Client) CommentsOn(ctx context.Context, taskID string) ([]Comment, error) {
	var resp struct {
		Comments []struct {
			ID          string `json:"id"`
			CommentText string `json:"comment_text"`
			Date        string `json:"date"`
			User        struct {
				Username string `json:"username"`
				Email    string `json:"email"`
			} `json:"user"`
			Resolved bool   `json:"resolved"`
			Parent   string `json:"parent"`
		} `json:"comments"`
	}
	if err := c.get(ctx, "/task/"+taskID+"/comment", &resp); err != nil {
		return nil, err
	}
	out := make([]Comment, 0, len(resp.Comments))
	for _, m := range resp.Comments {
		body := strings.TrimSpace(m.CommentText)
		if body == "" {
			continue
		}
		who := m.User.Email
		if who == "" {
			who = m.User.Username
		}
		out = append(out, Comment{
			ID: m.ID, Body: body, Author: strings.ToLower(strings.TrimSpace(who)),
			At: parseUnixMillis(m.Date), ParentID: m.Parent,
		})
	}
	return out, nil
}

// boolParam renders a query flag ClickUp understands.
func boolParam(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
