// Package outofoffice reads where staff have marked themselves out of office and keeps it in Hearth, so every place that decides who owes
// a daily report asks one question (the database function hearth_out_until, migration 00162) and nobody is excused by name. Approved time
// off is already in Hearth. A Google Calendar out-of-office event and a Gmail vacation responder are read here, for each person at the
// company domain, through the same keyless delegation the groups sync uses, and written to out_of_office as one row per marked stretch.
package outofoffice

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Stretch is one run of days somebody has marked themselves out.
type Stretch struct {
	// Source is "calendar" or "gmail".
	Source     string
	Start, End time.Time
}

// Source is where the marks are read: one person's out-of-office stretches between two moments.
type Source interface {
	Stretches(ctx context.Context, email string, from, to time.Time, loc *time.Location) ([]Stretch, error)
}

type Service struct {
	db  *pgxpool.Pool
	src Source
	log *slog.Logger
}

func New(db *pgxpool.Pool, src Source, log *slog.Logger) *Service {
	return &Service{db: db, src: src, log: log}
}

// Result says what a sync did.
type Result struct {
	People, Stretches, Failed int
}

// Window is how far ahead the sync looks. A responder with no end date is held to it and read again at the next run, so it stops
// counting the moment it is switched off.
const Window = 60 * 24 * time.Hour

