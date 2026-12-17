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

	var done, failed, nc, nf, nv, tooBig, big, fileFailed int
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
				if err := drainOpsFile(ctx, fsvc, r.org, ref); err != nil {
					log.Warn("an attached file could not be read", "document", r.id, "file", ref.ID, "error", err)
					continue
				}
				nf++
				if ref.Size > opsSingleMax {
					tooBig++
				}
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
		// Each file is read just before it is sent, so a record with many large files never holds them all. A file up to opsSingleMax
		// goes in one call; a larger one is streamed in parts of opsPart bytes, each its own call, and EmberOps joins them. The
		// EmberOps side finds a file or a part it already holds, so a rerun sends again and writes nothing. A file EmberOps will not
		// take is reported without failing the record.
		sent := 0
		for _, ref := range refs {
			n, err := sendOpsFile(ctx, client, fsvc, r.org, r.id, opsKinds[r.kind], ref)
			if err != nil {
				fileFailed++
				log.Warn("a file was not taken", "document", r.id, "file", ref.ID, "name", ref.Name, "bytes", ref.Size, "error", err)
				continue
			}
			sent++
			out.Files += n
			if ref.Size > opsSingleMax {
				big++
			}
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
		fmt.Printf("ops-move: %s %d of %d work orders, assets and purchase orders (%d failed); would add up to %d comments, %d files (%d of them over %d MB, sent in parts), %d versions\n",
			mode, done, len(all), failed, nc, nf, tooBig, opsSingleMax>>20, nv)
	} else {
		fmt.Printf("ops-move: %s %d of %d work orders, assets and purchase orders (%d failed); this run wrote %d comments, %d files (%d sent in parts), %d versions; %d files not taken\n",
			mode, done, len(all), failed, nc, nf, big, nv, fileFailed)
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

// opsSingleMax is the largest file sent in one call: a file travels as base64 in one request, and a request over the web tier's limit is
// refused. A larger file goes in parts of opsPart bytes.
const (
	opsSingleMax = 8 << 20
	opsPart      = 6 << 20
)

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

// drainOpsFile reads a file to its end and discards it: what a dry run does to prove the object store holds every byte.
func drainOpsFile(ctx context.Context, fsvc *files.Service, org string, ref opsFileRef) error {
	_, rc, err := fsvc.Open(ctx, org, ref.ID)
	if err != nil {
		return err
	}
	defer rc.Close()
	n, err := io.Copy(io.Discard, rc)
	if err != nil {
		return err
	}
	if n != ref.Size {
		return fmt.Errorf("%s holds %d bytes, Hearth recorded %d", ref.Name, n, ref.Size)
	}
	return nil
}

// sendOpsFile sends one attachment: in one call when it is small, in parts when it is not. It returns how many files EmberOps added.
func sendOpsFile(ctx context.Context, client *emberops.Client, fsvc *files.Service, org, docID, doctype string, ref opsFileRef) (int, error) {
	_, rc, err := fsvc.Open(ctx, org, ref.ID)
	if err != nil {
		return 0, err
	}
	defer rc.Close()
	call := func(method string, values map[string]any, out any) error {
		var err error
		for try := 0; try < 3; try++ {
			if err = client.Call(ctx, method, map[string]any{"values": values}, out); err == nil {
				return nil
			}
			time.Sleep(time.Duration(try+1) * 2 * time.Second)
		}
		return err
	}
	if ref.Size <= opsSingleMax {
		b, err := io.ReadAll(io.LimitReader(rc, opsSingleMax+1))
		if err != nil {
			return 0, err
		}
		if int64(len(b)) != ref.Size {
			return 0, fmt.Errorf("%s holds %d bytes, Hearth recorded %d", ref.Name, len(b), ref.Size)
		}
		var one struct{ Files int }
		err = call("emberops_hearth.ops_move.work_order_history", map[string]any{"hearth_id": docID, "doctype": doctype,
			"files": []opsFile{{Filename: ref.Name, Content: base64.StdEncoding.EncodeToString(b), At: ref.At, AuthorEmail: ref.Email}}}, &one)
		return one.Files, err
	}
	total := int((ref.Size + opsPart - 1) / opsPart)
	buf := make([]byte, opsPart)
	added := 0
	for i := 0; i < total; i++ {
		n, err := io.ReadFull(rc, buf)
		if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
			return added, err
		}
		var out struct{ Files int }
		if err := call("emberops_hearth.ops_move.file_part", map[string]any{"hearth_id": docID, "doctype": doctype, "upload": ref.ID,
			"index": i, "total": total, "filename": ref.Name, "size": ref.Size, "content": base64.StdEncoding.EncodeToString(buf[:n]),
			"at": ref.At, "author_email": ref.Email}, &out); err != nil {
			return added, fmt.Errorf("part %d of %d: %w", i+1, total, err)
		}
		added += out.Files
	}
	return added, nil
}

// opsVerify proves the move: every live work order and asset in Hearth exists on EmberOps, every comment is there, and every record is
// recorded for its redirect.
// hearthFilesOnMovedWork counts the distinct files attached to the moved records, by content hash. EmberOps keeps one file for
// identical content (the kept hash), however many records link it, so counting links would always read higher than what it holds.
const hearthFilesOnMovedWork = `SELECT count(DISTINCT f.sha256) FROM entity_links l JOIN files f ON f.id = l.to_id JOIN documents d ON d.id::text = l.from_id::text
	WHERE l.from_type = 'document' AND l.to_type = 'file' AND l.kind = 'attachment' AND f.deleted_at IS NULL
	  AND d.kind IN ('work_order','asset','purchase_order')`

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
	var hFiles int
	_ = pools.Web.QueryRow(ctx, hearthFilesOnMovedWork).Scan(&hFiles)
	sort.Strings(missing)
	fmt.Printf("hearth files on them: %d\n", hFiles)
	fmt.Printf("hearth live work orders, assets and purchase orders: %d\nmissing on emberops: %d\nrecorded as moved (redirects): %d\nhearth comments on them: %d\nemberops moved comments: %d\nemberops files on them: %d\n",
		len(live), len(missing), recorded, msgs, c.Comments, c.Files)
	for _, m := range missing {
		fmt.Println("  missing:", m)
	}
	if len(missing) > 0 || c.Comments < msgs || recorded < len(live) || c.Files < hFiles {
		return errors.New("the counts do not match")
	}
	return nil
}
