package connect

// Moving a person's account over: their drive and the whole history of their calendar.
//
// The connectors keep a window of a person's account in step as they work. This is the other thing a person leaving Google
// Workspace or Microsoft 365 needs: everything that is already there, copied once into Hearth and kept as Hearth's own. A drive
// becomes folders and documents with the files attached (each document dated as the file was, so nothing claims to have been
// made on the day of the move), and the calendar's history is read in through the same two-way sync the window uses, so there
// is one set of rules and one set of links for what crosses over.
//
// An import is a row people can watch. What it brings over is written down item by item, so running it again skips what is
// here and a run that was stopped carries on where it stopped.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
)

// Import kinds.
const (
	ImportFiles    = "files"
	ImportCalendar = "calendar"
	ImportMail     = "mail"
)

// Mailbox files a raw message into a person's mailbox on the company mail server. The installation supplies it, so an
// imported message lands exactly as mail that arrived there would. It answers ErrNoMailbox for a person with no mailbox yet.
type Mailbox interface {
	Append(ctx context.Context, org, principal, folder string, raw []byte, when time.Time, seen bool) error
}

// WithMailbox gives the service the mail server's mailboxes, so a mailbox can be imported into them.
func (s *Service) WithMailbox(m Mailbox) *Service {
	s.mailbox = m
	return s
}

// mailPage is how many messages an import reads at a time.
const mailPage = 50

// Folders makes a folder in Hearth. The installation supplies it, so an import lays folders out exactly as the person
// would have made them by hand.
type Folders interface {
	CreateFolder(ctx context.Context, orgID string, actor core.Subjects, name string, parentID *string) (string, error)
	// ShareFolder gives a person access to a folder: level is view, comment or edit.
	ShareFolder(ctx context.Context, orgID string, actor core.Subjects, folderID, personID, level string) error
}

// calendarHistory is how far back a calendar import reads.
const calendarHistory = 10 * 365 * 24 * time.Hour

// notesKept is how many lines of what went wrong an import keeps.
const notesKept = 50

// Import is one run, as the page shows it.
type Import struct {
	ID, Provider, Kind, Source, Status string
	Folders, Files, Events, Messages   int
	Skipped, Failed                    int
	Notes                              []string
	StartedAt                          time.Time
	FinishedAt                         *time.Time
}

// Running reports whether the import is still going.
func (i Import) Running() bool { return i.Status == "running" }

