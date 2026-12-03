package main

// Two accounts that are one person, made one.
//
//	hearthctl person-merge -as ADMIN -from ID -into ID -reason WHY            what would move, nothing changed
//	hearthctl person-merge -as ADMIN -from ID -into ID -reason WHY -apply     move it and suspend the emptied account
//
// Everything the FROM account holds goes to the INTO account: the tasks and documents it made or owns, what it is
// assigned, the shares and grants it was given and the ones it gave, its messages, time, watches, notifications,
// channel and team memberships, departments, the capabilities it held, and the rows other accounts point at it with
// (an approver, an owner). The list of tables is read from the schema, every column that references principals, so a
// table added next month is moved without anybody remembering to add it here. Two things are left where they are on
// purpose: the audit log, which is append only and keeps naming the account that did each thing, and the FROM
// account's sign-in (its identity, password and sessions), which would clash with the INTO account's.
//
// A row that cannot move because the INTO account already holds the same thing (the same capability, the same
// membership) stays on the FROM account; it is the same fact twice, and nothing is deleted. Afterwards the FROM
// account is suspended through the call the People page makes, never deleted, so it stays in the database with
// everything that still names it and can be reactivated.
//
// Without -apply the whole job runs in a transaction that is rolled back, so the counts printed are exactly what
// -apply would do.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/audit"
	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

