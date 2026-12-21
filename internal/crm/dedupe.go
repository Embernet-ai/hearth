package crm

// What counts as the same person or the same firm. One place, so the Duplicates page, the merge and the check that runs when somebody
// creates a record all agree.
//
// A match needs more than a shared word. A shared switchboard number is not one person, "Info" and "Marketing" are not names, and
// 150 contacts that all came in as "(no name)" are not one contact, so a name is only a key when it is a real one (two or more words,
// not a placeholder) and a phone number only counts when the two names could be the same person.

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"
)

var placeholderNames = map[string]bool{
	"": true, "unknown": true, "n/a": true, "na": true, "none": true, "null": true, "test": true, "stealth": true, "stealth mode": true,
	"stealth startup": true, "confidential": true, "self employed": true, "self-employed": true, "freelance": true, "freelancer": true,
	"individual": true, "private": true, "tbd": true, "-": true, "info": true, "marketing": true, "sales": true, "support": true,
	"admin": true, "contact": true, "office": true, "reception": true,
}

// placeholder reports a name that stands for nobody in particular.
func placeholder(name string) bool {
	n := strings.ToLower(strings.Join(strings.Fields(name), " "))
	if placeholderNames[n] {
		return true
	}
	return strings.Contains(n, "(no name") || strings.Contains(n, "no name in") || strings.HasPrefix(n, "no name") || strings.HasPrefix(n, "unknown ")
}

var parens = regexp.MustCompile(`\([^)]*\)`)

var suffixes = map[string]bool{"jr": true, "sr": true, "ii": true, "iii": true, "iv": true}

// personTokens splits a person's name into lowercase words with the parenthesised nickname and the punctuation taken off, and returns the
// generational suffix (jr, sr, ii) separately, because Etienne Borm Jr. and Etienne Borm Sr. are two people.
func personTokens(name string) (tokens []string, suffix string) {
	name = parens.ReplaceAllString(strings.ToLower(name), " ")
	f := func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\'' }
	for _, w := range strings.FieldsFunc(name, f) {
		w = strings.Trim(w, "'")
		if w == "" {
			continue
		}
		if suffixes[w] {
			suffix = w
			continue
		}
		tokens = append(tokens, w)
	}
	// "Alex Nelson Alex Nelson" is the same name typed twice.
	if n := len(tokens); n >= 4 && n%2 == 0 && strings.Join(tokens[:n/2], " ") == strings.Join(tokens[n/2:], " ") {
		tokens = tokens[:n/2]
	}
	return tokens, suffix
}

// personKey is a name as a comparison key, or "" when it is not a name that identifies somebody.
func personKey(name string) string {
	if placeholder(name) {
		return ""
	}
	t, suf := personTokens(name)
	if len(t) < 2 {
		return ""
	}
	return strings.Join(t, " ") + "|" + suf
}

var nicknames = map[string]string{
	"nick": "nicholas", "bill": "william", "will": "william", "billy": "william", "bob": "robert", "rob": "robert", "bobby": "robert",
	"dan": "daniel", "danny": "daniel", "mike": "michael", "chris": "christopher", "tom": "thomas", "tommy": "thomas", "jim": "james",
	"jimmy": "james", "joe": "joseph", "dave": "david", "steve": "steven", "stephen": "steven", "matt": "matthew", "tim": "timothy",
	"tony": "anthony", "andy": "andrew", "drew": "andrew", "ben": "benjamin", "ed": "edward", "eddie": "edward", "rick": "richard",
	"rich": "richard", "dick": "richard", "pat": "patrick", "sam": "samuel", "alex": "alexander", "jeff": "jeffrey", "greg": "gregory",
	"ken": "kenneth", "larry": "lawrence", "kate": "katherine", "kathy": "katherine", "katie": "katherine", "liz": "elizabeth",
	"beth": "elizabeth", "jen": "jennifer", "jenny": "jennifer", "sue": "susan", "pete": "peter", "charlie": "charles", "chuck": "charles",
	"ron": "ronald", "don": "donald", "jon": "jonathan", "josh": "joshua", "zach": "zachary", "ted": "edward", "hank": "henry", "jerry": "gerald",
}

func canonFirst(s string) string {
	if c, ok := nicknames[s]; ok {
		return c
	}
	return s
}

// compatibleNames says whether two names could be one person: the same words, one a subset of the other, or the same surname with
// first names that are the same, nicknames of each other, or one the start of the other. Different generational suffixes never are.
func compatibleNames(a, b string) bool {
	if placeholder(a) || placeholder(b) {
		return false
	}
	ta, sa := personTokens(a)
	tb, sb := personTokens(b)
	if len(ta) == 0 || len(tb) == 0 {
		return false
	}
	if sa != "" && sb != "" && sa != sb {
		return false
	}
	if len(ta) >= 2 && len(tb) >= 2 && ta[len(ta)-1] == tb[len(tb)-1] {
		fa, fb := canonFirst(ta[0]), canonFirst(tb[0])
		if fa == fb {
			return true
		}
		if len(fa) >= 3 && len(fb) >= 3 && (strings.HasPrefix(fa, fb) || strings.HasPrefix(fb, fa)) {
			return true
		}
	}
	// One name holds every word of the other (a middle name, a nickname in the text), and the shorter one is a full name.
	short, long := ta, tb
	if len(short) > len(long) {
		short, long = long, short
	}
	if len(short) >= 2 {
		in := map[string]bool{}
		for _, w := range long {
			in[w] = true
		}
		all := true
		for _, w := range short {
			if !in[w] {
				all = false
				break
			}
		}
		return all
	}
	return false
}

