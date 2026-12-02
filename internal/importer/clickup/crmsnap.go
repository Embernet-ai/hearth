package clickup

// Reading what ClickUp holds about customers that is not a task row: the
// hierarchy with its ids, every task with its custom field values, and every
// doc with the place it lives.
//
// The gap import (gap.go) reads tasks, comments, attachments and time. This is
// the other half of the move: the customer folders, the vendor and prospect
// lists, the contact details typed into custom fields, and the docs. It only
// reads, and saves what it read so the plan and the apply work from one moment.

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Node kinds in the hierarchy.
const (
	NodeSpace  = "space"
	NodeFolder = "folder"
	NodeList   = "list"
)

// Node is one space, folder or list with ClickUp's own id.
type Node struct {
	ID       string
	Name     string
	Kind     string
	ParentID string
	Archived bool
}

// CRMTask is a task together with where it sits.
type CRMTask struct {
	Task
	SpaceID   string
	Space     string
	FolderID  string
	Folder    string
	ListID    string
	ListName  string
	Archived  bool
	StatusRaw string
}

// CRMDoc is a doc with its place.
type CRMDoc struct {
	Doc
	CreatorEmail string
}

// CRMSnapshot is a read of the customer side of ClickUp at one moment.
type CRMSnapshot struct {
	TakenAt  time.Time
	TeamID   string
	Members  []Person
	Nodes    []Node
	Tasks    []CRMTask
	Docs     []CRMDoc
	Chat     []ChatChannel
	Problems []string
}

// NodeByID finds a node.
func (s *CRMSnapshot) NodeByID(id string) (Node, bool) {
	for _, n := range s.Nodes {
		if n.ID == id {
			return n, true
		}
	}
	return Node{}, false
}

// PathOf names a node by its path down from its space: "White Team Service / Cast Nylon".
func (s *CRMSnapshot) PathOf(id string) []string {
	byID := make(map[string]Node, len(s.Nodes))
	for _, n := range s.Nodes {
		byID[n.ID] = n
	}
	var rev []string
	for seen := 0; id != "" && seen < 6; seen++ {
		n, ok := byID[id]
		if !ok {
			break
		}
		rev = append(rev, n.Name)
		id = n.ParentID
	}
	out := make([]string, 0, len(rev))
	for i := len(rev) - 1; i >= 0; i-- {
		out = append(out, rev[i])
	}
	return out
}

// TakeCRMSnapshot reads the hierarchy, every task and every doc. It never
// writes anything anywhere.
func TakeCRMSnapshot(ctx context.Context, c *Client, logf func(string, ...any)) (*CRMSnapshot, error) {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	s := &CRMSnapshot{TakenAt: time.Now().UTC()}
	var err error
	if s.TeamID, err = c.TeamID(ctx); err != nil {
		return nil, err
	}
	if s.Members, err = c.Members(ctx); err != nil {
		return nil, err
	}
	logf("workspace %s, %d members", s.TeamID, len(s.Members))

	type listJSON struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	for _, archived := range []bool{false, true} {
		if archived && !c.Archived {
			continue
		}
		flag := boolParam(archived)
		var spaces struct {
			Spaces []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"spaces"`
		}
		if err := c.get(ctx, "/team/"+s.TeamID+"/space?archived="+flag, &spaces); err != nil {
			return nil, err
		}
		for _, sp := range spaces.Spaces {
			if !s.hasNode(sp.ID) {
				s.Nodes = append(s.Nodes, Node{ID: sp.ID, Name: strings.TrimSpace(sp.Name), Kind: NodeSpace, Archived: archived})
			}
			var folders struct {
				Folders []struct {
					ID    string     `json:"id"`
					Name  string     `json:"name"`
					Lists []listJSON `json:"lists"`
				} `json:"folders"`
			}
			if err := c.get(ctx, "/space/"+sp.ID+"/folder?archived="+flag, &folders); err != nil {
				return nil, err
			}
			for _, f := range folders.Folders {
				if !s.hasNode(f.ID) {
					s.Nodes = append(s.Nodes, Node{ID: f.ID, Name: strings.TrimSpace(f.Name), Kind: NodeFolder, ParentID: sp.ID, Archived: archived})
				}
				for _, l := range f.Lists {
					if !s.hasNode(l.ID) {
						s.Nodes = append(s.Nodes, Node{ID: l.ID, Name: strings.TrimSpace(l.Name), Kind: NodeList, ParentID: f.ID, Archived: archived})
					}
				}
			}
			var loose struct {
				Lists []listJSON `json:"lists"`
			}
			if err := c.get(ctx, "/space/"+sp.ID+"/list?archived="+flag, &loose); err != nil {
				return nil, err
			}
			for _, l := range loose.Lists {
				if !s.hasNode(l.ID) {
					s.Nodes = append(s.Nodes, Node{ID: l.ID, Name: strings.TrimSpace(l.Name), Kind: NodeList, ParentID: sp.ID, Archived: archived})
				}
			}
		}
	}
	lists := 0
	for _, n := range s.Nodes {
		if n.Kind == NodeList {
			lists++
		}
	}
	logf("%d spaces and folders and lists, %d of them lists", len(s.Nodes), lists)

	byID := make(map[string]Node, len(s.Nodes))
	for _, n := range s.Nodes {
		byID[n.ID] = n
	}
	seen := map[string]bool{}
	done := 0
	for _, n := range s.Nodes {
		if n.Kind != NodeList {
			continue
		}
		if ctx.Err() != nil {
			return s, ctx.Err()
		}
		tasks, err := c.TasksIn(ctx, n.ID)
		if err != nil {
			s.Problems = append(s.Problems, fmt.Sprintf("list %q: %v", n.Name, err))
			continue
		}
		folder := Node{}
		space := Node{}
		if p, ok := byID[n.ParentID]; ok {
			if p.Kind == NodeFolder {
				folder = p
				space = byID[p.ParentID]
			} else {
				space = p
			}
		}
		for _, t := range tasks {
			if seen[t.ExternalID] {
				continue
			}
			seen[t.ExternalID] = true
			s.Tasks = append(s.Tasks, CRMTask{Task: t, SpaceID: space.ID, Space: space.Name,
				FolderID: folder.ID, Folder: folder.Name, ListID: n.ID, ListName: n.Name, Archived: n.Archived, StatusRaw: t.Status})
		}
		if done++; done%25 == 0 {
			logf("read %d of %d lists, %d tasks", done, lists, len(s.Tasks))
		}
	}
	logf("%d tasks", len(s.Tasks))

	docs, err := c.Docs(ctx, s.TeamID)
	if err != nil {
		s.Problems = append(s.Problems, fmt.Sprintf("docs: %v", err))
	}
	emailOf := map[string]string{}
	for _, m := range s.Members {
		emailOf[m.ExternalID] = m.Email
	}
	for _, d := range docs {
		s.Docs = append(s.Docs, CRMDoc{Doc: d, CreatorEmail: emailOf[d.Creator]})
	}
	logf("%d docs", len(s.Docs))

	chat, problems, err := c.Chat(ctx, s.TeamID, logf)
	s.Problems = append(s.Problems, problems...)
	if err != nil {
		s.Problems = append(s.Problems, fmt.Sprintf("chat: %v", err))
	}
	s.Chat = chat
	msgs := 0
	for _, ch := range chat {
		msgs += len(ch.Messages)
	}
	logf("%d chat channels, %d messages", len(chat), msgs)
	return s, nil
}

func (s *CRMSnapshot) hasNode(id string) bool {
	for _, n := range s.Nodes {
		if n.ID == id {
			return true
		}
	}
	return false
}
