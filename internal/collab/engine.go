// Package collab is the layer that lets several people edit one document at once without losing anyone's work.
//
// # How it works
//
// The server keeps one order of edits per document. A browser sends an edit together with the revision it was
// written against; the server rebases it over every edit committed since (the Kind says how), applies it to the
// stored body, appends it to a short log, and tells everyone who has the document open that the revision moved.
// Browsers fetch the edits they have not seen and rebase their own unconfirmed typing over them with the same rules.
//
// The body stays in the documents row, so history, folder access, archive, search and export are the ones every
// document already has. Sheets and slides are documents too, and reuse this layer with their own Kind.
package collab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/realtime"
)

var (
	ErrNotFound = errors.New("document not found")
	// ErrTooOld means the browser is further behind than the log reaches; it reloads the document.
	ErrTooOld = errors.New("this copy is too far behind, reload the document")
	// ErrLocked is an edit to a document held for eSignature: a request is waiting for signatures, or the document is signed.
	ErrLocked = errors.New("this document is locked for signatures; cancel the request to edit it")
	ErrAhead  = errors.New("that edit is from a revision the server has not reached")
	ErrKind   = errors.New("this kind of document cannot be edited together")
	// ErrBehind is the answer a strict Kind gives when an edit was written against an older revision: the browser fetches the
	// edits it missed, rebases its own steps over them, and sends again.
	ErrBehind = errors.New("others edited first, catch up and send again")
)

// Kind knows one shape of body: how to apply an edit to it and how to rebase an edit over one already committed.
type Kind interface {
	Name() string
	Apply(body string, op json.RawMessage) (string, error)
	// Transform rebases op over done, which was committed first.
	Transform(op, done json.RawMessage) (json.RawMessage, error)
}

// Guarded is a Kind that refuses some edits by who makes them (a protected range in a sheet). The engine calls ApplyAs with the
// acting principal when a Kind has it, and Apply when not, so a Kind with no rules about people is untouched.
type Guarded interface {
	ApplyAs(body string, op json.RawMessage, who string) (string, error)
}

// Move is rows or columns of one tab of a grid being inserted or deleted, which is what a comment pinned to a cell must follow.
type Move struct {
	Tab string // the tab's ID; empty is the first tab
	Row bool
	Del bool
	At  int
	N   int
}

// Mover is a Kind whose edits can move places that live outside the body (a comment pinned to a cell). Moves reads the
// edit as committed, against the body it was applied to.
type Mover interface {
	Moves(body string, op json.RawMessage) []Move
}

// MoveHook is told, inside the edit's transaction, of each Move an edit made.
type MoveHook func(ctx context.Context, tx pgx.Tx, docID string, m Move) error

// Commit is an edit that has been written, handed to the hook OnCommit sets: the document, who made the edit, the body before
// and after, and the edit as the log keeps it.
type Commit struct {
	OrgID, DocID, Kind, By, Title string
	Old, New                      string
	Op                            json.RawMessage
}

// OnCommit sets a hook that is told of every committed edit, after the commit and off the edit's own path, so it can never
// slow or fail an edit (conditional notifications on a sheet use it).
func (e *Engine) OnCommit(h func(Commit)) { e.committed = h }

// OnMove sets the hook that carries what is pinned to a place along with it.
func (e *Engine) OnMove(h MoveHook) { e.moved = h }

// Strict is a Kind that cannot rebase an edit on the server. It rejects an edit written against an old revision with
// ErrBehind and the browser rebases it (the model prosemirror-collab uses), so the server never needs the document's schema.
type Strict interface{ Strict() }

// kindFor finds the Kind that edits a document: "<kind>:<body_format>" first, then the document kind alone.
func (e *Engine) kindFor(kind, format string) Kind {
	if format == "sealed" {
		return nil // an encrypted document is edited only in its owner's browser: the server holds ciphertext, not text to merge
	}
	if k := e.kinds[kind+":"+format]; k != nil {
		return k
	}
	return e.kinds[kind]
}

