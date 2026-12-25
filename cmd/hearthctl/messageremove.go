package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"

	"github.com/Embernet-ai/hearth/internal/audit"
	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

// runMessageRemove takes every live message one person wrote out of every channel, the way the product's own delete does
// (deleted_at, so Restore brings it back), with one audit row for the whole run. It is how a proof person's chat is cleaned
// up when the proof ends. The person is named by email or by principal id, and the actor must be a super admin.
func runMessageRemove(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("message-remove", flag.ExitOnError)
	dsn := envFlag(fs, "dsn", "HEARTH_DATABASE_URL", "Postgres URL, or HEARTH_DATABASE_URL")
	as := fs.String("as", "", "email of the super admin removing the messages (required)")
	author := fs.String("author", "", "email or principal id of the person whose messages go (required)")
	reason := fs.String("reason", "", "why: it goes on the audit row (required)")
	apply := fs.Bool("apply", false, "remove them. Without this nothing changes")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *as == "" || *author == "" || strings.TrimSpace(*reason) == "" {
		return errors.New("-as, -author and -reason are required")
	}
	if strings.TrimSpace(*dsn) == "" {
		return errors.New("a database is required: -dsn or HEARTH_DATABASE_URL")
	}
	pools, err := pg.Open(ctx, pg.DefaultOptions(*dsn))
	if err != nil {
		return err
	}
	defer pools.Close()
	orgID, _, err := soleOwner(ctx, pools)
	if err != nil {
		return err
	}
	actor, err := personByEmail(ctx, pools.Web, orgID, *as)
	if err != nil {
		return err
	}
	svc := auth.New(pools.Web, authz.New(pools.Web), false)
	admin, err := svc.IsAdmin(ctx, orgID, actor)
	if err != nil {
		return err
	}
	if !admin {
		return auth.ErrNotOwner
	}
	who := strings.TrimSpace(*author)
	if strings.Contains(who, "@") {
		if who, err = personByEmail(ctx, pools.Web, orgID, who); err != nil {
			return err
		}
	}
	return removeMessages(ctx, pools, orgID, actor, who, strings.TrimSpace(*reason), *apply)
}

// removeMessages is the work: one transaction, the live messages of one author, one audit row.
func removeMessages(ctx context.Context, pools *pg.Pools, orgID, actor, who, reason string, apply bool) error {
	tx, err := pools.Web.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM messages WHERE org_id = $1 AND author_id = $2 AND deleted_at IS NULL`, orgID, who).Scan(&n); err != nil {
		return err
	}
	if !apply {
		fmt.Printf("would remove %d live messages by %s; nothing changed, add -apply\n", n, who)
		return nil
	}
	if n == 0 {
		fmt.Printf("removed 0 messages by %s: none live\n", who)
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE messages SET deleted_at = now() WHERE org_id = $1 AND author_id = $2 AND deleted_at IS NULL`, orgID, who); err != nil {
		return err
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		OrgID: orgID, ActorID: actor, Action: audit.ActionMessageRemove,
		EntityType: "principal", EntityID: who,
		Before: map[string]any{"live_messages": n},
		After:  map[string]any{"removed": n, "reason": reason},
	}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	fmt.Printf("removed %d messages by %s, one audit row, reason: %s\n", n, who, reason)
	return nil
}
