// Package notebook answers a question from the company's own documents and files, with the sources it used numbered so the
// reader can open each one.
//
// How an answer is made:
//
//  1. Candidates come from Hearth's search, asked as the signed-in person, so a document they may not open is never a candidate.
//     That is the only permission check, and it happens in the engine, before anything is read or sent to a model.
//  2. Each candidate's text is cut into short passages. The passages are embedded by the model the company runs (cached by their
//     text, so a passage is embedded once) and ranked by how close they are to the question. With no embedding model the passages
//     are ranked by the words they share with the question, and the page says so.
//  3. The best passages go to the chat model as numbered sources with an instruction to answer from them alone and cite [n].
//
// The model is the customer's own (internal/assistant); nothing is sent anywhere else.
package notebook

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Embernet-ai/hearth/internal/assistant"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/mail"
	"github.com/Embernet-ai/hearth/internal/search"
)

// ErrOff is a Notebook with no model behind it.
var ErrOff = assistant.ErrOff

// Model is the part of the assistant client the Notebook uses.
type Model interface {
	Chat(ctx context.Context, msgs []assistant.Message, tools []assistant.ToolDef) (assistant.Message, assistant.Usage, error)
	Embed(ctx context.Context, texts []string) ([][]float32, error)
	Config() assistant.Config
}

// Searcher finds candidates as a person.
type Searcher interface {
	Search(ctx context.Context, orgID string, subjects core.Subjects, q search.Query) (*search.Results, error)
}

// Reader opens a document as a person.
type Reader interface {
	Get(ctx context.Context, orgID string, actor core.Subjects, id string) (*docs.Document, error)
}

// DB is the pool.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Mailbox is the person's own mailbox on the company mail server, reached with their own login, so it can only ever show them their own mail.
type Mailbox interface {
	SearchAll(ctx context.Context, org, principal, text string, from, to time.Time, limit int) ([]mail.FolderHit, error)
	Peek(ctx context.Context, org, principal, folder string, uid uint32) (mail.Message, error)
}

// Audit writes one audit row for the person.
type Audit func(ctx context.Context, orgID, actorID, action string, details map[string]any) error

// Service is the Notebook.
type Service struct {
	model  Model
	search Searcher
	docs   Reader
	db     DB
	audit  Audit
	mail   Mailbox
}

// New builds the Notebook. Every part is required: an answer that cannot be audited, or found as the person, is not given.
func New(m Model, s Searcher, d Reader, db DB, a Audit) (*Service, error) {
	if m == nil || s == nil || d == nil || db == nil || a == nil {
		return nil, errors.New("notebook: a model, search, documents, a database and an audit sink are all required")
	}
	return &Service{model: m, search: s, docs: d, db: db, audit: a}, nil
}

// WithMail lets the Notebook read the asker's own mail too. Nil leaves it out.
func (s *Service) WithMail(m Mailbox) *Service { s.mail = m; return s }

// Warm loads the chat and embedding models onto the server so the first question is not the one that pays for it. Called once when Hearth starts,
// in the background; a failure only means the first question is slow.
func (s *Service) Warm(ctx context.Context) {
	if !s.Enabled() {
		return
	}
	_, _, _ = s.model.Chat(ctx, []assistant.Message{{Role: "user", Content: "Reply with the single word ready."}}, nil)
	if s.model.Config().EmbedModel != "" {
		_, _ = s.model.Embed(ctx, []string{"warm up"})
	}
}

// Enabled reports whether there is a model to ask.
func (s *Service) Enabled() bool { return s.model.Config().Enabled() }

// Source is one place an answer drew from.
type Source struct {
	N          int
	EntityType string // document or file
	EntityID   string
	Title      string
	// Link is where to open it: the document, or the document a file is attached to.
	Link    string
	Excerpt string
	Cited   bool
}

// Answer is what the Notebook says and what it read to say it.
type Answer struct {
	ID       string
	Question string
	Text     string
	Sources  []Source
	// Ranked says how the passages were ordered: "meaning" (embeddings) or "words" (keywords only).
	Ranked string
	Model  string
	When   time.Time
}

const (
	maxCandidates  = 20
	maxPassages    = 8
	perSource      = 3
	passageChars   = 900
	maxDocChars    = 60000
	maxQuestionLen = 2000
)