// StartImport begins an import in the background and returns at once with the row to watch. kind is files (source is a folder
// id, or empty for the whole drive) or calendar.
func (s *Service) StartImport(ctx context.Context, orgID, principalID string, p Provider, kind, driveID, source string) (*Import, error) {
	k := Files
	switch kind {
	case ImportCalendar:
		k = Calendar
	case ImportMail:
		k = Mail
		if s.mailbox == nil {
			return nil, errors.New("connect: this installation has no company mail server to import mail into")
		}
	case ImportFiles:
	default:
		return nil, errors.New("connect: import files, a calendar or mail")
	}
	sess, err := s.session(ctx, orgID, principalID, p, k)
	if err != nil {
		return nil, err
	}
	if kind == ImportFiles && s.folders == nil {
		return nil, errors.New("connect: this installation does not keep documents here, so a drive cannot be imported into it")
	}
	// A run that never finished (the server was restarted) is marked, so it is not shown as going for ever.
	_, _ = s.db.Exec(ctx, `UPDATE workspace_imports SET status='interrupted', finished_at=now() WHERE principal_id=$1 AND status='running' AND started_at < now() - interval '12 hours'`, principalID)
	var running int
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM workspace_imports WHERE principal_id=$1 AND provider=$2 AND kind=$3 AND status='running'`, principalID, string(p), kind).Scan(&running); err != nil {
		return nil, err
	}
	if running > 0 {
		return nil, errors.New("connect: that import is already running")
	}
	id := uuid.NewString()
	if _, err := s.db.Exec(ctx, `INSERT INTO workspace_imports (id, org_id, principal_id, provider, kind, source) VALUES ($1,$2,$3,$4,$5,$6)`,
		id, orgID, principalID, string(p), kind, source); err != nil {
		return nil, fmt.Errorf("connect: start import: %w", err)
	}
	run := func() {
		bg := context.WithoutCancel(ctx)
		var err error
		switch kind {
		case ImportFiles:
			err = s.importDrive(bg, id, orgID, principalID, p, sess, driveID, source)
		case ImportMail:
			err = s.importMail(bg, id, orgID, principalID, p, sess)
		default:
			err = s.importCalendar(bg, id, orgID, principalID, p)
		}
		status := "done"
		if err != nil {
			status = "failed"
			s.note(bg, id, "stopped: "+err.Error())
		}
		_, _ = s.db.Exec(bg, `UPDATE workspace_imports SET status=$2, finished_at=now() WHERE id=$1`, id, status)
	}
	if s.syncImports {
		run()
	} else {
		go func() {
			defer func() {
				if r := recover(); r != nil {
					s.log.Error("import crashed", "import", id, "panic", r)
					_, _ = s.db.Exec(context.Background(), `UPDATE workspace_imports SET status='failed', finished_at=now() WHERE id=$1`, id)
				}
			}()
			run()
		}()
	}
	return s.GetImport(ctx, principalID, id)
}

// GetImport reads one of a person's imports.
func (s *Service) GetImport(ctx context.Context, principalID, id string) (*Import, error) {
	rows, err := s.imports(ctx, `WHERE principal_id=$1 AND id=$2`, principalID, id)
	if err != nil || len(rows) == 0 {
		if err == nil {
			err = ErrNotFound
		}
		return nil, err
	}
	return &rows[0], nil
}

// Imports lists a person's recent imports, newest first.
func (s *Service) Imports(ctx context.Context, principalID string) ([]Import, error) {
	return s.imports(ctx, `WHERE principal_id=$1`, principalID)
}

func (s *Service) imports(ctx context.Context, where string, args ...any) ([]Import, error) {
	rows, err := s.db.Query(ctx, `SELECT id::text, provider, kind, source, status, folders, files, events, messages, skipped, failed, notes, started_at, finished_at
		FROM workspace_imports `+where+` ORDER BY started_at DESC LIMIT 20`, args...)
	if err != nil {
		return nil, fmt.Errorf("connect: read imports: %w", err)
	}
	defer rows.Close()
	var out []Import
	for rows.Next() {
		var i Import
		if err := rows.Scan(&i.ID, &i.Provider, &i.Kind, &i.Source, &i.Status, &i.Folders, &i.Files, &i.Events, &i.Messages, &i.Skipped, &i.Failed, &i.Notes, &i.StartedAt, &i.FinishedAt); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

func (s *Service) note(ctx context.Context, id, line string) {
	_, _ = s.db.Exec(ctx, `UPDATE workspace_imports SET notes = (notes || $2::text)[1:$3] WHERE id=$1`, id, clip(line, 300), notesKept)
}

func (s *Service) bump(ctx context.Context, id, column string) {
	switch column {
	case "folders", "files", "events", "messages", "skipped", "failed":
		_, _ = s.db.Exec(ctx, `UPDATE workspace_imports SET `+column+` = `+column+` + 1 WHERE id=$1`, id)
	}
}

// done is the target an earlier run made for a source item, or "" when there is none.
func (s *Service) done(ctx context.Context, principalID string, p Provider, kind, sourceID string) (string, bool) {
	var target *string
	err := s.db.QueryRow(ctx, `SELECT target_id::text FROM workspace_import_items WHERE principal_id=$1 AND provider=$2 AND kind=$3 AND source_id=$4`,
		principalID, string(p), kind, sourceID).Scan(&target)
	if err != nil {
		return "", false
	}
	if target == nil {
		return "", true
	}
	return *target, true
}

func (s *Service) mark(ctx context.Context, principalID string, p Provider, kind, sourceID, target string) {
	var t any
	if target != "" {
		t = target
	}
	_, _ = s.db.Exec(ctx, `INSERT INTO workspace_import_items (principal_id, provider, kind, source_id, target_id) VALUES ($1,$2,$3,$4,$5::uuid)
		ON CONFLICT (principal_id, provider, kind, source_id) DO UPDATE SET target_id = EXCLUDED.target_id`, principalID, string(p), kind, sourceID, t)
}

// importDrive walks a drive (or one folder of it) and copies what it finds: a folder for each folder, and for each file a
// document, dated as the file was, with the file attached.
func (s *Service) importDrive(ctx context.Context, id, orgID, principalID string, p Provider, sess Session, driveID, from string) error {
	actor, err := s.actor(ctx, orgID, principalID)
	if err != nil {
		return err
	}
	api := sess.Files()
	if driveID == "" {
		ds, err := api.Drives(ctx)
		if err != nil || len(ds) == 0 {
			return fmt.Errorf("no drive to import: %v", err)
		}
		driveID = ds[0].ID
	}
	// The top folder is named for where it came from, so a second source never mixes with the first.
	rootName := "Imported from " + p.Label()
	root, err := s.folderFor(ctx, id, orgID, principalID, p, actor, "root|"+driveID+"|"+from, rootName, nil)
	if err != nil {
		return fmt.Errorf("the folder for the import could not be made (making a folder at the top of Hearth is an administrator's, so ask one to run this import): %w", err)
	}
	type pending struct{ remote, local string }
	queue := []pending{{from, root}}
	var sh shareTally
	defer func() { s.noteShares(ctx, id, sh) }()
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		items, err := api.List(ctx, driveID, cur.remote)
		if err != nil {
			s.note(ctx, id, "could not list a folder: "+err.Error())
			s.bump(ctx, id, "failed")
			continue
		}
		for _, it := range items {
			if it.Folder {
				parent := cur.local
				local, err := s.folderFor(ctx, id, orgID, principalID, p, actor, driveID+"|"+it.ID, it.Name, &parent)
				if err != nil {
					s.note(ctx, id, "folder "+it.Name+": "+err.Error())
					s.bump(ctx, id, "failed")
					continue
				}
				s.mapSharing(ctx, orgID, principalID, actor, api, driveID, it.ID, local, &sh)
				queue = append(queue, pending{it.ID, local})
				continue
			}
			s.importFile(ctx, id, orgID, principalID, p, actor, api, driveID, cur.local, it)
		}
	}
	return nil
}

func (s *Service) folderFor(ctx context.Context, id, orgID, principalID string, p Provider, actor core.Subjects, source, name string, parent *string) (string, error) {
	if t, ok := s.done(ctx, principalID, p, "folder", source); ok && t != "" {
		return t, nil
	}
	fid, err := s.folders.CreateFolder(ctx, orgID, actor, clip(strings.TrimSpace(name), 200), parent)
	if err != nil {
		return "", err
	}
	s.mark(ctx, principalID, p, "folder", source, fid)
	s.bump(ctx, id, "folders")
	return fid, nil
}

func (s *Service) importFile(ctx context.Context, id, orgID, principalID string, p Provider, actor core.Subjects, api FilesAPI, driveID, folder string, it FileItem) {
	source := driveID + "|" + it.ID
	if _, ok := s.done(ctx, principalID, p, "file", source); ok {
		s.bump(ctx, id, "skipped")
		return
	}
	if it.Size > MaxImport {
		s.note(ctx, id, fmt.Sprintf("%s is over %d MB and was left where it is", it.Name, MaxImport>>20))
		s.bump(ctx, id, "skipped")
		return
	}
	got, body, err := api.Open(ctx, driveID, it.ID, MaxImport)
	if err != nil {
		s.note(ctx, id, "could not open "+it.Name+": "+err.Error())
		s.bump(ctx, id, "failed")
		return
	}
	defer body.Close()
	f, err := s.files.Upload(ctx, orgID, principalID, got.Name, got.MIME, got.Size, io.LimitReader(body, MaxImport+1))
	if err != nil {
		s.note(ctx, id, "could not store "+got.Name+": "+err.Error())
		s.bump(ctx, id, "failed")
		return
	}
	var created, updated *time.Time
	if !it.Modified.IsZero() {
		m := it.Modified
		created, updated = &m, &m
	}
	body2 := "Imported from " + p.Label() + "."
	if it.WebURL != "" {
		body2 += " The original is at " + it.WebURL
	}
	space := folder
	doc, err := s.docs.Create(ctx, orgID, actor, docs.CreateParams{Kind: "doc", Title: clip(got.Name, 300), Body: body2, BodyFormat: "plain", SpaceID: &space, CreatedAt: created, UpdatedAt: updated})
	if err != nil {
		s.note(ctx, id, "could not make a document for "+got.Name+": "+err.Error())
		s.bump(ctx, id, "failed")
		return
	}
	if err := s.docs.Attach(ctx, orgID, actor, doc.ID, f.ID); err != nil {
		s.note(ctx, id, "could not attach "+got.Name+": "+err.Error())
		s.bump(ctx, id, "failed")
		return
	}
	s.mark(ctx, principalID, p, "file", source, doc.ID)
	s.bump(ctx, id, "files")
}

// importCalendar reads the whole history of the person's calendars in through the sync, one window that reaches far back.
func (s *Service) importCalendar(ctx context.Context, id, orgID, principalID string, p Provider) error {
	sess, err := s.session(ctx, orgID, principalID, p, Calendar)
	if err != nil {
		return err
	}
	st, _ := s.settingFor(ctx, orgID, p, Calendar)
	targets, err := s.targets(ctx, principalID, p)
	if err != nil {
		return err
	}
	now := s.now().UTC()
	from, to := now.Add(-calendarHistory), now.Add(windowForward)
	for _, t := range targets {
		n, err := s.syncWindow(ctx, orgID, principalID, p, sess.Calendar(), t, st.MeetLinks, from, to)
		_, _ = s.db.Exec(ctx, `UPDATE workspace_imports SET events = events + $2 WHERE id=$1`, id, n)
		if err != nil {
			return fmt.Errorf("calendar %s: %w", t.id, err)
		}
	}
	return nil
}

// importMail files the whole mailbox, message by message, into the person's mailbox on the company mail server, each message as
// it was received and read, in the folder it was in (Inbox, Sent, and everything else in Archive). A message already filed by an
// earlier run is skipped, so running it again carries on where it stopped.
func (s *Service) importMail(ctx context.Context, id, orgID, principalID string, p Provider, sess Session) error {
	api := sess.Mail()
	cursor := ""
	for {
		page, next, err := api.Export(ctx, cursor, mailPage)
		if err != nil {
			return err
		}
		for _, m := range page {
			if _, ok := s.done(ctx, principalID, p, "mail", m.ID); ok {
				s.bump(ctx, id, "skipped")
				continue
			}
			if err := s.mailbox.Append(ctx, orgID, principalID, m.Folder, m.Raw, m.Received, !m.Unread); err != nil {
				if errors.Is(err, ErrNoMailbox) {
					return err
				}
				s.bump(ctx, id, "failed")
				s.note(ctx, id, "a message was not filed: "+err.Error())
				continue
			}
			s.mark(ctx, principalID, p, "mail", m.ID, "")
			s.bump(ctx, id, "messages")
		}
		if next == "" {
			return nil
		}
		cursor = next
	}
}

// ImportChoice is what a person can bring over from one connected account.
type ImportChoice struct {
	Provider string
	Label    string
	Files    bool
	Calendar bool
	Mail     bool
}

// ImportChoices lists the connected accounts a person can import from, and what each covers.
func (s *Service) ImportChoices(ctx context.Context, orgID, principalID string) []ImportChoice {
	var out []ImportChoice
	for _, p := range Providers {
		b := s.Backend(p)
		if b == nil {
			continue
		}
		granted, err := b.Granted(ctx, principalID)
		if err != nil {
			continue
		}
		c := ImportChoice{Provider: string(p), Label: p.Label()}
		if on, _ := s.Enabled(ctx, orgID, p, Files); on && s.folders != nil && HasScopes(granted, b.Scopes(Files)) {
			c.Files = true
		}
		if on, _ := s.Enabled(ctx, orgID, p, Calendar); on && HasScopes(granted, b.Scopes(Calendar)) {
			c.Calendar = true
		}
		if on, _ := s.Enabled(ctx, orgID, p, Mail); on && s.mailbox != nil && HasScopes(granted, b.Scopes(Mail)) {
			c.Mail = true
		}
		if c.Files || c.Calendar || c.Mail {
			out = append(out, c)
		}
	}
	return out
}

// shareTally counts what mapping a drive's sharing to Hearth's people did, for the one line the run's notes carry.
type shareTally struct {
	folders, grants, missing int
	absent                   map[string]bool
}

// mapSharing gives the people a Drive folder is shared with the same access to the Hearth folder it became, matching them by
// email address: a viewer to view, a commenter to comment, an editor to edit. Nobody gets more than the Drive gave them, a person
// Hearth does not know is counted and left, and the person running the import already has the folder they made.
func (s *Service) mapSharing(ctx context.Context, orgID, principalID string, actor core.Subjects, api FilesAPI, driveID, itemID, folder string, t *shareTally) {
	shares, err := api.Sharing(ctx, driveID, itemID)
	if err != nil || len(shares) == 0 {
		return
	}
	t.folders++
	for _, sh := range shares {
		who := s.personByEmail(ctx, orgID, sh.Email)
		if who == "" {
			if t.absent == nil {
				t.absent = map[string]bool{}
			}
			t.absent[strings.ToLower(sh.Email)] = true
			continue
		}
		if who == principalID {
			continue
		}
		if err := s.folders.ShareFolder(ctx, orgID, actor, folder, who, sh.Role); err != nil {
			t.missing++
			continue
		}
		t.grants++
	}
}

func (s *Service) noteShares(ctx context.Context, id string, t shareTally) {
	if t.folders == 0 {
		return
	}
	line := fmt.Sprintf("access: %d shared folders mapped, %d grants made", t.folders, t.grants)
	if n := len(t.absent); n > 0 {
		line += fmt.Sprintf(", %d people the drive shares with are not in Hearth and were left out", n)
	}
	if t.missing > 0 {
		line += fmt.Sprintf(", %d grants could not be made", t.missing)
	}
	s.note(ctx, id, line)
}

// personByEmail is the Hearth person with an address, or "" when there is none.
func (s *Service) personByEmail(ctx context.Context, orgID, email string) string {
	var id string
	err := s.db.QueryRow(ctx, `SELECT p.id::text FROM user_identities ui JOIN principals p ON p.id = ui.principal_id
		WHERE p.org_id = $1 AND p.status = 'active' AND ui.email = $2::citext LIMIT 1`, orgID, strings.TrimSpace(email)).Scan(&id)
	if err != nil {
		return ""
	}
	return id
}
