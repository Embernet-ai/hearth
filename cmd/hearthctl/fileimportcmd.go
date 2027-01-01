package main

// A file of any kind put into Hearth as a person's own, filed in a department, from the command line by a super admin. It is what the Files
// page's import does for that person, with the person as owner and the admin's name and reason in the audit log.
//
//	hearthctl file-import -as ADMIN -person EMAIL -space "Parent / Child" -file PATH -reason WHY [-title T] [-filename NAME]   what would be made
//	hearthctl file-import ... -apply                                                                                       make it
//
// The extension decides what it becomes, the same as the page: .pdf is a PDF in Files, .docx .odt .rtf .html .epub .md .txt open in the Documents
// editor, .xlsx .xlsm .xls .ods .csv .tsv open in Sheets, .pptx .odp open in Slides. Anything else (a video, a zip, a picture, a .loop) becomes a
// Document that holds the original file as its attachment, so it is kept whole and downloads as it came. A PDF and an "other" file keep the
// original as the attachment; a converted file is the editor copy, and the original stays where it came from.
//
// The -as person must be a super admin. The owner is -person: the document is made with their access, so it is theirs and they need the right to add
// to that department. A person who already owns a live item of that title in that department is left alone, so running it twice files it once.
// Every item writes one audit row, action file.import, with -as as the actor and the person, the department, the reason, the byte count and the SHA-256
// of the source in it. Nothing is written without -apply.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/Embernet-ai/hearth/internal/audit"
	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docexport"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/files"
	"github.com/Embernet-ai/hearth/internal/platform/blob"
	"github.com/Embernet-ai/hearth/internal/platform/config"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/sheets"
	"github.com/Embernet-ai/hearth/internal/slides"
)

const maxFileImport = 512 << 20

// importPlan is what a file turns into, decided from its name and bytes alone so a test needs no database.
type importPlan struct {
	Kind        string // docs.KindDoc, KindSheet, KindDeck or KindPDF
	Title       string
	Body        string            // the plain body of a sheet, a deck or a text document
	Rich        *docexport.Result // a converted Word, OpenDocument, RTF, HTML or EPUB document
	KeepOrig    bool              // attach the source file itself
	ContentType string
	Note        string // what became of it, for the dry run line
}

// planFileImport reads the file the way the Files page does and says what to make.
func planFileImport(filename, title string, data []byte) (importPlan, error) {
	if len(data) == 0 {
		return importPlan{}, errors.New("the file is empty")
	}
	ext := strings.ToLower(path.Ext(filename))
	if strings.TrimSpace(title) == "" {
		title = strings.TrimSpace(strings.TrimSuffix(path.Base(filename), path.Ext(filename)))
	}
	if title == "" {
		return importPlan{}, errors.New("the file has no name to title it by: pass -title")
	}
	p := importPlan{Title: title}
	switch ext {
	case ".pdf":
		head := data
		if len(head) > 1024 {
			head = head[:1024]
		}
		if !bytes.Contains(head, []byte("%PDF-")) {
			return importPlan{}, errors.New("that does not look like a PDF")
		}
		p.Kind, p.KeepOrig, p.ContentType, p.Note = docs.KindPDF, true, "application/pdf", "a PDF in Files"
	case ".docx", ".odt", ".rtf", ".html", ".htm", ".epub":
		var res *docexport.Result
		var err error
		switch ext {
		case ".docx":
			res, err = docexport.FromDOCX(data)
		case ".odt":
			res, err = docexport.FromODT(data)
		case ".rtf":
			res, err = docexport.FromRTF(data)
		case ".epub":
			res, err = docexport.FromEPUB(data)
		default:
			res, err = docexport.FromHTML(data)
		}
		if err != nil {
			return importPlan{}, fmt.Errorf("could not read it as a %s document: %w", strings.TrimPrefix(ext, "."), err)
		}
		p.Kind, p.Rich, p.Note = docs.KindDoc, res, "a Document"
	case ".md", ".markdown", ".txt", ".text":
		p.Kind, p.Body, p.Note = docs.KindDoc, strings.ToValidUTF8(string(data), "\uFFFD"), "a Document"
	case ".xlsx", ".xlsm", ".xls", ".ods", ".csv", ".tsv":
		var g *sheets.Grid
		var err error
		switch ext {
		case ".xlsx", ".xlsm":
			g, err = sheets.FromXLSX(bytes.NewReader(data))
		case ".xls":
			g, err = sheets.FromXLS(bytes.NewReader(data))
		case ".ods":
			g, err = sheets.FromODS(bytes.NewReader(data))
		default:
			g, err = sheets.FromCSV(data)
		}
		if err != nil {
			return importPlan{}, fmt.Errorf("could not read it as a sheet: %w", err)
		}
		p.Kind, p.Body, p.Note = docs.KindSheet, g.String(), "a Sheet"
	case ".pptx", ".odp":
		var d *slides.Deck
		var err error
		if ext == ".odp" {
			d, _, err = slides.FromODP(data)
		} else {
			d, _, err = slides.FromPPTX(data)
		}
		if err != nil {
			return importPlan{}, fmt.Errorf("could not read it as a presentation: %w", err)
		}
		p.Kind, p.Body, p.Note = docs.KindDeck, d.String(), "a presentation"
	default:
		p.Kind, p.KeepOrig, p.ContentType = docs.KindDoc, true, "application/octet-stream"
		p.Body = fmt.Sprintf("The original file is attached to this document: %s (%d bytes).", filepath.Base(filename), len(data))
		p.Note = "a Document holding the original file"
	}
	return p, nil
}