// Ask answers a question as the person whose subjects are given.
func (s *Service) Ask(ctx context.Context, orgID, personID string, subjects core.Subjects, question string) (*Answer, error) {
	if !s.Enabled() {
		return nil, ErrOff
	}
	question = strings.TrimSpace(question)
	if question == "" {
		return nil, errors.New("notebook: ask a question")
	}
	if len(question) > maxQuestionLen {
		question = question[:maxQuestionLen]
	}
	cands, err := s.candidates(ctx, orgID, personID, subjects, question)
	if err != nil {
		return nil, err
	}
	a := &Answer{Question: question, Model: s.model.Config().Model, When: time.Now().UTC(), Ranked: "words"}
	if len(cands) == 0 {
		a.Text = "I found nothing in the documents and files you can open that speaks to this, so I have no answer to give. It may exist where you do not have access."
		_ = s.audit(ctx, orgID, personID, "notebook.ask", map[string]any{"model": a.Model, "sources": 0})
		s.remember(ctx, orgID, personID, a)
		return a, nil
	}
	var ps []passage
	for _, c := range cands {
		ps = append(ps, passages(c)...)
	}
	terms := keywords(question)
	ranked := false
	if s.model.Config().EmbedModel != "" {
		if err := s.rankByMeaning(ctx, orgID, question, ps); err == nil {
			ranked = true
		}
	}
	if ranked {
		a.Ranked = "meaning"
	} else {
		for i := range ps {
			ps[i].score = wordScore(terms, ps[i].text)
		}
	}
	use := pick(ps, ranked)
	msgs := []assistant.Message{
		{Role: "system", Content: "You answer a question for an employee from numbered sources taken from their company's documents and files. " +
			"Use only the sources. Cite the sources you used with their numbers in square brackets, like [1] or [2][3]. " +
			"If the sources do not answer the question, say so plainly and do not guess. Keep the answer short and plain."},
		{Role: "user", Content: sourcesText(use) + "\nQuestion: " + question},
	}
	m, u, err := s.model.Chat(ctx, msgs, nil)
	detail := map[string]any{"model": a.Model, "sources": len(use), "ranked": a.Ranked, "prompt_tokens": u.PromptTokens, "completion_tokens": u.CompletionTokens}
	if err != nil {
		detail["error"] = err.Error()
		_ = s.audit(ctx, orgID, personID, "notebook.ask", detail)
		return nil, err
	}
	if aerr := s.audit(ctx, orgID, personID, "notebook.ask", detail); aerr != nil {
		return nil, fmt.Errorf("notebook: could not write the audit row: %w", aerr)
	}
	a.Text = strings.TrimSpace(m.Content)
	a.Sources = buildSources(use, a.Text)
	s.remember(ctx, orgID, personID, a)
	return a, nil
}

type candidate struct {
	src  Source
	text string
}

// candidates are the documents and files the person may open that mention the question's words.
func (s *Service) candidates(ctx context.Context, orgID, personID string, subjects core.Subjects, question string) ([]candidate, error) {
	terms := keywords(question)
	if len(terms) == 0 {
		return nil, nil
	}
	res, err := s.search.Search(ctx, orgID, subjects, search.Query{Text: strings.Join(terms, " or "), Limit: maxCandidates})
	if err != nil {
		return nil, fmt.Errorf("notebook: search failed: %w", err)
	}
	var out []candidate
	seen := map[string]bool{}
	out = append(out, s.mailCandidates(ctx, orgID, personID, terms)...)
	for _, h := range res.Hits {
		key := h.EntityType + ":" + h.EntityID
		if seen[key] {
			continue
		}
		seen[key] = true
		switch h.EntityType {
		case "document":
			if h.Kind == docs.KindSheet || h.Kind == docs.KindDeck {
				continue // a sheet or a deck is stored as JSON, which is not prose to read
			}
			d, err := s.docs.Get(ctx, orgID, subjects, h.EntityID)
			if err != nil {
				continue // not readable by this person after all
			}
			body := d.Body
			if len(body) > maxDocChars {
				body = body[:maxDocChars]
			}
			out = append(out, candidate{src: Source{EntityType: "document", EntityID: d.ID, Title: titleOr(d.Title, "Untitled"), Link: "/documents/" + d.ID}, text: body})
		case "file":
			if h.ParentID == "" {
				continue
			}
			var text string
			if err := s.db.QueryRow(ctx, `SELECT coalesce(extracted_text,'') FROM files WHERE id=$1 AND org_id=$2 AND deleted_at IS NULL`, h.EntityID, orgID).Scan(&text); err != nil {
				continue
			}
			if len(text) > maxDocChars {
				text = text[:maxDocChars]
			}
			out = append(out, candidate{src: Source{EntityType: "file", EntityID: h.EntityID, Title: h.Title, Link: "/documents/" + h.ParentID}, text: text})
		}
	}
	return out, nil
}