// Compacter is a Kind whose log keeps less than the edit it was sent (Rich drops the whole document, keeping the steps).
type Compacter interface {
	Compact(op json.RawMessage) json.RawMessage
}

// Authorizer is the slice of access control this package needs, the same one the documents package declares.
type Authorizer interface {
	Require(ctx context.Context, subjects core.Subjects, ref core.Ref, required core.AccessLevel) error
}

// Engine commits edits.
type Engine struct {
	db        *pgxpool.Pool
	az        Authorizer
	hub       *realtime.Hub
	log       *slog.Logger
	kinds     map[string]Kind // by documents.kind
	moved     MoveHook
	committed func(Commit)
	// byKind maps a document kind to the Kind that edits it.
	pmu      sync.Mutex
	presence map[string]map[string]*Peer // doc id -> principal -> peer
	lastPing map[string]time.Time
}

// keep is how many edits a document's log holds; a browser further behind than that reloads.
const keep = 2000

// snapshotEvery is how often a burst of edits writes a history version.
const snapshotEvery = time.Minute

// New builds an engine with the text Kind for documents.
func New(db *pgxpool.Pool, az Authorizer, hub *realtime.Hub, log *slog.Logger) *Engine {
	e := &Engine{db: db, az: az, hub: hub, log: log, kinds: map[string]Kind{}, presence: map[string]map[string]*Peer{}, lastPing: map[string]time.Time{}}
	e.Register("doc", text{})
	e.Register("doc:rich", Rich{})
	return e
}

// Register says which Kind edits documents of a document kind.
func (e *Engine) Register(docKind string, k Kind) { e.kinds[docKind] = k }

// Result is what a commit answers.
type Result struct {
	Rev     int64           `json:"rev"`
	Version int64           `json:"version"`
	Op      json.RawMessage `json:"op"`
	// Missed are the edits committed after the ones the sender had seen and before its own, so the sender can rebase
	// whatever it has not sent yet over them before it takes this edit as settled.
	Missed []Logged `json:"missed"`
}

// State is a document as a browser starts editing it.
type State struct {
	Kind string `json:"kind"`
	// Format is how the body is written: markdown, plain or rich.
	Format string `json:"format"`
	Body   string `json:"body"`
	Rev    int64  `json:"rev"`
	Title  string `json:"title"`
	// Version is the document's version, so a form that saves it can carry the current one.
	Version int64 `json:"version"`
}

func ref(id string) core.Ref { return core.Ref{Type: core.EntityDocument, ID: id} }