// fileImportDeps are what a run does outside the pure planning, so a test can stand in for the database and the object store.
type fileImportDeps struct {
	isSuper  func(ctx context.Context, orgID, actorID string) (bool, error)
	existing func(ctx context.Context, ownerID string, spaceID *string, kind, title string) (bool, error)
	make     func(ctx context.Context, orgID, personID string, spaceID *string, p importPlan, filename string, data []byte) (docID string, err error)
	audit    func(ctx context.Context, orgID, actorID, docID string, detail map[string]any) error
}

type fileImportInput struct {
	Title, Filename, Reason, PersonLabel, SpaceLabel string
	Data                                             []byte
}

func fileImport(ctx context.Context, d fileImportDeps, orgID, actorID, personID string, spaceID *string, in fileImportInput, apply bool, w io.Writer) error {
	if strings.TrimSpace(in.Reason) == "" {
		return errors.New("file-import needs -reason: the audit line says who ran it and why")
	}
	if len(in.Data) > maxFileImport {
		return fmt.Errorf("that file is %d bytes, over the %d limit", len(in.Data), maxFileImport)
	}
	p, err := planFileImport(in.Filename, in.Title, in.Data)
	if err != nil {
		return err
	}
	ok, err := d.isSuper(ctx, orgID, actorID)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("the -as person is not a super admin, so they cannot file work for somebody else")
	}
	have, err := d.existing(ctx, personID, spaceID, p.Kind, p.Title)
	if err != nil {
		return err
	}
	if have {
		fmt.Fprintf(w, "%s already owns %q in %s, nothing to do\n", in.PersonLabel, p.Title, in.SpaceLabel)
		return nil
	}
	sum := sha256.Sum256(in.Data)
	if !apply {
		fmt.Fprintf(w, "would file %q (%d bytes, %s) as %s for %s in %s; nothing written, add -apply\n", p.Title, len(in.Data), in.Filename, p.Note, in.PersonLabel, in.SpaceLabel)
		return nil
	}
	id, err := d.make(ctx, orgID, personID, spaceID, p, in.Filename, in.Data)
	if err != nil {
		return fmt.Errorf("file it: %w", err)
	}
	if err := d.audit(ctx, orgID, actorID, id, map[string]any{"person": in.PersonLabel, "space": in.SpaceLabel, "reason": in.Reason,
		"source": in.Filename, "bytes": len(in.Data), "sha256": hex.EncodeToString(sum[:]), "kind": p.Kind}); err != nil {
		return fmt.Errorf("the item %s is filed but its audit row was not written: %w", id, err)
	}
	fmt.Fprintf(w, "filed %q for %s in %s: %s %s, %d bytes, sha256 %s\n", p.Title, in.PersonLabel, in.SpaceLabel, p.Kind, id, len(in.Data), hex.EncodeToString(sum[:]))
	return nil
}

