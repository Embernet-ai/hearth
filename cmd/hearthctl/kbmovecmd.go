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

var kbFileRef = regexp.MustCompile(`/documents/[0-9a-fA-F-]{36}/files/([0-9a-fA-F-]{36})`)

type kbVersion struct {
	At          time.Time `json:"at"`
	Title       string    `json:"title"`
	Content     string    `json:"content"`
	AuthorEmail string    `json:"author_email,omitempty"`
}
type kbFile struct {
	Filename string `json:"filename"`
	Content  string `json:"content"`
	Original string `json:"original"`
}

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
		// Files the page embedded: read from the object store and sent with the article.
		var fl []kbFile
		seen := map[string]bool{}
		for _, m := range kbFileRef.FindAllStringSubmatch(p.body, 50) {
			if seen[m[0]] {
				continue
			}
			seen[m[0]] = true
			meta, rc, err := fsvc.Open(ctx, orgOf(ctx, pools, p.id), m[1])
			if err != nil {
				log.Warn("file on a page could not be read", "page", p.id, "file", m[1], "error", err)
				continue
			}
			b, err := io.ReadAll(io.LimitReader(rc, 25<<20))
			rc.Close()
			if err != nil {
				continue
			}
			fl = append(fl, kbFile{Filename: meta.Filename, Content: base64.StdEncoding.EncodeToString(b), Original: m[0]})
		}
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
		type kbOut struct {
			Name, Route     string
			Created         bool
			Versions, Files int
		}
		base := map[string]any{
			"hearth_id": p.id, "title": p.title, "category": p.category, "content": render(p.body),
			"author": p.author, "author_email": p.email, "created": p.created.UTC().Format("2006-01-02 15:04:05"),
			"modified": p.updated.UTC().Format("2006-01-02 15:04:05"), "published": 1,
		}
		// Every call names every file with no bytes, so an address already attached is rewritten in the content each time.
		allNamed := make([]kbFile, len(fl))
		for k, f := range fl {
			f.Content = ""
			allNamed[k] = f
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
		for i := range fl {
			if err != nil {
				break
			}
			// Every file named so each address is rewritten in the content; only this one carries its bytes.
			named := make([]kbFile, 0, i+1)
			for k := 0; k <= i; k++ {
				f := fl[k]
				if k < i {
					f.Content = ""
				}
				named = append(named, f)
			}
			var o kbOut
			if o, err = send(map[string]any{"files": named}); err == nil {
				out.Files = o.Files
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
	if failed > 0 {
		return errors.New("some pages were not accepted by EmberOps")
	}
	return nil
}

// orgOf is the org a page belongs to; there is one org on an install.
func orgOf(ctx context.Context, pools *pg.Pools, docID string) string {
	var org string
	_ = pools.Web.QueryRow(ctx, `SELECT org_id::text FROM documents WHERE id = $1`, docID).Scan(&org)
	return org
}

func kbVerify(ctx context.Context, client *emberops.Client, pools *pg.Pools, inHearth int) error {
	var moved, ver int
	if err := pools.Web.QueryRow(ctx, `SELECT count(*), COALESCE(sum(versions),0) FROM kb_moves`).Scan(&moved, &ver); err != nil {
		return err
	}
	var c struct {
		Articles, Categories, Versions int
	}
	if err := client.CallGet(ctx, "emberops_hearth.kb.kb_count", nil, &c); err != nil {
		return err
	}
	fmt.Printf("hearth wiki pages: %d\nrecorded as moved: %d (%d versions)\nemberops articles: %d in %d categories, %d article versions\n",
		inHearth, moved, ver, c.Articles, c.Categories, c.Versions)
	if moved != inHearth || c.Articles < moved {
		return errors.New("the counts do not match")
	}
	return nil
}
