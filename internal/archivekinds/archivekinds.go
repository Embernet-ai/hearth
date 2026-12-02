// Package archivekinds registers the settings kinds the archive tools take.
package archivekinds

// The settings kinds the archive, restore and list_archived connector tools take beyond the records
// themselves: spaces, teams, webhooks, rules, saved views, custom fields, canvas cards and lines,
// downtime entries, checklist lines and favorites. Each one calls the owner's own archive and restore
// with the caller's own subject set, so the rights, the audit row and the cascade are the page's.

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Embernet-ai/hearth/internal/agents"
	"github.com/Embernet-ai/hearth/internal/api"
	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/canvas"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/crm"
	"github.com/Embernet-ai/hearth/internal/crm/crmviews"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/plant"
	"github.com/Embernet-ai/hearth/internal/rules"
	"github.com/Embernet-ai/hearth/internal/teams"
	"github.com/Embernet-ai/hearth/internal/views"
)

// Deps are the services each kind calls.
type Deps struct {
	API      *api.Service
	Plant    plant.Store
	Teams    teams.Store
	Rules    rules.Store
	Views    views.Store
	CRMViews *crmviews.Service
	Canvas   canvas.Store
	Docs     docs.Store
	CRM      *crm.Service
}

// archiveErr turns each owner's own errors into the two answers a tool gives: not found, and a sentence.
func archiveErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, plant.ErrNotFound), errors.Is(err, teams.ErrNotFound), errors.Is(err, rules.ErrNotFound),
		errors.Is(err, views.ErrNotFound), errors.Is(err, crmviews.ErrNotFound), errors.Is(err, canvas.ErrNotFound),
		errors.Is(err, docs.ErrNotFound), errors.Is(err, crm.ErrNotFound), errors.Is(err, api.ErrNotFound):
		return api.ErrNotFound
	case errors.Is(err, plant.ErrDenied), errors.Is(err, authz.ErrDenied), errors.Is(err, crm.ErrForbidden):
		return api.Refuse("you may not do that: " + err.Error())
	case errors.Is(err, plant.ErrInvalid), errors.Is(err, teams.ErrInvalid), errors.Is(err, views.ErrDuplicate),
		errors.Is(err, crmviews.ErrName), errors.Is(err, canvas.ErrInvalid), errors.Is(err, plant.ErrAlreadyDown):
		return api.Refuse(err.Error())
	}
	return err
}