// Sync reads every active person at domain and replaces their stored stretches. A person whose read failed keeps what they had.
func (s *Service) Sync(ctx context.Context, domain string, now time.Time, loc *time.Location) (Result, error) {
	var res Result
	rows, err := s.db.Query(ctx, `
		SELECT p.id::text, p.org_id::text, e.email FROM principals p
		  JOIN (SELECT principal_id, lower(email::text) AS email FROM local_credentials
		        UNION SELECT principal_id, lower(email::text) FROM user_identities WHERE email IS NOT NULL) e ON e.principal_id = p.id
		 WHERE p.kind = 'user' AND p.status = 'active' AND e.email LIKE '%@' || lower($1)`, domain)
	if err != nil {
		return res, fmt.Errorf("outofoffice: people: %w", err)
	}
	type who struct{ id, org, email string }
	var people []who
	seen := map[string]bool{}
	for rows.Next() {
		var w who
		if err := rows.Scan(&w.id, &w.org, &w.email); err != nil {
			rows.Close()
			return res, err
		}
		if !seen[w.id] {
			seen[w.id] = true
			people = append(people, w)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return res, err
	}
	from, to := now.AddDate(0, 0, -1), now.Add(Window)
	for _, w := range people {
		res.People++
		st, err := s.src.Stretches(ctx, w.email, from, to, loc)
		if err != nil {
			res.Failed++
			s.log.WarnContext(ctx, "out of office read", "person", w.id, "error", err)
			continue
		}
		if err := s.replace(ctx, w.org, w.id, from, st); err != nil {
			return res, err
		}
		res.Stretches += len(st)
	}
	return res, nil
}

func (s *Service) replace(ctx context.Context, org, person string, from time.Time, st []Stretch) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `DELETE FROM out_of_office WHERE principal_id = $1::uuid AND ends_at > $2`, person, from); err != nil {
		return err
	}
	for _, x := range st {
		if !x.End.After(x.Start) {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO out_of_office (principal_id, org_id, source, starts_at, ends_at) VALUES ($1::uuid, $2::uuid, $3, $4, $5)
			ON CONFLICT (principal_id, source, starts_at) DO UPDATE SET ends_at = EXCLUDED.ends_at, synced_at = now()`,
			person, org, x.Source, x.Start, x.End); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// Out says whether somebody is out of office on an office day, and the last day they are out.
func (s *Service) Out(ctx context.Context, person, day string, loc *time.Location) (until string, out bool, err error) {
	var u *string
	if err := s.db.QueryRow(ctx, `SELECT to_char(hearth_out_until($1::uuid, $2::date, $3), 'YYYY-MM-DD')`, person, day, loc.String()).Scan(&u); err != nil {
		return "", false, err
	}
	if u == nil {
		return "", false, nil
	}
	return *u, true, nil
}

// Google reads Calendar and Gmail as each person, by domain-wide delegation. Sign is the keyless signer (groupsync.Federated.Signer).
type Google struct {
	Account string
	Sign    func(ctx context.Context, claims []byte) (string, error)
	HTTP    *http.Client
	// Test seams; empty uses Google's.
	TokenURL, CalendarBase, GmailBase string
}

const (
	scopeCalendar = "https://www.googleapis.com/auth/calendar.readonly"
	scopeGmail    = "https://www.googleapis.com/auth/gmail.settings.basic"
)

func (g *Google) client() *http.Client {
	if g.HTTP != nil {
		return g.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func or(v, d string) string {
	if v != "" {
		return strings.TrimRight(v, "/")
	}
	return d
}

func (g *Google) token(ctx context.Context, subject, scope string) (string, error) {
	aud := or(g.TokenURL, "https://oauth2.googleapis.com/token")
	now := time.Now()
	cl, _ := json.Marshal(map[string]any{"iss": g.Account, "sub": subject, "scope": scope, "aud": aud, "iat": now.Unix(), "exp": now.Add(50 * time.Minute).Unix()})
	assertion, err := g.Sign(ctx, cl)
	if err != nil {
		return "", err
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {assertion}}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, aud, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := g.client().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var tr struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	_ = json.Unmarshal(b, &tr)
	if resp.StatusCode != 200 || tr.AccessToken == "" {
		// The code only: the body can echo the assertion.
		return "", fmt.Errorf("google token for %s: %d %s", scope[strings.LastIndex(scope, "/")+1:], resp.StatusCode, tr.Error)
	}
	return tr.AccessToken, nil
}

func (g *Google) get(ctx context.Context, tok, u string, out any) error {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := g.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode != 200 {
		return fmt.Errorf("google %d", resp.StatusCode)
	}
	return json.Unmarshal(b, out)
}

type gtime struct {
	DateTime string `json:"dateTime"`
	Date     string `json:"date"`
}

func (t gtime) at(loc *time.Location) (time.Time, bool) {
	if t.DateTime != "" {
		v, err := time.Parse(time.RFC3339, t.DateTime)
		return v, err == nil
	}
	if t.Date != "" {
		v, err := time.ParseInLocation("2006-01-02", t.Date, loc)
		return v, err == nil
	}
	return time.Time{}, false
}

// Stretches is the person's Calendar out-of-office events and their Gmail vacation responder when it is on.
func (g *Google) Stretches(ctx context.Context, email string, from, to time.Time, loc *time.Location) ([]Stretch, error) {
	var out []Stretch
	ctok, err := g.token(ctx, email, scopeCalendar)
	if err != nil {
		return nil, err
	}
	page := ""
	for i := 0; i < 10; i++ {
		q := url.Values{"eventTypes": {"outOfOffice"}, "singleEvents": {"true"}, "timeMin": {from.UTC().Format(time.RFC3339)}, "timeMax": {to.UTC().Format(time.RFC3339)}, "maxResults": {"250"}}
		if page != "" {
			q.Set("pageToken", page)
		}
		var ev struct {
			Items []struct {
				Status     string `json:"status"`
				Start, End gtime
			} `json:"items"`
			Next string `json:"nextPageToken"`
		}
		if err := g.get(ctx, ctok, or(g.CalendarBase, "https://www.googleapis.com/calendar/v3")+"/calendars/primary/events?"+q.Encode(), &ev); err != nil {
			return nil, fmt.Errorf("calendar: %w", err)
		}
		for _, e := range ev.Items {
			s, ok1 := e.Start.at(loc)
			t, ok2 := e.End.at(loc)
			if e.Status != "cancelled" && ok1 && ok2 {
				out = append(out, Stretch{Source: "calendar", Start: s, End: t})
			}
		}
		if ev.Next == "" {
			break
		}
		page = ev.Next
	}
	gtok, err := g.token(ctx, email, scopeGmail)
	if err != nil {
		return nil, err
	}
	var v struct {
		Enable bool   `json:"enableAutoReply"`
		Start  string `json:"startTime"`
		End    string `json:"endTime"`
	}
	if err := g.get(ctx, gtok, or(g.GmailBase, "https://gmail.googleapis.com/gmail/v1")+"/users/me/settings/vacation", &v); err != nil {
		return nil, fmt.Errorf("gmail: %w", err)
	}
	if v.Enable {
		start, end := from, to
		if ms, err := strconv.ParseInt(v.Start, 10, 64); err == nil && ms > 0 {
			start = time.UnixMilli(ms)
		}
		if ms, err := strconv.ParseInt(v.End, 10, 64); err == nil && ms > 0 {
			end = time.UnixMilli(ms)
		}
		out = append(out, Stretch{Source: "gmail", Start: start, End: end})
	}
	return out, nil
}
