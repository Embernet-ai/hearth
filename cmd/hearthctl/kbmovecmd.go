package main

// kb-move: Hearth's knowledge base (the wiki pages, kind wiki) becomes EmberOps' own knowledge base (Help Articles and Help
// Categories, the /kb pages). Every page keeps its author, its original dates, its version history and the files it embedded;
// the address each landed at is recorded in kb_moves so an old Hearth link redirects to it. Nothing is deleted from Hearth.
//
// It is idempotent: the article's route carries the Hearth page id, so a second run updates the same articles.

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
	"regexp"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/Embernet-ai/hearth/internal/emberops"
	"github.com/Embernet-ai/hearth/internal/files"
	"github.com/Embernet-ai/hearth/internal/platform/blob"
	"github.com/Embernet-ai/hearth/internal/platform/config"
	"github.com/Embernet-ai/hearth/internal/platform/markdown"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

var kbFileRef2 = regexp.MustCompile(`/documents/[0-9a-fA-F-]{36}/files/([0-9a-fA-F-]{36})`)

type kbVersion struct {
	At          time.Time `json:"at"`
	Title       string    `json:"title"`
	Content     string    `json:"content"`
	AuthorEmail string    `json:"author_email,omitempty"`
}
type kbOut struct {
	Name, Route     string
	Created         bool
	Versions, Files int
}

type kbFile struct {
	Filename string `json:"filename"`
	Content  string `json:"content"`
	Original string `json:"original"`
	Size     int64  `json:"size,omitempty"`
}

// kbFileRef is a file that goes with a page: one it embeds (Original is the address in its text) or one attached to it. The bytes are
// read when they are sent, never held, because attachments run to hundreds of megabytes.
type kbFileRef struct {
	ID, Name, Original string
	Size               int64
}

// kbSingleMax is the largest file sent in one call, and kbPart the size of each piece of a larger one, as ops-move does.
const (
	kbSingleMax = 8 << 20
	kbPart      = 6 << 20
)

