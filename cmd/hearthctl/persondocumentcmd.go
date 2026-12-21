package main

// A document filed on a person's profile, from the command line by an admin: a certification, a training certificate, a licence.
// It is what the Scheduling page's Documents form on a person does, and it takes the file with it.
//
//	hearthctl person-document -as ADMIN -person EMAIL -name NAME -file PATH [-description D] [-expires YYYY-MM-DD]   what would be filed
//	hearthctl person-document -as ADMIN -person EMAIL -name NAME -file PATH ... -apply                               file it
//	hearthctl person-document ... -filename NAME.pdf   the name the file downloads as (default: the base name of -file)
//	hearthctl person-document ... -replace -apply   when a live document of that name exists, file the new one and archive the old
//
// -replace archives the old document through schedule.Service.ArchiveDocument, the call POST /v1/schedule/documents/{id}/archive
// makes, so it stays restorable and is checked as the -as manager. The new file is stored and filed first, so the person is never
// left without one; if the archive then fails, both stay live and a second -replace run archives both and files once more.
//
// The PDF goes into Files the way an upload does (a PDF document that owns the stored file), the person is given view on it so
// they can open their own certificate, and the profile document is added through schedule.Service.AddDocument, the call
// POST /v1/schedule/documents makes, so the same check applies (the admin must be a manager) and the same audit row is written.
// A person who already has a live document of that name is left alone, so running it twice files it once. Nothing is written
// without -apply.

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/files"
	"github.com/Embernet-ai/hearth/internal/platform/blob"
	"github.com/Embernet-ai/hearth/internal/platform/config"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/schedule"
)

// personDocInput is what one run files.
type personDocInput struct {
	Name, Description, Filename string
	Data                        []byte
	Expires                     *time.Time
	Replace                     bool // archive the live documents of this name once the new one is filed
}

// personDocDeps are the four things a run does, so a test can stand in for the database and the object store.
type personDocDeps struct {
	manages  func(ctx context.Context, orgID, actorID string) (bool, error)
	existing func(ctx context.Context, personID, name string) (bool, error)
	liveIDs  func(ctx context.Context, personID, name string) ([]string, error) // for -replace
	archive  func(ctx context.Context, orgID, actorID, id string) error         // for -replace
	store    func(ctx context.Context, orgID, actorID, personID string, in personDocInput) (fileID string, err error)
	add      func(ctx context.Context, orgID, actorID, personID string, d schedule.Document) error
}

// checkPersonDoc refuses what cannot be filed before anything is touched.
func checkPersonDoc(in personDocInput) error {
	if strings.TrimSpace(in.Name) == "" {
		return errors.New("person-document needs -name")
	}
	if len(in.Data) == 0 {
		return errors.New("the file is empty")
	}
	head := in.Data
	if len(head) > 1024 {
		head = head[:1024]
	}
	if !bytes.Contains(head, []byte("%PDF-")) {
		return errors.New("that does not look like a PDF")
	}
	return nil
}

func filePersonDocument(ctx context.Context, d personDocDeps, orgID, actorID, personID, personLabel string, in personDocInput, apply bool, w io.Writer) error {
	in.Name = strings.TrimSpace(in.Name)
	if err := checkPersonDoc(in); err != nil {
		return err
	}
	ok, err := d.manages(ctx, orgID, actorID)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("the -as person is not a manager, so they cannot file a document on a profile")
	}
	have, err := d.existing(ctx, personID, in.Name)
	if err != nil {
		return err
	}
	exp := "no expiry"
	if in.Expires != nil {
		exp = "expires " + in.Expires.Format("2006-01-02")
	}
	if have && in.Replace {
		return replacePersonDocument(ctx, d, orgID, actorID, personID, personLabel, in, apply, w, exp)
	}
	if have {
		fmt.Fprintf(w, "%s already has %q on their profile, nothing to do\n", personLabel, in.Name)
		return nil
	}
	if !apply {
		fmt.Fprintf(w, "would file %q (%d bytes, %s) on %s, %s; nothing written, add -apply\n", in.Name, len(in.Data), in.Filename, personLabel, exp)
		return nil
	}
	fileID, err := d.store(ctx, orgID, actorID, personID, in)
	if err != nil {
		return fmt.Errorf("store the file: %w", err)
	}
	if err := d.add(ctx, orgID, actorID, personID, schedule.Document{Name: in.Name, Description: in.Description, FileKey: fileID, ExpiresOn: in.Expires}); err != nil {
		return fmt.Errorf("the file %s is stored but the profile document was not added: %w", fileID, err)
	}
	fmt.Fprintf(w, "filed %q on %s: file %s, open it at /pdf/%s\n", in.Name, personLabel, fileID, fileID)
	return nil
}

// replacePersonDocument files the new document, then archives the ones that were live under that name before it.
func replacePersonDocument(ctx context.Context, d personDocDeps, orgID, actorID, personID, personLabel string, in personDocInput, apply bool, w io.Writer, exp string) error {
	if d.liveIDs == nil || d.archive == nil {
		return errors.New("-replace is not wired")
	}
	old, err := d.liveIDs(ctx, personID, in.Name)
	if err != nil {
		return err
	}
	if !apply {
		fmt.Fprintf(w, "would replace %d live %q on %s with %s (%d bytes, %s); the old one is archived, not deleted; nothing written, add -apply\n", len(old), in.Name, personLabel, in.Filename, len(in.Data), exp)
		return nil
	}
	fileID, err := d.store(ctx, orgID, actorID, personID, in)
	if err != nil {
		return fmt.Errorf("store the file: %w", err)
	}
	if err := d.add(ctx, orgID, actorID, personID, schedule.Document{Name: in.Name, Description: in.Description, FileKey: fileID, ExpiresOn: in.Expires}); err != nil {
		return fmt.Errorf("the file %s is stored but the profile document was not added, the old one is untouched: %w", fileID, err)
	}
	for _, id := range old {
		if err := d.archive(ctx, orgID, actorID, id); err != nil {
			return fmt.Errorf("the new document is filed (file %s) but archiving the old one %s failed: %w", fileID, id, err)
		}
	}
	fmt.Fprintf(w, "replaced %q on %s: file %s, open it at /pdf/%s; archived %d old\n", in.Name, personLabel, fileID, fileID, len(old))
	return nil
}

