package plant

// A department is a workspace of its own.
//
// Somebody filed in Finance works in Finance: the rail lists Finance and what is under it, not Executive above it and not Sales beside
// it, and a sibling or parent department's page is not theirs to open. A manager works in the departments they manage. The executive
// team (anybody filed under a members_only department such as Executive) and super admins work across all of it, so they still see down
// into every sub-department. Spaces that sit outside any department (a shared project, the knowledge base) stay as the grants say.
// A person filed in no department and managing none has no workspace of their own and sees what they always did.
//
// It narrows what the rail lists and which department pages open. Documents keep the access they have: a task shared with a person
// opens for them from a link whatever department it is filed in.

import (
	"context"
	"fmt"

	"github.com/Embernet-ai/hearth/internal/core"
)

// Workspace is the set of departments one person works in.
type Workspace struct {
	all bool
	ok  map[string]bool
}

// WorkspaceFor works out where somebody works. One small query for who they are and one for the org's departments, which are a few
// dozen rows.
func (s *Service) WorkspaceFor(ctx context.Context, orgID string, actor core.Subjects) (*Workspace, error) {
	me := actor.Principal()
	if actor.Super() || me == "" {
		return &Workspace{all: true}, nil
	}
	var exec bool
	var roots []string
	if err := s.db.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM principal_departments pd JOIN spaces sp ON sp.id = pd.space_id
		                WHERE pd.principal_id = $2::uuid AND pd.org_id = $1 AND sp.members_only AND sp.deleted_at IS NULL),
		       COALESCE((SELECT array_agg(DISTINCT r.id::text) FROM (
		            SELECT pd.space_id AS id FROM principal_departments pd WHERE pd.principal_id = $2::uuid AND pd.org_id = $1
		            UNION SELECT m.space_id FROM space_managers m WHERE m.principal_id = $2::uuid AND m.org_id = $1) r), ARRAY[]::text[])`,
		orgID, me).Scan(&exec, &roots); err != nil {
		return nil, fmt.Errorf("plant: workspace: %w", err)
	}
	if exec || len(roots) == 0 {
		return &Workspace{all: true}, nil
	}
	rows, err := s.db.Query(ctx, `SELECT id::text, parent_id::text, is_department, open_to_all FROM spaces WHERE org_id = $1 AND deleted_at IS NULL`, orgID)
	if err != nil {
		return nil, fmt.Errorf("plant: workspace spaces: %w", err)
	}
	defer rows.Close()
	type node struct {
		parent        string
		dept, openAll bool
	}
	nodes := map[string]node{}
	for rows.Next() {
		var id string
		var parent *string
		var n node
		if err := rows.Scan(&id, &parent, &n.dept, &n.openAll); err != nil {
			return nil, err
		}
		if parent != nil {
			n.parent = *parent
		}
		nodes[id] = n
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	root := map[string]bool{}
	for _, r := range roots {
		root[r] = true
	}
	w := &Workspace{ok: map[string]bool{}}
	for id := range nodes {
		inDept, inRoot := false, false
		for cur, depth := id, 0; cur != "" && depth < 64; depth++ {
			n, found := nodes[cur]
			if !found {
				break
			}
			inDept = inDept || n.dept
			inRoot = inRoot || root[cur] || n.openAll
			cur = n.parent
		}
		w.ok[id] = !inDept || inRoot
	}
	return w, nil
}

// Allows reports whether a space is one the person works in. A space the org does not have is not.
func (w *Workspace) Allows(id string) bool {
	if w == nil || w.all {
		return true
	}
	return w.ok[id]
}

// Restricted reports whether this person's rail is cut down to their own departments at all.
func (w *Workspace) Restricted() bool { return w != nil && !w.all }

// Filter keeps the spaces of a tree that the person works in.
func (w *Workspace) Filter(flat []*Space) []*Space {
	if !w.Restricted() {
		return flat
	}
	out := make([]*Space, 0, len(flat))
	for _, sp := range flat {
		if w.Allows(sp.ID) {
			out = append(out, sp)
		}
	}
	return out
}
