package stores

import (
	"context"
	"log/slog"

	"github.com/Embernet-ai/hearth/internal/audit"
)

// recordArchive writes the audit row for an archive or restore of a record EmberOPS keeps (a rule, a view). Hearth's
// audit log is where who did it is kept. With no audit connection wired (a unit test) it does nothing; a failed write
// is logged and never undoes what the person did.
func recordArchive(ctx context.Context, db audit.Execer, orgID, actorID, action, entityType, id, name string) {
	if db == nil {
		return
	}
	if err := audit.Record(ctx, db, audit.Entry{OrgID: orgID, ActorID: actorID, Action: action,
		EntityType: entityType, EntityID: id, Before: map[string]any{"name": name}}); err != nil {
		slog.Default().Warn("could not record an archive in the audit log", "type", entityType, "id", id, "error", err)
	}
}