// Register adds every kind to the API service's archive, restore and list_archived tools. Call it before AppTools.
func Register(d Deps) {
	s := d.API
	me := func(c *agents.Caller) string { return c.Subjects.Principal() }
	arch := func(name, about string, a, r func(ctx context.Context, c *agents.Caller, id string, args map[string]any) error,
		l func(ctx context.Context, c *agents.Caller, args map[string]any, limit int) ([]api.ArchivedItem, error)) {
		wrap := func(f func(ctx context.Context, c *agents.Caller, id string, args map[string]any) error) func(ctx context.Context, c *agents.Caller, id string, args map[string]any) error {
			return func(ctx context.Context, c *agents.Caller, id string, args map[string]any) error {
				return archiveErr(f(ctx, c, id, args))
			}
		}
		s.WithArchive(api.ArchiveKind{Name: name, About: about, Archive: wrap(a), Restore: wrap(r),
			List: func(ctx context.Context, c *agents.Caller, args map[string]any, limit int) ([]api.ArchivedItem, error) {
				out, err := l(ctx, c, args, limit)
				return out, archiveErr(err)
			}})
	}
	str := func(m map[string]any, k string) string { v, _ := m[k].(string); return strings.TrimSpace(v) }

	arch("space", "a folder, project or department; it must be empty to archive; restoring brings back its place, grants and managers; an owner or space admin only",
		func(ctx context.Context, c *agents.Caller, id string, _ map[string]any) error {
			return d.Plant.DeleteSpace(ctx, c.OrgID, c.Subjects, id)
		},
		func(ctx context.Context, c *agents.Caller, id string, _ map[string]any) error {
			return d.Plant.RestoreSpace(ctx, c.OrgID, c.Subjects, id)
		},
		func(ctx context.Context, c *agents.Caller, _ map[string]any, limit int) ([]api.ArchivedItem, error) {
			rows, err := d.Plant.ArchivedSpaces(ctx, c.OrgID, c.Subjects)
			var out []api.ArchivedItem
			for _, r := range rows {
				out = append(out, api.ArchivedItem{ID: r.ID, Name: r.Name, Extra: " kind=" + r.Kind})
			}
			return out, err
		})

	arch("team", "a group of people; the people and the grants naming it stay but stop counting; restoring gives the same access back; an owner or super admin only",
		func(ctx context.Context, c *agents.Caller, id string, _ map[string]any) error {
			if err := s.RequireAdmin(ctx, c, "archive a team"); err != nil {
				return err
			}
			return d.Teams.Delete(ctx, c.OrgID, me(c), id)
		},
		func(ctx context.Context, c *agents.Caller, id string, _ map[string]any) error {
			if err := s.RequireAdmin(ctx, c, "restore a team"); err != nil {
				return err
			}
			return d.Teams.Restore(ctx, c.OrgID, me(c), id)
		},
		func(ctx context.Context, c *agents.Caller, _ map[string]any, limit int) ([]api.ArchivedItem, error) {
			if err := s.RequireAdmin(ctx, c, "list archived teams"); err != nil {
				return nil, err
			}
			rows, err := d.Teams.Archived(ctx, c.OrgID)
			var out []api.ArchivedItem
			for _, r := range rows {
				out = append(out, api.ArchivedItem{ID: r.ID, Name: r.Name, Extra: fmt.Sprintf(" members=%d", r.Members)})
			}
			return out, err
		})

	arch("webhook", "an outgoing webhook receiver; it stops receiving events and keeps its secret and delivery log; an owner or super admin only",
		func(ctx context.Context, c *agents.Caller, id string, _ map[string]any) error {
			if err := s.RequireAdmin(ctx, c, "archive a webhook"); err != nil {
				return err
			}
			return s.ArchiveWebhook(ctx, c.OrgID, me(c), id)
		},
		func(ctx context.Context, c *agents.Caller, id string, _ map[string]any) error {
			if err := s.RequireAdmin(ctx, c, "restore a webhook"); err != nil {
				return err
			}
			return s.UnarchiveWebhook(ctx, c.OrgID, me(c), id)
		},
		func(ctx context.Context, c *agents.Caller, _ map[string]any, limit int) ([]api.ArchivedItem, error) {
			if err := s.RequireAdmin(ctx, c, "list archived webhooks"); err != nil {
				return nil, err
			}
			rows, err := s.ArchivedWebhooks(ctx, c.OrgID)
			var out []api.ArchivedItem
			for _, r := range rows {
				out = append(out, api.ArchivedItem{ID: r.ID, Name: r.URL})
			}
			return out, err
		})

	arch("rule", "an automation rule; it stops firing and keeps its history; restoring brings it back switched as it was; an owner or super admin only",
		func(ctx context.Context, c *agents.Caller, id string, _ map[string]any) error {
			if err := s.RequireAdmin(ctx, c, "archive a rule"); err != nil {
				return err
			}
			return d.Rules.Archive(ctx, c.OrgID, me(c), id)
		},
		func(ctx context.Context, c *agents.Caller, id string, _ map[string]any) error {
			if err := s.RequireAdmin(ctx, c, "restore a rule"); err != nil {
				return err
			}
			return d.Rules.Restore(ctx, c.OrgID, me(c), id)
		},
		func(ctx context.Context, c *agents.Caller, _ map[string]any, limit int) ([]api.ArchivedItem, error) {
			if err := s.RequireAdmin(ctx, c, "list archived rules"); err != nil {
				return nil, err
			}
			rows, err := d.Rules.Archived(ctx, c.OrgID)
			var out []api.ArchivedItem
			for _, r := range rows {
				out = append(out, api.ArchivedItem{ID: r.ID, Name: r.Name})
			}
			return out, err
		})

	arch("view", "one of your own saved views (documents); restoring brings it back as it was",
		func(ctx context.Context, c *agents.Caller, id string, _ map[string]any) error {
			return d.Views.Delete(ctx, c.OrgID, me(c), id)
		},
		func(ctx context.Context, c *agents.Caller, id string, _ map[string]any) error {
			return d.Views.Restore(ctx, c.OrgID, me(c), id)
		},
		func(ctx context.Context, c *agents.Caller, _ map[string]any, limit int) ([]api.ArchivedItem, error) {
			rows, err := d.Views.Archived(ctx, c.OrgID, me(c))
			var out []api.ArchivedItem
			for _, r := range rows {
				out = append(out, api.ArchivedItem{ID: r.ID, Name: r.Name})
			}
			return out, err
		})

	arch("crm_view", "one of your own saved CRM list views; restoring brings it back as it was",
		func(ctx context.Context, c *agents.Caller, id string, _ map[string]any) error {
			return d.CRMViews.Delete(ctx, c.OrgID, me(c), id)
		},
		func(ctx context.Context, c *agents.Caller, id string, _ map[string]any) error {
			return d.CRMViews.Restore(ctx, c.OrgID, me(c), id)
		},
		func(ctx context.Context, c *agents.Caller, _ map[string]any, limit int) ([]api.ArchivedItem, error) {
			rows, err := d.CRMViews.Archived(ctx, c.OrgID, me(c), "")
			var out []api.ArchivedItem
			for _, r := range rows {
				out = append(out, api.ArchivedItem{ID: r.ID, Name: r.Name, Extra: " list=" + r.List})
			}
			return out, err
		})

	kinds := func(args map[string]any) (core.EntityType, error) {
		switch k := str(args, "kind"); k {
		case "company", "contact", "deal":
			return core.EntityType(k), nil
		}
		return "", api.Refuse("a custom field needs kind: company, contact or deal")
	}
	arch("property", "a CRM custom field (needs kind: company, contact or deal); its values stay; restoring brings the field and values back; a super admin only",
		func(ctx context.Context, c *agents.Caller, id string, args map[string]any) error {
			k, err := kinds(args)
			if err != nil {
				return err
			}
			return d.CRM.DeleteProperty(ctx, c.OrgID, c.Subjects, k, id)
		},
		func(ctx context.Context, c *agents.Caller, id string, args map[string]any) error {
			k, err := kinds(args)
			if err != nil {
				return err
			}
			return d.CRM.RestoreProperty(ctx, c.OrgID, c.Subjects, k, id)
		},
		func(ctx context.Context, c *agents.Caller, args map[string]any, limit int) ([]api.ArchivedItem, error) {
			k, err := kinds(args)
			if err != nil {
				return nil, err
			}
			rows, err := d.CRM.ArchivedProperties(ctx, c.OrgID, c.Subjects, k)
			var out []api.ArchivedItem
			for _, r := range rows {
				out = append(out, api.ArchivedItem{ID: r.ID, Name: r.Label, Extra: " key=" + r.Key})
			}
			return out, err
		})

	arch("canvas_node", "a card on a canvas (needs canvas_id); the thing it points at is untouched; restoring puts it back in place with its lines",
		func(ctx context.Context, c *agents.Caller, id string, args map[string]any) error {
			return d.Canvas.RemoveNode(ctx, c.OrgID, c.Subjects, str(args, "canvas_id"), id)
		},
		func(ctx context.Context, c *agents.Caller, id string, args map[string]any) error {
			return d.Canvas.RestoreNode(ctx, c.OrgID, c.Subjects, str(args, "canvas_id"), id)
		},
		canvasArchived(d, "canvas_node"))
	arch("canvas_edge", "a line between two cards on a canvas (needs canvas_id); restoring puts it back",
		func(ctx context.Context, c *agents.Caller, id string, args map[string]any) error {
			return d.Canvas.RemoveEdge(ctx, c.OrgID, c.Subjects, str(args, "canvas_id"), id)
		},
		func(ctx context.Context, c *agents.Caller, id string, args map[string]any) error {
			return d.Canvas.RestoreEdge(ctx, c.OrgID, c.Subjects, str(args, "canvas_id"), id)
		},
		canvasArchived(d, "canvas_edge"))

	arch("downtime", "a machine downtime entry; it leaves the history and the availability numbers; restoring puts it and the numbers back; needs edit on the asset",
		func(ctx context.Context, c *agents.Caller, id string, _ map[string]any) error {
			return d.Plant.RemoveDowntime(ctx, c.OrgID, c.Subjects, id)
		},
		func(ctx context.Context, c *agents.Caller, id string, _ map[string]any) error {
			return d.Plant.RestoreDowntime(ctx, c.OrgID, c.Subjects, id)
		},
		func(ctx context.Context, c *agents.Caller, args map[string]any, limit int) ([]api.ArchivedItem, error) {
			asset := str(args, "document_id")
			if asset == "" {
				return nil, api.Refuse("list_archived for downtime needs document_id (the asset)")
			}
			rows, err := d.Plant.ArchivedDowntime(ctx, c.OrgID, c.Subjects, asset)
			var out []api.ArchivedItem
			for _, r := range rows {
				out = append(out, api.ArchivedItem{ID: r.ID, Name: "downtime " + r.Note, Extra: " started " + r.StartedAt.Format("2006-01-02 15:04"), At: r.StartedAt})
			}
			return out, err
		})

	arch("checklist_item", "one line of a document's checklist; restoring puts it back in its place with its tick; needs edit on the document",
		func(ctx context.Context, c *agents.Caller, id string, _ map[string]any) error {
			return d.Docs.RemoveChecklistItem(ctx, c.OrgID, c.Subjects, id)
		},
		func(ctx context.Context, c *agents.Caller, id string, _ map[string]any) error {
			return d.Docs.RestoreChecklistItem(ctx, c.OrgID, c.Subjects, id)
		},
		func(ctx context.Context, c *agents.Caller, args map[string]any, limit int) ([]api.ArchivedItem, error) {
			doc := str(args, "document_id")
			if doc == "" {
				return nil, api.Refuse("list_archived for checklist_item needs document_id")
			}
			rows, err := d.Docs.ArchivedChecklist(ctx, c.OrgID, c.Subjects, doc)
			var out []api.ArchivedItem
			for _, r := range rows {
				out = append(out, api.ArchivedItem{ID: r.ID, Name: r.Text})
			}
			return out, err
		})

	arch("favorite", "your star on a company, contact or deal (needs kind and id of the record); archiving unstars it, restoring stars it again with its original date",
		func(ctx context.Context, c *agents.Caller, id string, args map[string]any) error {
			k, err := kinds(args)
			if err != nil {
				return err
			}
			ref := core.Ref{Type: k, ID: id}
			if on, err := d.CRM.IsFavorite(ctx, c.OrgID, c.Subjects, ref); err != nil {
				return err
			} else if !on {
				return api.ErrNotFound // nothing to archive: no star of yours on it
			}
			return d.CRM.SetFavorite(ctx, c.OrgID, c.Subjects, ref, false)
		},
		func(ctx context.Context, c *agents.Caller, id string, args map[string]any) error {
			k, err := kinds(args)
			if err != nil {
				return err
			}
			gone, err := d.CRM.ArchivedFavorites(ctx, c.OrgID, c.Subjects)
			if err != nil {
				return err
			}
			for _, f := range gone {
				if f.Ref.Type == k && f.Ref.ID == id {
					return d.CRM.SetFavorite(ctx, c.OrgID, c.Subjects, core.Ref{Type: k, ID: id}, true)
				}
			}
			return api.ErrNotFound // no archived star of yours on it
		},
		func(ctx context.Context, c *agents.Caller, _ map[string]any, limit int) ([]api.ArchivedItem, error) {
			rows, err := d.CRM.ArchivedFavorites(ctx, c.OrgID, c.Subjects)
			var out []api.ArchivedItem
			for _, r := range rows {
				out = append(out, api.ArchivedItem{ID: r.Ref.ID, Name: string(r.Ref.Type) + " star", Extra: " kind=" + string(r.Ref.Type), At: r.CreatedAt})
			}
			return out, err
		})
}

func canvasArchived(d Deps, want string) func(ctx context.Context, c *agents.Caller, args map[string]any, limit int) ([]api.ArchivedItem, error) {
	return func(ctx context.Context, c *agents.Caller, args map[string]any, limit int) ([]api.ArchivedItem, error) {
		cv, _ := args["canvas_id"].(string)
		if strings.TrimSpace(cv) == "" {
			return nil, api.Refuse("list_archived for " + want + " needs canvas_id")
		}
		rows, err := d.Canvas.Archived(ctx, c.OrgID, c.Subjects, strings.TrimSpace(cv))
		var out []api.ArchivedItem
		for _, r := range rows {
			if r.Kind == want {
				out = append(out, api.ArchivedItem{ID: r.ID, Name: r.Label, At: r.At})
			}
		}
		return out, err
	}
}