func runFileImport(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("file-import", flag.ExitOnError)
	dsn := envFlag(fs, "dsn", "HEARTH_DATABASE_URL", "Postgres URL, or HEARTH_DATABASE_URL")
	as := fs.String("as", "", "email of the super admin running it (required)")
	person := fs.String("person", "", "email of the person who will own it (required)")
	space := fs.String("space", "", "the department, written \"Parent / Child\" (required)")
	file := fs.String("file", "", "the file to bring in (required)")
	title := fs.String("title", "", "the title (default: the file name without its extension)")
	filename := fs.String("filename", "", "the name the file is known by, which decides what it becomes (default: the base name of -file)")
	reason := fs.String("reason", "", "why, for the audit line (required)")
	apply := fs.Bool("apply", false, "make it (the default is a dry run that writes nothing)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *as == "" || *person == "" || *space == "" || *file == "" || *reason == "" {
		return errors.New("-as, -person, -space, -file and -reason are required")
	}
	if strings.TrimSpace(*dsn) == "" {
		return errors.New("a database is required: -dsn or HEARTH_DATABASE_URL")
	}
	name := strings.TrimSpace(*filename)
	if name == "" {
		name = filepath.Base(*file)
	}
	name = filepath.Base(name)
	data, err := os.ReadFile(*file)
	if err != nil {
		return err
	}
	if _, err := planFileImport(name, *title, data); err != nil {
		return err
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
	actorID, err := personByEmail(ctx, pools.Web, orgID, *as)
	if err != nil {
		return err
	}
	personID, err := personByEmail(ctx, pools.Web, orgID, *person)
	if err != nil {
		return err
	}
	spaceID, err := spaceByLabel(ctx, pools, orgID, *space)
	if err != nil {
		return err
	}
	az := authz.New(pools.Web)
	deps := fileImportDeps{
		isSuper: func(ctx context.Context, orgID, actorID string) (bool, error) {
			s, err := az.SubjectsFor(ctx, orgID, actorID)
			return s.Super(), err
		},
		existing: func(ctx context.Context, ownerID string, spaceID *string, kind, title string) (bool, error) {
			var n int
			err := pools.Web.QueryRow(ctx, `SELECT count(*) FROM documents WHERE org_id = $1 AND owner_id = $2 AND kind = $3 AND title = $4
				AND space_id IS NOT DISTINCT FROM $5::uuid AND deleted_at IS NULL`, orgID, ownerID, kind, title, spaceID).Scan(&n)
			return n > 0, err
		},
		make: func(ctx context.Context, orgID, personID string, spaceID *string, p importPlan, filename string, data []byte) (string, error) {
			set, err := backendSet(ctx, pools.Web, az)
			if err != nil {
				return "", err
			}
			owner, err := az.SubjectsFor(ctx, orgID, personID)
			if err != nil {
				return "", err
			}
			cp := docs.CreateParams{Kind: p.Kind, Title: p.Title, Body: p.Body, BodyFormat: docs.FormatPlain, SpaceID: spaceID}
			var st *files.Service
			store := func() (*files.Service, error) {
				if st != nil {
					return st, nil
				}
				storeCfg, err := config.LoadStorage("HEARTH_")
				if err != nil {
					return nil, err
				}
				b, err := blob.Open(ctx, storeCfg)
				if err != nil {
					return nil, fmt.Errorf("open the object store: %w", err)
				}
				st = files.New(pools.Web, b)
				return st, nil
			}
			var doc *docs.Document
			if p.Rich != nil {
				doc, err = set.Docs.Create(ctx, orgID, owner, docs.CreateParams{Kind: docs.KindDoc, Title: p.Title, SpaceID: spaceID})
			} else {
				doc, err = set.Docs.Create(ctx, orgID, owner, cp)
			}
			if err != nil {
				return "", fmt.Errorf("the owner cannot add to that department, or it is not there: %w", err)
			}
			ds := docs.New(pools.Web, az)
			if p.Rich != nil {
				srcs := map[string]string{}
				for i, im := range p.Rich.Images {
					fsvc, err := store()
					if err != nil {
						return "", err
					}
					up, err := fsvc.Upload(ctx, orgID, personID, im.Name, im.Type, int64(len(im.Data)), bytes.NewReader(im.Data))
					if err != nil {
						fmt.Fprintf(os.Stderr, "picture %d of the file (%s) could not be stored and is not in the copy: %v\n", i+1, im.Name, err)
						continue
					}
					if err := ds.Attach(ctx, orgID, owner, doc.ID, up.ID); err != nil {
						fmt.Fprintf(os.Stderr, "picture %d of the file (%s) was stored but could not be attached and is not in the copy: %v\n", i+1, im.Name, err)
						continue
					}
					srcs[fmt.Sprintf("import:%d", i)] = "/documents/" + doc.ID + "/files/" + up.ID + "?inline=1"
				}
				if err := set.Docs.SetRichBody(ctx, orgID, owner, doc.ID, rewriteImportSrcs(p.Rich.Doc, srcs)); err != nil {
					return "", fmt.Errorf("created %s but could not set its body: %w", doc.ID, err)
				}
			}
			if p.KeepOrig {
				fsvc, err := store()
				if err != nil {
					return "", err
				}
				up, err := fsvc.Upload(ctx, orgID, personID, filename, p.ContentType, int64(len(data)), bytes.NewReader(data))
				if err != nil {
					return "", fmt.Errorf("created %s but could not store the file: %w", doc.ID, err)
				}
				if err := ds.Attach(ctx, orgID, owner, doc.ID, up.ID); err != nil {
					return "", fmt.Errorf("created %s, stored the file, but could not attach it: %w", doc.ID, err)
				}
			}
			return doc.ID, nil
		},
		audit: func(ctx context.Context, orgID, actorID, docID string, detail map[string]any) error {
			return audit.Record(ctx, pools.Web, audit.Entry{OrgID: orgID, ActorID: actorID, Action: "file.import", EntityType: string(core.EntityDocument), EntityID: docID, After: detail})
		},
	}
	in := fileImportInput{Title: *title, Filename: name, Reason: *reason, PersonLabel: *person, SpaceLabel: *space, Data: data}
	return fileImport(ctx, deps, orgID, actorID, personID, spaceID, in, *apply, os.Stdout)
}

// spaceByLabel finds the one department a "Parent / Child" label names.
func spaceByLabel(ctx context.Context, pools *pg.Pools, orgID, label string) (*string, error) {
	parts := strings.Split(label, "/")
	name := strings.TrimSpace(parts[len(parts)-1])
	parent := ""
	if len(parts) > 1 {
		parent = strings.TrimSpace(parts[len(parts)-2])
	}
	rows, err := pools.Web.Query(ctx, `
		SELECT s.id::text FROM spaces s LEFT JOIN spaces p ON p.id = s.parent_id
		 WHERE s.org_id = $1 AND s.deleted_at IS NULL AND lower(s.name) = lower($2) AND ($3 = '' OR lower(p.name) = lower($3))`, orgID, name, parent)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) != 1 {
		return nil, fmt.Errorf("%q names %d departments, want exactly one: write it as \"Parent / Child\"", label, len(ids))
	}
	return &ids[0], nil
}

// rewriteImportSrcs swaps the import:N placeholders for the stored pictures' addresses and drops a picture that could not be stored, as the page does.
func rewriteImportSrcs(doc *docexport.Node, srcs map[string]string) string {
	var walk func(n *docexport.Node)
	walk = func(n *docexport.Node) {
		kept := n.Content[:0]
		for _, c := range n.Content {
			if c.Type == "image" {
				src, _ := c.Attrs["src"].(string)
				to, ok := srcs[src]
				if !ok {
					continue
				}
				c.Attrs["src"] = to
			}
			walk(c)
			kept = append(kept, c)
		}
		n.Content = kept
	}
	walk(doc)
	b, _ := json.Marshal(doc)
	return string(b)
}