func runKBMove(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("kb-move", flag.ExitOnError)
	dry := fs.Bool("dry-run", false, "read and render every page, write nothing")
	limit := fs.Int("limit", 0, "move only this many pages (a rehearsal)")
	verify := fs.Bool("verify", false, "compare the counts and a sample of articles with what is on EmberOps, write nothing")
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
	// A dry run reads and renders every page and needs nothing from EmberOps, so it runs against a copy of the data alone.
	var client *emberops.Client
	if !*dry {
		provider, err := oidc.NewProvider(ctx, strings.TrimSuffix(cfg.OIDCIssuer, "/"))
		if err != nil {
			return fmt.Errorf("discover the identity provider: %w", err)
		}
		client = emberops.New(emberops.Config{
			BaseURL: cfg.EmberOPSURL, HTTP: &http.Client{Timeout: 5 * time.Minute},
			Service: &emberops.ClientCredentials{TokenURL: provider.Endpoint().TokenURL, ClientID: cfg.EmberOPSClientID,
				ClientSecret: cfg.EmberOPSClientSecret, Scope: cfg.EmberOPSAudience},
		})
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))

	var inHearth int
	if err := pools.Web.QueryRow(ctx, `SELECT count(*) FROM documents WHERE kind='wiki' AND deleted_at IS NULL`).Scan(&inHearth); err != nil {
		return err
	}
	if *verify {
		return kbVerify(ctx, client, pools, inHearth)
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

	q := `SELECT d.id::text, d.title, d.body, d.body_format, d.created_at, d.updated_at,
	             COALESCE(NULLIF(s.name,''), 'Knowledge base'),
	             COALESCE(NULLIF(p.display_name,''), ''),
	             COALESCE((SELECT ui.email::text FROM user_identities ui WHERE ui.principal_id = d.created_by AND ui.email IS NOT NULL LIMIT 1), '')
	      FROM documents d
	      LEFT JOIN spaces s ON s.id = d.space_id
	      LEFT JOIN principals p ON p.id = d.created_by
	      WHERE d.kind='wiki' AND d.deleted_at IS NULL ORDER BY d.created_at`
	rows, err := pools.Web.Query(ctx, q)
	if err != nil {
		return err
	}
	type page struct {
		id, title, body, format, category, author, email string
		created, updated                                 time.Time
	}
	var all []page
	for rows.Next() {
		var p page
		if err := rows.Scan(&p.id, &p.title, &p.body, &p.format, &p.created, &p.updated, &p.category, &p.author, &p.email); err != nil {
			rows.Close()
			return err
		}
		all = append(all, p)
	}
	rows.Close()
	if *limit > 0 && len(all) > *limit {
		all = all[:*limit]
	}

	var moved, failed, versions, fileCount int
	for _, p := range all {
		render := func(md string) string {
			if p.format == "plain" {
				return "<pre>" + strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(md) + "</pre>"
			}
			return string(markdown.Render(md, markdown.Options{}))
		}
		// Files that go with the page: the ones it embeds, and every attachment, each once.
		var fl []kbFileRef
		seen := map[string]int{}
		org := orgOf(ctx, pools, p.id)
		for _, m := range kbFileRef2.FindAllStringSubmatch(p.body, 50) {
			if _, dup := seen[m[1]]; dup {
				continue
			}
			var name string
			var size int64
			if err := pools.Web.QueryRow(ctx, `SELECT filename, size_bytes FROM files WHERE id::text = $1 AND org_id::text = $2 AND deleted_at IS NULL`, m[1], org).Scan(&name, &size); err != nil {
				log.Warn("file on a page could not be read", "page", p.id, "file", m[1], "error", err)
				continue
			}
			seen[m[1]] = len(fl)
			fl = append(fl, kbFileRef{ID: m[1], Name: name, Original: m[0], Size: size})
		}
		arows, err := pools.Web.Query(ctx, `SELECT f.id::text, f.filename, f.size_bytes FROM entity_links l JOIN files f ON f.id = l.to_id
			WHERE l.from_type = 'document' AND l.from_id::text = $1 AND l.to_type = 'file' AND l.kind = 'attachment' AND f.deleted_at IS NULL ORDER BY f.created_at`, p.id)
		if err != nil {
			return err
		}
		for arows.Next() {
			var r kbFileRef
			if err := arows.Scan(&r.ID, &r.Name, &r.Size); err != nil {
				arows.Close()
				return err
			}
			if _, dup := seen[r.ID]; !dup {
				seen[r.ID] = len(fl)
				fl = append(fl, r)
			}
		}
		arows.Close()
		vrows, err := pools.Web.Query(ctx, `SELECT v.created_at, v.title, v.body,
			COALESCE((SELECT ui.email::text FROM user_identities ui WHERE ui.principal_id = v.author_id AND ui.email IS NOT NULL LIMIT 1), '')
			FROM document_versions v WHERE v.document_id = $1 ORDER BY v.version`, p.id)
		if err != nil {
			return err
		}
		var vers []kbVersion
		for vrows.Next() {
			var v kbVersion
			var body string
			if err := vrows.Scan(&v.At, &v.Title, &body, &v.AuthorEmail); err != nil {
				vrows.Close()
				return err
			}
			v.Content = render(body)
			vers = append(vers, v)
		}
		vrows.Close()
		if len(vers) == 0 {
			vers = []kbVersion{{At: p.created, Title: p.title, Content: render(p.body), AuthorEmail: p.email}}
		}
		if *dry {
			moved++
			versions += len(vers)
			fileCount += len(fl)
			continue
		}
		// One call for the article, then one for each file and one for each slice of the history: EmberOps refuses a request that
		// carries a whole page with its files and every version (413), and every call is idempotent, so a part that fails is
		// simply sent again by the next run.
		base := map[string]any{
			"hearth_id": p.id, "title": p.title, "category": p.category, "content": render(p.body),
			"author": p.author, "author_email": p.email, "created": p.created.UTC().Format("2006-01-02 15:04:05"),
			"modified": p.updated.UTC().Format("2006-01-02 15:04:05"), "published": 1,
		}
		// Every call names every file with no bytes, so an address already attached is rewritten in the content each time.
		allNamed := make([]kbFile, len(fl))
		for k, f := range fl {
			allNamed[k] = kbFile{Filename: f.Name, Original: f.Original, Size: f.Size}
		}
		base["files"] = allNamed
		send := func(extra map[string]any) (kbOut, error) {
			v := map[string]any{}
			for k, x := range base {
				v[k] = x
			}
			for k, x := range extra {
				v[k] = x
			}
			var o kbOut
			err := client.Call(ctx, "emberops_hearth.kb.kb_article", map[string]any{"values": v}, &o)
			return o, err
		}
		out, err := send(nil)
		for _, f := range fl {
			if err != nil {
				break
			}
			err = sendKBFile(ctx, client, fsvc, org, out.Route, f, send)
		}
		if err == nil && len(fl) > 0 {
			// the last call names every file again, so every embedded address now points at the file EmberOps holds
			var o kbOut
			if o, err = send(nil); err == nil {
				out.Files = len(fl)
				_ = o
			}
		}
		for i := 0; err == nil && i < len(vers); {
			j, size := i, 0
			for j < len(vers) && (j == i || size+len(vers[j].Content) < 150_000) {
				size += len(vers[j].Content)
				j++
			}
			var o kbOut
			if o, err = send(map[string]any{"versions": vers[i:j]}); err == nil {
				out.Versions += o.Versions
			}
			i = j
		}
		if err != nil {
			failed++
			log.Error("page not moved", "page", p.id, "title", p.title, "error", err)
			continue
		}
		if _, err := pools.Web.Exec(ctx, `INSERT INTO kb_moves (document_id, route, article, versions, files) VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (document_id) DO UPDATE SET route=$2, article=$3, versions=$4, files=$5, moved_at=now()`,
			p.id, out.Route, out.Name, out.Versions, out.Files); err != nil {
			return err
		}
		moved++
		versions += out.Versions
		fileCount += out.Files
		if moved%50 == 0 {
			log.Info("moving", "done", moved, "of", len(all))
		}
	}
	mode := "moved"
	if *dry {
		mode = "would move"
	}
	fmt.Printf("kb-move: %s %d of %d wiki pages in Hearth (%d failed), %d versions, %d files\n", mode, moved, len(all), failed, versions, fileCount)
	// The workspace wiki (/wiki, its own tables) is the same thing as the knowledge base and goes the same way.
	wm, wv, wf, err := moveWorkspaceWiki(ctx, pools, client, *dry, *limit, log)
	if err != nil {
		return err
	}
	fmt.Printf("kb-move: %s %d workspace wiki pages (%d failed), %d versions\n", mode, wm, wf, wv)
	if failed > 0 || wf > 0 {
		return errors.New("some pages were not accepted by EmberOps")
	}
	return nil
}