// mailCandidates are messages in the asker's own mailbox that mention the question's most distinctive words. The mailbox is opened with the
// asker's own login, so it is their mail and nobody else's; a person with no mailbox, or a mail server that does not answer in time, adds nothing.
func (s *Service) mailCandidates(ctx context.Context, orgID, personID string, terms []string) []candidate {
	if s.mail == nil || len(terms) == 0 {
		return nil
	}
	ctx, stop := context.WithTimeout(ctx, 20*time.Second)
	defer stop()
	words := append([]string{}, terms...)
	sort.SliceStable(words, func(i, j int) bool { return len(words[i]) > len(words[j]) })
	if len(words) > 3 {
		words = words[:3]
	}
	type ref struct {
		folder string
		sum    mail.Summary
	}
	var refs []ref
	seen := map[string]bool{}
	for _, w := range words {
		hits, err := s.mail.SearchAll(ctx, orgID, personID, w, time.Time{}, time.Time{}, 4)
		if err != nil {
			return nil
		}
		for _, h := range hits {
			f := strings.ToLower(h.Folder)
			if f == "junk" || f == "trash" || f == "spam" {
				continue
			}
			k := fmt.Sprintf("%s:%d", h.Folder, h.UID)
			if !seen[k] && len(refs) < 8 {
				seen[k] = true
				refs = append(refs, ref{h.Folder, h.Summary})
			}
		}
	}
	var out []candidate
	for _, r := range refs {
		m, err := s.mail.Peek(ctx, orgID, personID, r.folder, r.sum.UID)
		if err != nil || strings.TrimSpace(m.Text) == "" {
			continue
		}
		body := m.Text
		if len(body) > maxDocChars {
			body = body[:maxDocChars]
		}
		title := titleOr(r.sum.Subject, "No subject") + " (from " + r.sum.From + ")"
		out = append(out, candidate{src: Source{EntityType: "mail", EntityID: fmt.Sprintf("%s:%d", r.folder, r.sum.UID), Title: title,
			Link: "/mail/message?folder=" + url.QueryEscape(r.folder) + "&uid=" + strconv.FormatUint(uint64(r.sum.UID), 10)}, text: body})
	}
	return out
}

func titleOr(t, d string) string {
	if strings.TrimSpace(t) == "" {
		return d
	}
	return t
}

type passage struct {
	src   Source
	text  string
	score float64
	vec   []float32
	hash  string
}

// passages cuts a candidate's text at paragraph breaks into pieces of about passageChars.
func passages(c candidate) []passage {
	var out []passage
	var cur strings.Builder
	flush := func() {
		t := strings.TrimSpace(cur.String())
		cur.Reset()
		if len(t) < 20 {
			return
		}
		out = append(out, passage{src: c.src, text: t})
	}
	for _, para := range strings.Split(strings.ReplaceAll(c.text, "\r\n", "\n"), "\n\n") {
		para = strings.TrimSpace(para)
		if para == "" {
			continue
		}
		for len(para) > passageChars {
			cut := strings.LastIndexAny(para[:passageChars], ".!? \n")
			if cut < passageChars/2 {
				cut = passageChars
			}
			if cur.Len() > 0 {
				flush()
			}
			cur.WriteString(para[:cut])
			flush()
			para = strings.TrimSpace(para[cut:])
		}
		if cur.Len()+len(para) > passageChars {
			flush()
		}
		if cur.Len() > 0 {
			cur.WriteString("\n\n")
		}
		cur.WriteString(para)
	}
	flush()
	return out
}

var wordRE = regexp.MustCompile(`[\p{L}\p{N}][\p{L}\p{N}'-]*`)

var stop = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`a about after again all also am an and any are as at be because been before being but by can could did do does doing for from get got had has have how i if in into is it its just me more most my no nor not of on once only or other our out over own same she should so some such than that the their them then there these they this those through to too under until up us very was we were what when where which while who whom why will with would you your tell find show give`) {
		stop[w] = true
	}
}

// keywords are the question's meaningful words, lower case, in order and without repeats.
func keywords(q string) []string {
	var out []string
	seen := map[string]bool{}
	for _, w := range wordRE.FindAllString(strings.ToLower(q), -1) {
		w = strings.Trim(w, "'-")
		if len(w) < 3 || stop[w] || seen[w] {
			continue
		}
		seen[w] = true
		out = append(out, w)
	}
	return out
}

func wordScore(terms []string, text string) float64 {
	if len(terms) == 0 {
		return 0
	}
	have := map[string]bool{}
	for _, w := range wordRE.FindAllString(strings.ToLower(text), -1) {
		have[strings.Trim(w, "'-")] = true
	}
	n := 0
	for _, t := range terms {
		if have[t] {
			n++
		}
	}
	return float64(n) / float64(len(terms))
}

func hashOf(model, text string) string {
	h := sha256.Sum256([]byte(model + "\x00" + text))
	return hex.EncodeToString(h[:])
}

func encode(v []float32) []byte {
	b := make([]byte, 4*len(v))
	for i, f := range v {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(f))
	}
	return b
}