// Open reads a document for editing together.
func (e *Engine) Open(ctx context.Context, orgID string, actor core.Subjects, docID string) (*State, error) {
	if err := e.az.Require(ctx, actor, ref(docID), core.AccessView); err != nil {
		return nil, ErrNotFound
	}
	var st State
	err := e.db.QueryRow(ctx, `SELECT kind, body_format, body, collab_rev, title, version FROM documents WHERE id=$1 AND org_id=$2 AND deleted_at IS NULL`, docID, orgID).
		Scan(&st.Kind, &st.Format, &st.Body, &st.Rev, &st.Title, &st.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if e.kindFor(st.Kind, st.Format) == nil {
		return nil, ErrKind
	}
	return &st, nil
}

// CanEdit says whether the person may change the document, for the features (scripts) that save beside it.
func (e *Engine) CanEdit(ctx context.Context, actor core.Subjects, docID string) bool {
	return e.az.Require(ctx, actor, ref(docID), core.AccessEdit) == nil
}

// Rev is the revision the document is at now. The heartbeat carries it, so a browser that missed a live signal catches up on the next beat.
func (e *Engine) Rev(ctx context.Context, orgID string, actor core.Subjects, docID string) (int64, error) {
	if err := e.az.Require(ctx, actor, ref(docID), core.AccessView); err != nil {
		return 0, ErrNotFound
	}
	var rev int64
	if err := e.db.QueryRow(ctx, `SELECT collab_rev FROM documents WHERE id=$1 AND org_id=$2 AND deleted_at IS NULL`, docID, orgID).Scan(&rev); err != nil {
		return 0, ErrNotFound
	}
	return rev, nil
}

// Logged is one committed edit.
type Logged struct {
	Rev int64           `json:"rev"`
	By  string          `json:"by"`
	Op  json.RawMessage `json:"op"`
}

// Since lists the edits committed after rev, oldest first.
func (e *Engine) Since(ctx context.Context, orgID string, actor core.Subjects, docID string, rev int64) ([]Logged, error) {
	if err := e.az.Require(ctx, actor, ref(docID), core.AccessView); err != nil {
		return nil, ErrNotFound
	}
	return e.since(ctx, e.db, orgID, docID, rev)
}

type queryer interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func (e *Engine) since(ctx context.Context, q queryer, orgID, docID string, rev int64) ([]Logged, error) {
	rows, err := q.Query(ctx, `SELECT o.rev, o.actor::text, o.op FROM collab_ops o JOIN documents d ON d.id=o.document_id
		WHERE o.document_id=$1 AND d.org_id=$2 AND o.rev>$3 ORDER BY o.rev`, docID, orgID, rev)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Logged
	for rows.Next() {
		var l Logged
		if err := rows.Scan(&l.Rev, &l.By, &l.Op); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// Submit commits an edit written against revision base.
func (e *Engine) Submit(ctx context.Context, orgID string, actor core.Subjects, docID string, base int64, op json.RawMessage) (*Result, error) {
	if err := e.az.Require(ctx, actor, ref(docID), core.AccessEdit); err != nil {
		if e.az.Require(ctx, actor, ref(docID), core.AccessView) != nil {
			return nil, ErrNotFound
		}
		return nil, err
	}
	principal := actor.Principal()
	tx, err := e.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var kind, format, body, title string
	var rev, version int64
	var held bool // held for eSignature: a request waits for signatures, or the document is signed
	err = tx.QueryRow(ctx, `SELECT kind, body_format, body, collab_rev, version, title, EXISTS (SELECT 1 FROM esign_requests e WHERE e.document_id = documents.id AND e.status IN ('pending','completed'))
		FROM documents WHERE id=$1 AND org_id=$2 AND deleted_at IS NULL FOR UPDATE`, docID, orgID).
		Scan(&kind, &format, &body, &rev, &version, &title, &held)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	k := e.kindFor(kind, format)
	if k == nil {
		return nil, ErrKind
	}
	if held {
		return nil, ErrLocked
	}
	if base > rev || base < 0 {
		return nil, ErrAhead
	}
	var missed []Logged
	if base < rev {
		if _, strict := k.(Strict); strict {
			return nil, ErrBehind
		}
		missed, err = e.since(ctx, tx, orgID, docID, base)
		if err != nil {
			return nil, err
		}
		if len(missed) == 0 || missed[0].Rev != base+1 {
			return nil, ErrTooOld
		}
		for _, m := range missed {
			if op, err = k.Transform(op, m.Op); err != nil {
				return nil, err
			}
		}
	}
	var nb string
	if gk, ok := k.(Guarded); ok {
		nb, err = gk.ApplyAs(body, op, principal)
	} else {
		nb, err = k.Apply(body, op)
	}
	if err != nil {
		return nil, err
	}
	if mk, ok := k.(Mover); ok && e.moved != nil {
		for _, m := range mk.Moves(body, op) {
			if err := e.moved(ctx, tx, docID, m); err != nil {
				return nil, err
			}
		}
	}
	if c, ok := k.(Compacter); ok {
		op = c.Compact(op)
	}
	rev++
	version++
	if _, err := tx.Exec(ctx, `INSERT INTO collab_ops (document_id, rev, actor, op) VALUES ($1,$2,$3,$4)`, docID, rev, principal, []byte(op)); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE documents SET body=$1, collab_rev=$2, version=$3, updated_by=$4, updated_at=now() WHERE id=$5`, nb, rev, version, principal, docID); err != nil {
		return nil, err
	}
	var last *time.Time
	_ = tx.QueryRow(ctx, `SELECT max(created_at) FROM document_versions WHERE document_id=$1`, docID).Scan(&last)
	if last == nil || time.Since(*last) > snapshotEvery {
		if _, err := tx.Exec(ctx, `INSERT INTO document_versions (document_id, version, title, body, author_id) VALUES ($1,$2,$3,$4,$5)`, docID, version, title, nb, principal); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM collab_ops WHERE document_id=$1 AND rev<=$2`, docID, rev-keep); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	if e.committed != nil {
		h, c := e.committed, Commit{OrgID: orgID, DocID: docID, Kind: kind, By: principal, Title: title, Old: body, New: nb, Op: append(json.RawMessage(nil), op...)}
		go func() {
			defer func() { _ = recover() }()
			h(c)
		}()
	}
	data, _ := json.Marshal(map[string]any{"rev": rev, "by": principal})
	e.hub.Publish(realtime.DocTopic(docID), realtime.Event{Name: "collab", Data: string(data)})
	e.pulse(docID)
	if missed == nil {
		missed = []Logged{}
	}
	return &Result{Rev: rev, Version: version, Op: op, Missed: missed}, nil
}

// pulse tells readers who are not editing to refresh their page, at most every two seconds per document.
func (e *Engine) pulse(docID string) {
	e.pmu.Lock()
	last := e.lastPing[docID]
	if time.Since(last) < 2*time.Second {
		e.pmu.Unlock()
		return
	}
	e.lastPing[docID] = time.Now()
	if len(e.lastPing) > 5000 {
		for k, t := range e.lastPing {
			if time.Since(t) > time.Minute {
				delete(e.lastPing, k)
			}
		}
	}
	e.pmu.Unlock()
	e.hub.Publish(realtime.DocTopic(docID), realtime.Event{Name: "document", Data: docID})
}

// Peer is somebody with the document open, and where their cursor is.
type Peer struct {
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	Color string    `json:"color"`
	Sel   []int     `json:"sel,omitempty"` // text: the selection as a plain-text offset range; grid: row and column; deck: slide index
	Cell  string    `json:"cell,omitempty"`
	Seen  time.Time `json:"-"`
}

var peerColors = []string{"#d9480f", "#1c7ed6", "#2f9e44", "#ae3ec9", "#e67700", "#0b7285", "#c2255c", "#5f3dc4"}

const presenceTTL = 12 * time.Second

// Touch records that a person has the document open, with their cursor, and answers who else does.
func (e *Engine) Touch(ctx context.Context, orgID string, actor core.Subjects, docID string, sel []int, cell string) ([]Peer, error) {
	if err := e.az.Require(ctx, actor, ref(docID), core.AccessView); err != nil {
		return nil, ErrNotFound
	}
	me := actor.Principal()
	e.pmu.Lock()
	m := e.presence[docID]
	if m == nil {
		m = map[string]*Peer{}
		e.presence[docID] = m
	}
	p := m[me]
	if p == nil {
		name := me
		_ = e.db.QueryRow(ctx, `SELECT coalesce(nullif(display_name,''), $1) FROM principals WHERE id::text=$1`, me).Scan(&name)
		p = &Peer{ID: me, Name: name}
		m[me] = p
	}
	p.Sel, p.Cell, p.Seen = sel, cell, time.Now()
	var out []Peer
	for id, q := range m {
		if time.Since(q.Seen) > presenceTTL {
			delete(m, id)
			continue
		}
		out = append(out, *q)
	}
	e.pmu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	for i := range out {
		out[i].Color = peerColors[hash(out[i].ID)%len(peerColors)]
	}
	data, _ := json.Marshal(out)
	e.hub.Publish(realtime.DocTopic(docID), realtime.Event{Name: "presence", Data: string(data)})
	return out, nil
}

func hash(s string) int {
	h := 0
	for _, c := range s {
		h = h*31 + int(c)
	}
	if h < 0 {
		h = -h
	}
	return h
}

// Describe is for logs.
func (r *Result) String() string { return fmt.Sprintf("rev %d", r.Rev) }