func runPersonMerge(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("person-merge", flag.ExitOnError)
	dsn := envFlag(fs, "dsn", "HEARTH_DATABASE_URL", "Postgres URL, or HEARTH_DATABASE_URL")
	as := fs.String("as", "", "email of the super admin merging them (required)")
	from := fs.String("from", "", "the account to empty, by principal id (required)")
	into := fs.String("into", "", "the account that keeps everything, by principal id (required)")
	reason := fs.String("reason", "", "why, written to the audit log (required)")
	apply := fs.Bool("apply", false, "do it. Without this the job runs and is rolled back")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *as == "" || *from == "" || *into == "" || strings.TrimSpace(*reason) == "" {
		return errors.New("-as, -from, -into and -reason are required")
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
	return mergePeople(ctx, pools.Web, orgID, actor, *from, *into, strings.TrimSpace(*reason), *apply, os.Stdout)
}

// mergeSkip are the tables whose rows stay where they are.
var mergeSkip = map[string]bool{
	"audit_log":         true, // append only; it keeps naming who did each thing
	"user_identities":   true, // the sign-in of the account that is being emptied
	"local_credentials": true,
	"sessions":          true,
	"password_links":    true,
	"orgs":              true,
}

type moveCount struct {
	table, column string
	moved, kept   int
}

func mergePeople(ctx context.Context, db *pgxpool.Pool, orgID, actor, from, into, reason string, apply bool, w io.Writer) error {
	if from == into {
		return errors.New("-from and -into are the same account")
	}
	if _, err := personByID(ctx, db, orgID, from); err != nil {
		return fmt.Errorf("%w (nothing was changed)", err)
	}
	if _, err := personByID(ctx, db, orgID, into); err != nil {
		return fmt.Errorf("%w (nothing was changed)", err)
	}
	var guestFrom, guestInto bool
	if err := db.QueryRow(ctx, `SELECT COALESCE((SELECT guest FROM principals WHERE id=$1::uuid), false), COALESCE((SELECT guest FROM principals WHERE id=$2::uuid), false)`, from, into).Scan(&guestFrom, &guestInto); err == nil && guestFrom != guestInto {
		return errors.New("one of the two is a guest and the other is not: a guest is never merged into staff or the reverse (nothing was changed)")
	}
	owner, err := ownerOf(ctx, db, orgID)
	if err != nil {
		return err
	}
	if from == owner {
		return errors.New("the owner's account is never the one emptied (nothing was changed)")
	}

	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	cols, err := principalColumns(ctx, tx)
	if err != nil {
		return err
	}
	var counts []moveCount
	for _, c := range cols {
		if mergeSkip[c.table] {
			continue
		}
		moved, kept, err := moveRows(ctx, tx, fmt.Sprintf(`UPDATE %s SET %s = $1::uuid WHERE %s = $2::uuid`, c.table, c.column, c.column),
			fmt.Sprintf(`SELECT ctid::text FROM %s WHERE %s = $1::uuid`, c.table, c.column),
			fmt.Sprintf(`UPDATE %s SET %s = $1::uuid WHERE ctid = $2::tid`, c.table, c.column), into, from)
		if err != nil {
			return fmt.Errorf("%s.%s: %w (nothing was changed)", c.table, c.column, err)
		}
		if moved+kept > 0 {
			counts = append(counts, moveCount{c.table, c.column, moved, kept})
		}
	}
	// A grant names its subject by key, not by a column that references principals.
	moved, kept, err := moveRows(ctx, tx,
		`UPDATE grants SET subject_key = 'principal:' || $1 WHERE subject_key = 'principal:' || $2`,
		`SELECT ctid::text FROM grants WHERE subject_key = 'principal:' || $1`,
		`UPDATE grants SET subject_key = 'principal:' || $1 WHERE ctid = $2::tid`, into, from)
	if err != nil {
		return fmt.Errorf("grants.subject_key: %w (nothing was changed)", err)
	}
	if moved+kept > 0 {
		counts = append(counts, moveCount{"grants", "subject_key", moved, kept})
	}
	// A share both accounts held keeps the stronger of the two on the account that stays, so the person does not
	// lose a level they had under the other one. The old row stays where it is.
	if kept > 0 {
		ct, err := tx.Exec(ctx, `
			UPDATE grants s SET level = l.level, expires_at = l.expires_at
			  FROM grants l
			 WHERE l.subject_key = 'principal:' || $2 AND s.subject_key = 'principal:' || $1
			   AND l.entity_type = s.entity_type AND l.entity_id = s.entity_id AND l.level > s.level`, into, from)
		if err != nil {
			return fmt.Errorf("raising shared grants: %w (nothing was changed)", err)
		}
		if ct.RowsAffected() > 0 {
			fmt.Fprintf(w, "  %d shared grants raised to the stronger level of the two\n", ct.RowsAffected())
		}
	}

	sort.Slice(counts, func(i, j int) bool { return counts[i].table+counts[i].column < counts[j].table+counts[j].column })
	var totalMoved, totalKept int
	for _, c := range counts {
		fmt.Fprintf(w, "  %-28s %-14s moved %4d", c.table, c.column, c.moved)
		if c.kept > 0 {
			fmt.Fprintf(w, "  kept on the old account %d (the new one already holds it)", c.kept)
		}
		fmt.Fprintln(w)
		totalMoved += c.moved
		totalKept += c.kept
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		OrgID: orgID, ActorID: actor, Action: "person.merge", EntityType: "principal", EntityID: into,
		Before: map[string]any{"from": from}, After: map[string]any{"into": into, "moved": totalMoved, "kept": totalKept, "reason": reason},
	}); err != nil {
		return err
	}
	if !apply {
		fmt.Fprintf(w, "would move %d rows from %s into %s (%d stay on the old account); nothing changed, add -apply\n", totalMoved, from, into, totalKept)
		return nil
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	svc := auth.New(db, authz.New(db), false)
	if err := svc.SetPersonStatus(ctx, orgID, actor, from, "suspended"); err != nil {
		return fmt.Errorf("moved %d rows, but suspending the emptied account failed: %w", totalMoved, err)
	}
	fmt.Fprintf(w, "moved %d rows from %s into %s (%d stay on the old account, same fact twice); the old account is suspended, not deleted. Reason: %s\n", totalMoved, from, into, totalKept, reason)
	return nil
}

func ownerOf(ctx context.Context, db *pgxpool.Pool, orgID string) (string, error) {
	var id string
	err := db.QueryRow(ctx, `SELECT id::text FROM principals WHERE org_id = $1 AND kind = 'user' ORDER BY created_at LIMIT 1`, orgID).Scan(&id)
	return id, err
}

type fkColumn struct{ table, column string }

// principalColumns is every single-column foreign key that references principals(id), by table and column.
func principalColumns(ctx context.Context, tx pgx.Tx) ([]fkColumn, error) {
	rows, err := tx.Query(ctx, `
		SELECT c.conrelid::regclass::text, a.attname
		  FROM pg_constraint c
		  JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = c.conkey[1]
		 WHERE c.contype = 'f' AND c.confrelid = 'principals'::regclass AND array_length(c.conkey, 1) = 1
		 ORDER BY 1, 2`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []fkColumn
	for rows.Next() {
		var c fkColumn
		if err := rows.Scan(&c.table, &c.column); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// moveRows runs bulk, which moves every matching row at once; when a unique key refuses it, it goes row by row and
// leaves the ones that clash. Anything but a unique violation is an error. Each attempt is inside a savepoint so a
// refusal does not poison the transaction.
func moveRows(ctx context.Context, tx pgx.Tx, bulk, list, one, into, from string) (moved, kept int, err error) {
	sp, err := tx.Begin(ctx)
	if err != nil {
		return 0, 0, err
	}
	ct, err := sp.Exec(ctx, bulk, into, from)
	if err == nil {
		if err := sp.Commit(ctx); err != nil {
			return 0, 0, err
		}
		return int(ct.RowsAffected()), 0, nil
	}
	_ = sp.Rollback(ctx)
	if !isUnique(err) {
		return 0, 0, err
	}
	rows, err := tx.Query(ctx, list, from)
	if err != nil {
		return 0, 0, err
	}
	var ctids []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			rows.Close()
			return 0, 0, err
		}
		ctids = append(ctids, c)
	}
	rows.Close()
	for _, c := range ctids {
		sp, err := tx.Begin(ctx)
		if err != nil {
			return 0, 0, err
		}
		if _, err := sp.Exec(ctx, one, into, c); err != nil {
			_ = sp.Rollback(ctx)
			if !isUnique(err) {
				return 0, 0, err
			}
			kept++
			continue
		}
		if err := sp.Commit(ctx); err != nil {
			return 0, 0, err
		}
		moved++
	}
	return moved, kept, nil
}

func isUnique(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}