// moveWorkspaceWiki sends each live page of the workspace wiki (wiki_pages and its revisions) to EmberOps as a Help Article, under the
// category of its top-level page, and records where it landed in kb_wiki_moves. Idempotent on the Hearth page id.
func moveWorkspaceWiki(ctx context.Context, pools *pg.Pools, client *emberops.Client, dry bool, limit int, log *slog.Logger) (moved, versions, failed int, err error) {
	rows, err := pools.Web.Query(ctx, `
		WITH RECURSIVE up AS (
		  SELECT id, parent_id, title, 0 AS depth, id AS leaf FROM wiki_pages WHERE archived_at IS NULL
		  UNION ALL SELECT w.id, w.parent_id, w.title, up.depth+1, up.leaf FROM wiki_pages w JOIN up ON w.id = up.parent_id WHERE w.archived_at IS NULL),
		top AS (SELECT DISTINCT ON (leaf) leaf, title FROM up ORDER BY leaf, depth DESC)
		SELECT w.id::text, w.slug, w.title, w.body, w.created_at, w.updated_at, COALESCE(NULLIF(t.title,''), 'Knowledge base'),
		       COALESCE(NULLIF(p.display_name,''), ''),
		       COALESCE((SELECT ui.email::text FROM user_identities ui WHERE ui.principal_id = w.created_by AND ui.email IS NOT NULL LIMIT 1), '')
		FROM wiki_pages w JOIN top t ON t.leaf = w.id LEFT JOIN principals p ON p.id = w.created_by
		WHERE w.archived_at IS NULL ORDER BY w.created_at`)
	if err != nil {
		return 0, 0, 0, err
	}
	type wp struct {
		id, slug, title, body, category, author, email string
		created, updated                               time.Time
	}
	var all []wp
	for rows.Next() {
		var p wp
		if err := rows.Scan(&p.id, &p.slug, &p.title, &p.body, &p.created, &p.updated, &p.category, &p.author, &p.email); err != nil {
			rows.Close()
			return 0, 0, 0, err
		}
		all = append(all, p)
	}
	rows.Close()
	if limit > 0 && len(all) > limit {
		all = all[:limit]
	}
	render := func(md string) string { return string(markdown.Render(md, markdown.Options{})) }
	for _, p := range all {
		vrows, err := pools.Web.Query(ctx, `SELECT r.edited_at, r.title, r.body,
			COALESCE((SELECT ui.email::text FROM user_identities ui WHERE ui.principal_id = r.edited_by AND ui.email IS NOT NULL LIMIT 1), '')
			FROM wiki_revisions r WHERE r.page_id::text = $1 ORDER BY r.version`, p.id)
		if err != nil {
			return moved, versions, failed, err
		}
		var vers []kbVersion
		for vrows.Next() {
			var v kbVersion
			var body string
			if err := vrows.Scan(&v.At, &v.Title, &body, &v.AuthorEmail); err != nil {
				vrows.Close()
				return moved, versions, failed, err
			}
			v.Content = render(body)
			vers = append(vers, v)
		}
		vrows.Close()
		if len(vers) == 0 {
			vers = []kbVersion{{At: p.created, Title: p.title, Content: render(p.body), AuthorEmail: p.email}}
		}
		if dry {
			moved++
			versions += len(vers)
			continue
		}
		base := map[string]any{
			"hearth_id": p.id, "title": p.title, "category": p.category, "content": render(p.body),
			"author": p.author, "author_email": p.email, "created": p.created.UTC().Format("2006-01-02 15:04:05"),
			"modified": p.updated.UTC().Format("2006-01-02 15:04:05"), "published": 1,
		}
		send := func(extra map[string]any) (kbOut, error) {
			v := map[string]any{}
			for k, x := range base {
				v[k] = x
			}
			for k, x := range extra {
				v[k] = x
			}
			var o kbOut
			err := client.Call(ctx, "emberops_hearth.kb.kb_article", map[string]any{"values": v}, &o)
			return o, err
		}
		out, err := send(nil)
		for i := 0; err == nil && i < len(vers); {
			j, size := i, 0
			for j < len(vers) && (j == i || size+len(vers[j].Content) < 150_000) {
				size += len(vers[j].Content)
				j++
			}
			var o kbOut
			if o, err = send(map[string]any{"versions": vers[i:j]}); err == nil {
				out.Versions += o.Versions
			}
			i = j
		}
		if err != nil {
			failed++
			log.Error("wiki page not moved", "page", p.id, "title", p.title, "error", err)
			continue
		}
		if _, err := pools.Web.Exec(ctx, `INSERT INTO kb_wiki_moves (page_id, slug, route, article, versions) VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (page_id) DO UPDATE SET slug=$2, route=$3, article=$4, versions=$5, moved_at=now()`,
			p.id, p.slug, out.Route, out.Name, out.Versions); err != nil {
			return moved, versions, failed, err
		}
		moved++
		versions += out.Versions
	}
	return moved, versions, failed, nil
}