// personDocFilename is the name the stored file downloads as: -filename when given (its base name only, so it cannot carry a path),
// otherwise the base name of the file read, which is "file" when the file is mounted by hearthctl-job.sh.
func personDocFilename(flagName, path string) string {
	if n := strings.TrimSpace(flagName); n != "" {
		return filepath.Base(n)
	}
	return filepath.Base(path)
}

func runPersonDocument(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("person-document", flag.ExitOnError)
	dsn := envFlag(fs, "dsn", "HEARTH_DATABASE_URL", "Postgres URL, or HEARTH_DATABASE_URL")
	as := fs.String("as", "", "email of the admin filing it (required, must be a manager)")
	person := fs.String("person", "", "email of the person whose profile it goes on (required)")
	name := fs.String("name", "", "the document's name on the profile (required)")
	file := fs.String("file", "", "the PDF to file (required)")
	filename := fs.String("filename", "", "the name the stored file downloads as, for example Cybersecurity-Awareness-Certificate-Eric-Seme.pdf (default: the base name of -file)")
	desc := fs.String("description", "", "a line about it")
	expires := fs.String("expires", "", "when it runs out, YYYY-MM-DD (empty for never)")
	replace := fs.Bool("replace", false, "when a live document of that name exists, archive it and file this one in its place")
	apply := fs.Bool("apply", false, "file it (the default is a dry run that writes nothing)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *as == "" || *person == "" || *name == "" || *file == "" {
		return errors.New("-as, -person, -name and -file are required")
	}
	if strings.TrimSpace(*dsn) == "" {
		return errors.New("a database is required: -dsn or HEARTH_DATABASE_URL")
	}
	in := personDocInput{Name: *name, Description: *desc, Filename: personDocFilename(*filename, *file), Replace: *replace}
	if *expires != "" {
		t, err := time.Parse("2006-01-02", *expires)
		if err != nil {
			return errors.New("-expires is a day as YYYY-MM-DD")
		}
		in.Expires = &t
	}
	var err error
	if in.Data, err = os.ReadFile(*file); err != nil {
		return err
	}
	if err := checkPersonDoc(in); err != nil {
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
	az := authz.New(pools.Web)
	sched := schedule.New(pools.Web, nil, nil)
	deps := personDocDeps{
		manages: func(ctx context.Context, orgID, actorID string) (bool, error) {
			c, err := sched.Caps(ctx, orgID, actorID)
			return c.Manage, err
		},
		existing: func(ctx context.Context, personID, name string) (bool, error) {
			var n int
			err := pools.Web.QueryRow(ctx, `SELECT count(*) FROM principal_documents WHERE principal_id = $1 AND name = $2 AND archived_at IS NULL`,
				personID, name).Scan(&n)
			return n > 0, err
		},
		liveIDs: func(ctx context.Context, personID, name string) ([]string, error) {
			rows, err := pools.Web.Query(ctx, `SELECT id::text FROM principal_documents WHERE principal_id = $1 AND name = $2 AND archived_at IS NULL ORDER BY created_at`, personID, name)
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
			return ids, rows.Err()
		},
		archive: func(ctx context.Context, orgID, actorID, id string) error {
			return sched.ArchiveDocument(ctx, orgID, actorID, id)
		},
		add: func(ctx context.Context, orgID, actorID, personID string, d schedule.Document) error {
			_, err := sched.AddDocument(ctx, orgID, actorID, personID, d)
			return err
		},
		store: func(ctx context.Context, orgID, actorID, personID string, in personDocInput) (string, error) {
			storeCfg, err := config.LoadStorage("HEARTH_")
			if err != nil {
				return "", err
			}
			st, err := blob.Open(ctx, storeCfg)
			if err != nil {
				return "", fmt.Errorf("open the object store: %w", err)
			}
			set, err := backendSet(ctx, pools.Web, az)
			if err != nil {
				return "", err
			}
			actor, err := az.SubjectsFor(ctx, orgID, actorID)
			if err != nil {
				return "", err
			}
			doc, err := set.Docs.Create(ctx, orgID, actor, docs.CreateParams{Kind: docs.KindPDF, Title: in.Name + " - " + *person, BodyFormat: docs.FormatPlain})
			if err != nil {
				return "", err
			}
			up, err := files.New(pools.Web, st).Upload(ctx, orgID, actorID, in.Filename, "application/pdf", int64(len(in.Data)), bytes.NewReader(in.Data))
			if err != nil {
				return "", err
			}
			if err := docs.New(pools.Web, az).Attach(ctx, orgID, actor, doc.ID, up.ID); err != nil {
				return "", fmt.Errorf("stored the file but could not attach it: %w", err)
			}
			// The person can open their own certificate.
			if err := az.Grant(ctx, orgID, core.Ref{Type: core.EntityDocument, ID: doc.ID},
				core.Subject{Kind: core.SubjectPrincipal, ID: personID}, core.AccessView, actorID); err != nil {
				return "", fmt.Errorf("let the person view it: %w", err)
			}
			return doc.ID, nil
		},
	}
	return filePersonDocument(ctx, deps, orgID, actorID, personID, *person, in, *apply, os.Stdout)
}