var genericMail = map[string]bool{
	"gmail.com": true, "googlemail.com": true, "yahoo.com": true, "outlook.com": true, "hotmail.com": true, "live.com": true, "msn.com": true,
	"icloud.com": true, "me.com": true, "aol.com": true, "att.net": true, "sbcglobal.net": true, "comcast.net": true, "verizon.net": true,
	"protonmail.com": true, "proton.me": true, "att-mail.com": true,
}

// mailDomain is the part of an address after the @, or "" for a webmail domain that says nothing about where somebody works.
func mailDomain(email string) string {
	i := strings.LastIndex(email, "@")
	if i < 0 {
		return ""
	}
	d := strings.ToLower(strings.TrimSpace(email[i+1:]))
	if genericMail[d] {
		return ""
	}
	return d
}

var legalSuffix = map[string]bool{"inc": true, "llc": true, "ltd": true, "corp": true, "co": true, "corporation": true, "company": true,
	"gmbh": true, "plc": true, "lp": true, "llp": true, "sa": true, "ag": true, "bv": true, "pty": true, "limited": true, "incorporated": true}

// companyKey is a firm's name as a comparison key, with case, punctuation and a trailing legal form (Inc, LLC) taken off, or "" when
// the name stands for no firm in particular.
func companyKey(name string) string {
	if placeholder(name) {
		return ""
	}
	f := func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }
	w := strings.FieldsFunc(strings.ToLower(strings.ReplaceAll(name, "&", " and ")), f)
	for len(w) > 1 && legalSuffix[w[len(w)-1]] {
		w = w[:len(w)-1]
	}
	if len(w) == 0 {
		return ""
	}
	return strings.Join(w, " ")
}

// dsu is a union-find over record ids, so records joined by different keys end up in one group.
type dsu map[string]string

func (d dsu) find(x string) string {
	if _, ok := d[x]; !ok {
		d[x] = x
	}
	for d[x] != x {
		d[x] = d[d[x]]
		x = d[x]
	}
	return x
}

func (d dsu) union(a, b string) {
	ra, rb := d.find(a), d.find(b)
	if ra != rb {
		d[ra] = rb
	}
}

// ProbableDuplicate is the error a create gives when the record looks like one already here. It is an ErrDuplicate, and it says which
// record, so a caller can open that one or fold the new details into it instead.
type ProbableDuplicate struct {
	ID, Name, Why string
}

func (e *ProbableDuplicate) Error() string {
	return fmt.Sprintf("%s: %s is already here (%s); open that record instead of adding a second", ErrDuplicate.Error(), e.Name, e.Why)
}

func (e *ProbableDuplicate) Is(target error) bool { return target == ErrDuplicate }

// ExistingRecord is the id of the record a create was refused for, or "".
func ExistingRecord(err error) string {
	var p *ProbableDuplicate
	if errors.As(err, &p) {
		return p.ID
	}
	return ""
}

// probableContact refuses a new person who is somebody already here: their address is another person's extra address, or a person of the
// same full name is already at the same company. The unique index on the main address has already caught the plain case.
func (s *Service) probableContact(ctx context.Context, orgID, name, email string, company *string) error {
	if e := strings.ToLower(strings.TrimSpace(email)); e != "" {
		var id, n string
		err := s.db.QueryRow(ctx, `SELECT id::text, name FROM contacts WHERE org_id = $1 AND deleted_at IS NULL
			AND EXISTS (SELECT 1 FROM unnest(extra_emails) x WHERE lower(x) = $2) LIMIT 1`, orgID, e).Scan(&id, &n)
		if err == nil {
			return &ProbableDuplicate{ID: id, Name: n, Why: "that address is one of theirs"}
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("crm: look for a duplicate: %w", err)
		}
	}
	key := personKey(name)
	if key == "" || company == nil || *company == "" {
		return nil
	}
	rows, err := s.db.Query(ctx, `SELECT id::text, name FROM contacts WHERE org_id = $1 AND deleted_at IS NULL AND company_id = $2::uuid`, orgID, *company)
	if err != nil {
		return fmt.Errorf("crm: look for a duplicate: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, n string
		if err := rows.Scan(&id, &n); err != nil {
			return err
		}
		if personKey(n) == key {
			return &ProbableDuplicate{ID: id, Name: n, Why: "same name at the same company"}
		}
	}
	return rows.Err()
}

// probableCompany refuses a new firm whose name is one already here, ignoring case, punctuation and a trailing Inc or LLC.
func (s *Service) probableCompany(ctx context.Context, orgID, name string) error {
	key := companyKey(name)
	if key == "" {
		return nil
	}
	first := strings.Fields(key)[0]
	rows, err := s.db.Query(ctx, `SELECT id::text, name FROM companies WHERE org_id = $1 AND deleted_at IS NULL
		AND lower(btrim(regexp_replace(name, '[^a-zA-Z0-9]+', ' ', 'g'))) LIKE $2`, orgID, strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(first)+"%")
	if err != nil {
		return fmt.Errorf("crm: look for a duplicate: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, n string
		if err := rows.Scan(&id, &n); err != nil {
			return err
		}
		if companyKey(n) == key {
			return &ProbableDuplicate{ID: id, Name: n, Why: "same company name"}
		}
	}
	return rows.Err()
}