func decode(b []byte) []float32 {
	if len(b)%4 != 0 {
		return nil
	}
	v := make([]float32, len(b)/4)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return v
}

func cosine(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

// rankByMeaning scores every passage by its closeness to the question. A passage is embedded once: the vector is kept by the
// hash of its text and the model, and only passages not yet kept go to the model.
func (s *Service) rankByMeaning(ctx context.Context, orgID, question string, ps []passage) error {
	model := s.model.Config().EmbedModel
	hashes := make([]string, len(ps))
	for i := range ps {
		ps[i].hash = hashOf(model, ps[i].text)
		hashes[i] = ps[i].hash
	}
	have := map[string][]float32{}
	rows, err := s.db.Query(ctx, `SELECT content_hash, embedding FROM notebook_chunks WHERE org_id=$1 AND model=$2 AND content_hash = ANY($3)`, orgID, model, hashes)
	if err == nil {
		for rows.Next() {
			var h string
			var b []byte
			if rows.Scan(&h, &b) == nil {
				have[h] = decode(b)
			}
		}
		rows.Close()
	}
	var need []int
	for i := range ps {
		if v, ok := have[ps[i].hash]; ok && len(v) > 0 {
			ps[i].vec = v
		} else {
			need = append(need, i)
		}
	}
	// The question goes first in the same call as the passages that are new.
	inputs := []string{question}
	for _, i := range need {
		inputs = append(inputs, ps[i].text)
	}
	const batch = 32
	var vecs [][]float32
	for at := 0; at < len(inputs); at += batch {
		end := at + batch
		if end > len(inputs) {
			end = len(inputs)
		}
		v, err := s.model.Embed(ctx, inputs[at:end])
		if err != nil {
			return err
		}
		vecs = append(vecs, v...)
	}
	qv := vecs[0]
	for k, i := range need {
		ps[i].vec = vecs[k+1]
		_, _ = s.db.Exec(ctx, `INSERT INTO notebook_chunks (org_id, content_hash, model, embedding) VALUES ($1,$2,$3,$4) ON CONFLICT DO NOTHING`, orgID, ps[i].hash, model, encode(ps[i].vec))
	}
	for i := range ps {
		ps[i].score = cosine(qv, ps[i].vec)
	}
	return nil
}

// pick takes the best passages, a few from any one source, and numbers the sources in the order they first appear.
func pick(ps []passage, byMeaning bool) []passage {
	sort.SliceStable(ps, func(i, j int) bool { return ps[i].score > ps[j].score })
	// A passage far behind the best one is not evidence, so it is left out: by meaning, anything under 85 percent of the best's closeness;
	// by words, anything sharing no word with the question.
	floor := 0.0
	if len(ps) > 0 {
		if byMeaning {
			floor = ps[0].score * 0.85
		} else {
			floor = 0.0000001
		}
	}
	var out []passage
	per := map[string]int{}
	for _, p := range ps {
		if p.score < floor {
			continue
		}
		k := p.src.EntityType + ":" + p.src.EntityID
		if per[k] >= perSource || len(out) >= maxPassages {
			continue
		}
		per[k]++
		out = append(out, p)
	}
	num := map[string]int{}
	for i := range out {
		k := out[i].src.EntityType + ":" + out[i].src.EntityID
		if _, ok := num[k]; !ok {
			num[k] = len(num) + 1
		}
		out[i].src.N = num[k]
	}
	return out
}

func sourcesText(use []passage) string {
	var b strings.Builder
	for _, p := range use {
		fmt.Fprintf(&b, "Source [%d] %s:\n%s\n\n", p.src.N, p.src.Title, p.text)
	}
	return b.String()
}

var citeRE = regexp.MustCompile(`\[(\d{1,3})\]`)

// buildSources lists each numbered source once, marked cited when the answer names it, with the first passage as its excerpt.
func buildSources(use []passage, answer string) []Source {
	cited := map[int]bool{}
	for _, m := range citeRE.FindAllStringSubmatch(answer, -1) {
		if n, err := strconv.Atoi(m[1]); err == nil {
			cited[n] = true
		}
	}
	var out []Source
	seen := map[int]bool{}
	anyCited := len(cited) > 0
	for _, p := range use {
		// With citations, the sources are the ones the answer names; with none, everything it was shown, so the reader can still check.
		if anyCited && !cited[p.src.N] {
			continue
		}
		if seen[p.src.N] {
			continue
		}
		seen[p.src.N] = true
		src := p.src
		src.Cited = cited[src.N]
		ex := strings.Join(strings.Fields(p.text), " ")
		if len(ex) > 240 {
			ex = ex[:240] + "..."
		}
		src.Excerpt = ex
		out = append(out, src)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].N < out[j].N })
	return out
}