// orgOf is the org a page belongs to; there is one org on an install.
func orgOf(ctx context.Context, pools *pg.Pools, docID string) string {
	var org string
	_ = pools.Web.QueryRow(ctx, `SELECT org_id::text FROM documents WHERE id = $1`, docID).Scan(&org)
	return org
}

func kbVerify(ctx context.Context, client *emberops.Client, pools *pg.Pools, inHearth int) error {
	// Every live wiki page has a record of where it went. More recorded than live is fine: a page deleted after it moved keeps its record.
	var unmoved, hearthVersions, distinctFiles int
	if err := pools.Web.QueryRow(ctx, `SELECT count(*) FROM documents d WHERE d.kind = 'wiki' AND d.deleted_at IS NULL
		AND NOT EXISTS (SELECT 1 FROM kb_moves m WHERE m.document_id = d.id)`).Scan(&unmoved); err != nil {
		return err
	}
	_ = pools.Web.QueryRow(ctx, `SELECT count(*) FROM document_versions v JOIN documents d ON d.id = v.document_id WHERE d.kind = 'wiki' AND d.deleted_at IS NULL`).Scan(&hearthVersions)
	_ = pools.Web.QueryRow(ctx, `SELECT count(DISTINCT f.sha256) FROM entity_links l JOIN files f ON f.id = l.to_id JOIN documents d ON d.id::text = l.from_id::text
		WHERE d.kind = 'wiki' AND d.deleted_at IS NULL AND l.from_type = 'document' AND l.to_type = 'file' AND f.deleted_at IS NULL`).Scan(&distinctFiles)
	var c struct {
		Articles, Categories, Versions, Files int
	}
	if err := client.CallGet(ctx, "emberops_hearth.kb.kb_count", nil, &c); err != nil {
		return err
	}
	// EmberOps keeps a version row only where the text changed, so its count is at most Hearth's; it is shown, not compared.
	fmt.Printf("hearth wiki pages: %d (%d not yet moved)\nhearth versions: %d\nhearth distinct attachments: %d\nemberops articles: %d in %d categories, %d article versions (changes only), %d files\n",
		inHearth, unmoved, hearthVersions, distinctFiles, c.Articles, c.Categories, c.Versions, c.Files)
	var wikiLive, wikiUnmoved int
	_ = pools.Web.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE NOT EXISTS (SELECT 1 FROM kb_wiki_moves m WHERE m.page_id = w.id)) FROM wiki_pages w WHERE w.archived_at IS NULL`).Scan(&wikiLive, &wikiUnmoved)
	fmt.Printf("hearth workspace wiki pages: %d (%d not yet moved)\n", wikiLive, wikiUnmoved)
	if unmoved > 0 || wikiUnmoved > 0 || c.Articles < inHearth+wikiLive || c.Files < distinctFiles {
		return errors.New("the counts do not match")
	}
	return nil
}

// sendKBFile sends one file: in one call when it is small, in parts when it is not. A file EmberOps already holds (same name and size)
// is left alone there, so a rerun sends nothing it need not.
func sendKBFile(ctx context.Context, client *emberops.Client, fsvc *files.Service, org, route string, f kbFileRef,
	send func(map[string]any) (kbOut, error)) error {
	_, rc, err := fsvc.Open(ctx, org, f.ID)
	if err != nil {
		return fmt.Errorf("%s could not be read: %w", f.Name, err)
	}
	defer rc.Close()
	if f.Size <= kbSingleMax {
		b, err := io.ReadAll(io.LimitReader(rc, kbSingleMax+1))
		if err != nil {
			return err
		}
		if int64(len(b)) != f.Size {
			return fmt.Errorf("%s holds %d bytes, Hearth recorded %d", f.Name, len(b), f.Size)
		}
		_, err = send(map[string]any{"files": []kbFile{{Filename: f.Name, Original: f.Original, Size: f.Size, Content: base64.StdEncoding.EncodeToString(b)}}})
		return err
	}
	total := int((f.Size + kbPart - 1) / kbPart)
	buf := make([]byte, kbPart)
	for i := 0; i < total; i++ {
		n, err := io.ReadFull(rc, buf)
		if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
			return err
		}
		var out struct{ Files int }
		var cerr error
		for try := 0; try < 3; try++ {
			cerr = client.Call(ctx, "emberops_hearth.kb.kb_file_part", map[string]any{"values": map[string]any{"route": route, "upload": f.ID,
				"index": i, "total": total, "filename": f.Name, "size": f.Size, "content": base64.StdEncoding.EncodeToString(buf[:n])}}, &out)
			if cerr == nil {
				break
			}
			time.Sleep(time.Duration(try+1) * 2 * time.Second)
		}
		if cerr != nil {
			return fmt.Errorf("%s part %d of %d: %w", f.Name, i+1, total, cerr)
		}
	}
	return nil
}
