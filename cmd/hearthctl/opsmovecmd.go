package main

// ops-move: Hearth's plant work becomes EmberOps' own. Work orders (Maintenance Work Order) and assets (Asset) already live there as
// records; what Hearth kept beside them does not: the comments people wrote, the files attached, and the earlier versions of the text.
// This brings every one across with its author and date, makes sure every work order exists there at all, and records where each
// landed in ops_moves so an old Hearth link opens the record. Nothing is deleted from Hearth: its rows stay as the archive.
//
// Idempotent: the EmberOps side finds a comment by its Hearth message id, a file by name and hash, a version by date.

import (
	"context"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/Embernet-ai/hearth/internal/emberops"
	"github.com/Embernet-ai/hearth/internal/emberops/migrate"
	"github.com/Embernet-ai/hearth/internal/files"
	"github.com/Embernet-ai/hearth/internal/platform/blob"
	"github.com/Embernet-ai/hearth/internal/platform/config"
	"github.com/Embernet-ai/hearth/internal/platform/markdown"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

type opsComment struct {
	ID          string    `json:"id"`
	At          time.Time `json:"at"`
	Author      string    `json:"author,omitempty"`
	AuthorEmail string    `json:"author_email,omitempty"`
	Body        string    `json:"body"`
}
type opsVersion struct {
	At          time.Time `json:"at"`
	Title       string    `json:"title"`
	Body        string    `json:"body"`
	AuthorEmail string    `json:"author_email,omitempty"`
}
type opsFile struct {
	Filename    string    `json:"filename"`
	Content     string    `json:"content"`
	At          time.Time `json:"at"`
	AuthorEmail string    `json:"author_email,omitempty"`
}

// opsKinds maps a Hearth document kind to the EmberOps doctype that holds it.
var opsKinds = map[string]string{"work_order": "Maintenance Work Order", "asset": "Asset", "purchase_order": "Purchase Order"}

func runOpsMove(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("ops-move", flag.ExitOnError)
	dry := fs.Bool("dry-run", false, "read and render everything, write nothing")
	limit := fs.Int("limit", 0, "move only this many records (a rehearsal)")
	verify := fs.Bool("verify", false, "compare the counts with what is on EmberOps, write nothing")
	skipMigrate := fs.Bool("skip-migrate", false, "do not first make sure every work order exists on EmberOps")
	_ = fs.Parse(args)

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if !*dry && !cfg.EmberOPSBackend() {
		return errors.New("set HEARTH_BACKEND=emberops and the HEARTH_EMBEROPS_* settings in this command's environment")
	}
	pools, err := pg.Open(ctx, pg.DefaultOptions(cfg.DatabaseURL))
	if err != nil {
		return fmt.Errorf("connect to postgres: %w", err)
	}
	defer pools.Close()
	var client *emberops.Client
	if !*dry {
		provider, err := oidc.NewProvider(ctx, strings.TrimSuffix(cfg.OIDCIssuer, "/"))
		if err != nil {
			return fmt.Errorf("discover the identity provider: %w", err)
		}
		client = emberops.New(emberops.Config{
			BaseURL: cfg.EmberOPSURL, HTTP: &http.Client{Timeout: 15 * time.Minute},
			Service: &emberops.ClientCredentials{TokenURL: provider.Endpoint().TokenURL, ClientID: cfg.EmberOPSClientID,
				ClientSecret: cfg.EmberOPSClientSecret, Scope: cfg.EmberOPSAudience},
		})
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if *verify {
		return opsVerify(ctx, client, pools)
	}

	// Every work order must exist on EmberOps before its history can follow it. Only the ones it lacks are sent: a record it already
	// holds is never written again, so nothing edited there is overwritten, and no migration progress is kept in Hearth.
	if !*dry && !*skipMigrate {
		rows, err := client.ListAll(ctx, emberops.ListQuery{Doctype: "Maintenance Work Order", Fields: []string{"hearth_id"},
			Filters: []emberops.Filter{{Field: "hearth_id", Op: "is", Value: "set"}}}, 0)
		if err != nil {
			return fmt.Errorf("read the work orders EmberOps holds: %w", err)
		}
		held := map[string]bool{}
		for _, r := range rows {
			held[r.S("hearth_id")] = true
		}
		missing := map[string]bool{}
		mrows, err := pools.Web.Query(ctx, `SELECT id::text FROM documents WHERE kind = 'work_order'`)
		if err != nil {
			return err
		}
		for mrows.Next() {
			var id string
			if err := mrows.Scan(&id); err != nil {
				mrows.Close()
				return err
			}
			if !held[id] {
				missing[id] = true
			}
		}
		mrows.Close()
		log.Info("work orders EmberOps lacks", "count", len(missing))
		if len(missing) > 0 {
			opts := migrate.Options{OnlyIDs: missing, BatchSize: 200, Loc: cfg.EmberOPSTimezone, Only: []string{"work orders"},
				CRMParties: cfg.EmberOPSCRMParties == "emberops", CurrencyUnit: 0.01, Log: log}
			rep, err := migrate.NewRunner(pools.Web, client).Run(ctx, opts)
			rep.Write(os.Stdout)
			if err != nil {
				return err
			}
			if !rep.Ok() {
				return errors.New("some work orders were not accepted by EmberOps")
			}
		}
	}

	storeCfg, err := config.LoadStorage("HEARTH_")
	if err != nil {
		return err
	}
	store, err := blob.Open(ctx, storeCfg)
	if err != nil {
		return fmt.Errorf("open the object store: %w", err)
	}
	fsvc := files.New(pools.Web, store)

	rows, err := pools.Web.Query(ctx, `SELECT d.id::text, d.kind, d.org_id::text FROM documents d
		WHERE d.kind IN ('work_order','asset','purchase_order') ORDER BY d.kind, d.created_at`)
	if err != nil {
		return err
	}
	type rec struct{ id, kind, org string }
	var all []rec
	for rows.Next() {
		var r rec
		if err := rows.Scan(&r.id, &r.kind, &r.org); err != nil {
			rows.Close()
			return err
		}
		all = append(all, r)
	}
	rows.Close()
	if *limit > 0 && len(all) > *limit {
		all = all[:*limit]
	}

	var done, failed, nc, nf, nv, tooBig, fileFailed int
	for _, r := range all {
		comments, err := opsComments(ctx, pools, r.id)
		if err != nil {
			return err
		}
		versions, err := opsVersions(ctx, pools, r.id)
		if err != nil {
			return err
		}
		refs, err := opsFileRefs(ctx, pools, r.id)
		if err != nil {
			return err
		}
		if *dry {
			done++
			nc += len(comments)
			nv += len(versions)
			for _, ref := range refs {
				if ref.Size > opsMaxFile {
					tooBig++
					continue
				}
				if _, err := readOpsFile(ctx, fsvc, r.org, ref); err != nil {
					log.Warn("an attached file could not be read", "document", r.id, "file", ref.ID, "error", err)
					continue
				}
				nf++
			}
			continue
		}
		var out struct {
			Name     string
			Doctype  string
			Comments int
			Files    int
			Versions int
		}
		err = client.Call(ctx, "emberops_hearth.ops_move.work_order_history", map[string]any{"values": map[string]any{
			"hearth_id": r.id, "doctype": opsKinds[r.kind], "comments": comments, "files": []opsFile{}, "versions": versions}}, &out)
		if err != nil {
			failed++
			log.Error("record not moved", "id", r.id, "kind", r.kind, "error", err)
			continue
		}
		// Each file goes in a call of its own, read just before it is sent, so a record with many large files never holds them all.
		// The EmberOps side finds a file it already holds by name and hash, so a rerun sends it again and writes nothing. A file over
		// the cap, or one EmberOps will not take, is reported and left in Hearth's archive; the rest of the record is still moved.
		sent := 0
		for _, ref := range refs {
			if ref.Size > opsMaxFile {
				tooBig++
				log.Warn("a file is over the size the move carries, left in Hearth's archive", "document", r.id, "file", ref.ID, "name", ref.Name, "bytes", ref.Size)
				continue
			}
			f, err := readOpsFile(ctx, fsvc, r.org, ref)
			if err != nil {
				fileFailed++
				log.Warn("an attached file could not be read", "document", r.id, "file", ref.ID, "error", err)
				continue
			}
			var one struct{ Files int }
			if err := client.Call(ctx, "emberops_hearth.ops_move.work_order_history", map[string]any{"values": map[string]any{
				"hearth_id": r.id, "doctype": opsKinds[r.kind], "files": []opsFile{f}}}, &one); err != nil {
				fileFailed++
				log.Warn("a file was not taken", "document", r.id, "file", ref.ID, "name", ref.Name, "error", err)
				continue
			}
			sent++
			out.Files += one.Files
		}
		// The totals are what EmberOps holds for the record, not what this call wrote, so a second run records the same numbers.
		if _, err := pools.Web.Exec(ctx, `INSERT INTO ops_moves (document_id, doctype, name, comments, files, versions) VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (document_id) DO UPDATE SET doctype=$2, name=$3, comments=$4, files=$5, versions=$6, moved_at=now()`,
			r.id, out.Doctype, out.Name, len(comments), sent, len(versions)); err != nil {
			return err
		}
		done++
		nc += out.Comments
		nf += out.Files
		nv += out.Versions
		if done%50 == 0 {
			log.Info("moving", "done", done, "of", len(all))
		}
	}
	mode := "moved"
	if *dry {
		mode = "would move"
	}
	if *dry {
		fmt.Printf("ops-move: %s %d of %d work orders, assets and purchase orders (%d failed); would add up to %d comments, %d files, %d versions; %d files are over %d MB and stay in Hearth's archive\n",
			mode, done, len(all), failed, nc, nf, nv, tooBig, opsMaxFile>>20)
	} else {
		fmt.Printf("ops-move: %s %d of %d work orders, assets and purchase orders (%d failed); this run wrote %d comments, %d files, %d versions; %d files over %d MB left in Hearth's archive, %d files not taken\n",
			mode, done, len(all), failed, nc, nf, nv, tooBig, opsMaxFile>>20, fileFailed)
	}
	if failed > 0 {
		return errors.New("some records were not accepted by EmberOps")
	}
	return nil
}

func opsComments(ctx context.Context, pools *pg.Pools, docID string) ([]opsComment, error) {
	rows, err := pools.Web.Query(ctx, `SELECT m.id::text, m.created_at, COALESCE(p.display_name,''), m.body,
		COALESCE((SELECT ui.email::text FROM user_identities ui WHERE ui.principal_id = m.author_id AND ui.email IS NOT NULL LIMIT 1), '')
		FROM messages m LEFT JOIN principals p ON p.id = m.author_id
		WHERE m.entity_type = 'document' AND m.entity_id::text = $1 AND m.deleted_at IS NULL ORDER BY m.created_at`, docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []opsComment
	for rows.Next() {
		var c opsComment
		var body string
		if err := rows.Scan(&c.ID, &c.At, &c.Author, &body, &c.AuthorEmail); err != nil {
			return nil, err
		}
		c.Body = string(markdown.Render(body, markdown.Options{}))
		out = append(out, c)
	}
	return out, rows.Err()
}

func opsVersions(ctx context.Context, pools *pg.Pools, docID string) ([]opsVersion, error) {
	rows, err := pools.Web.Query(ctx, `SELECT v.created_at, v.title, v.body,
		COALESCE((SELECT ui.email::text FROM user_identities ui WHERE ui.principal_id = v.author_id AND ui.email IS NOT NULL LIMIT 1), '')
		FROM document_versions v WHERE v.document_id = $1 ORDER BY v.version`, docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []opsVersion
	for rows.Next() {
		var v opsVersion
		if err := rows.Scan(&v.At, &v.Title, &v.Body, &v.AuthorEmail); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// opsMaxFile is the largest file the move carries: a file travels as base64 in one request, and EmberOps refuses a request bigger than
// its limit. A larger one stays in Hearth's archive, named in the log.
const opsMaxFile = 10 << 20

type opsFileRef struct {
	ID, Name, Email string
	Size            int64
	At              time.Time
}

// opsFileRefs lists a record's attachments without reading any of them.
func opsFileRefs(ctx context.Context, pools *pg.Pools, docID string) ([]opsFileRef, error) {
	rows, err := pools.Web.Query(ctx, `SELECT f.id::text, f.filename, f.size_bytes, f.created_at,
		COALESCE((SELECT ui.email::text FROM user_identities ui WHERE ui.principal_id = f.uploaded_by AND ui.email IS NOT NULL LIMIT 1), '')
		FROM entity_links l JOIN files f ON f.id = l.to_id
		WHERE l.from_type = 'document' AND l.from_id::text = $1 AND l.to_type = 'file' AND l.kind = 'attachment' AND f.deleted_at IS NULL
		ORDER BY f.created_at`, docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []opsFileRef
	for rows.Next() {
		var r opsFileRef
		if err := rows.Scan(&r.ID, &r.Name, &r.Size, &r.At, &r.Email); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// readOpsFile reads one attachment from the object store. Never more than the cap: a file that grew past it since it was listed is
// refused rather than cut short and sent as something it is not.
func readOpsFile(ctx context.Context, fsvc *files.Service, org string, ref opsFileRef) (opsFile, error) {
	meta, rc, err := fsvc.Open(ctx, org, ref.ID)
	if err != nil {
		return opsFile{}, err
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, opsMaxFile+1))
	if err != nil {
		return opsFile{}, err
	}
	if len(b) > opsMaxFile {
		return opsFile{}, fmt.Errorf("%s is over %d MB", meta.Filename, opsMaxFile>>20)
	}
	return opsFile{Filename: meta.Filename, Content: base64.StdEncoding.EncodeToString(b), At: ref.At, AuthorEmail: ref.Email}, nil
}

// opsVerify proves the move: every live work order and asset in Hearth exists on EmberOps, every comment is there, and every record is
// recorded for its redirect.
func opsVerify(ctx context.Context, client *emberops.Client, pools *pg.Pools) error {
	var c struct {
		WorkOrders     int               `json:"work_orders"`
		Comments       int               `json:"comments"`
		Files          int               `json:"files"`
		IDs            []string          `json:"ids"`
		Assets         [][]string        `json:"assets"`
		PurchaseOrders []string          `json:"purchase_orders"`
		Names          map[string]string `json:"names"`
	}
	if err := client.CallGet(ctx, "emberops_hearth.ops_move.work_order_counts", nil, &c); err != nil {
		return err
	}
	have := map[string]bool{}
	for _, id := range c.IDs {
		have[id] = true
	}
	for _, a := range c.Assets {
		have[a[0]] = true
	}
	for _, id := range c.PurchaseOrders {
		have[id] = true
	}
	rows, err := pools.Web.Query(ctx, `SELECT id::text, kind FROM documents WHERE kind IN ('work_order','asset','purchase_order') AND deleted_at IS NULL`)
	if err != nil {
		return err
	}
	var live, missing []string
	for rows.Next() {
		var id, kind string
		if err := rows.Scan(&id, &kind); err != nil {
			rows.Close()
			return err
		}
		live = append(live, id)
		if !have[id] {
			missing = append(missing, kind+" "+id)
		}
	}
	rows.Close()
	var recorded, msgs int
	_ = pools.Web.QueryRow(ctx, `SELECT count(*) FROM ops_moves`).Scan(&recorded)
	_ = pools.Web.QueryRow(ctx, `SELECT count(*) FROM messages m JOIN documents d ON d.id::text = m.entity_id::text
		WHERE m.entity_type = 'document' AND d.kind IN ('work_order','asset','purchase_order') AND m.deleted_at IS NULL`).Scan(&msgs)
	sort.Strings(missing)
	fmt.Printf("hearth live work orders, assets and purchase orders: %d\nmissing on emberops: %d\nrecorded as moved (redirects): %d\nhearth comments on them: %d\nemberops moved comments: %d\nemberops files on them: %d\n",
		len(live), len(missing), recorded, msgs, c.Comments, c.Files)
	for _, m := range missing {
		fmt.Println("  missing:", m)
	}
	if len(missing) > 0 || c.Comments < msgs || recorded < len(live) {
		return errors.New("the counts do not match")
	}
	return nil
}
