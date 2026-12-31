package crmsync

// The people of the Leads, read from EmberOps in bulk.
//
// Going through the people of the Leads asked EmberOps for each person one at a time (get_by_hearth_id), about 3,700 calls in 27 minutes on 2026-12-31, each
// one a round trip across a slow link. The same people are four lists: the Contacts with the fields the sync compares, and their emails, phones and links,
// which are child tables. This reads those four lists once, puts each person's rows together the way a single read returns them, and answers every lookup
// from memory.
//
// It decides nothing a single read would not. The first bulkCheck lookups are also read one at a time and the two answers are compared on what the sync
// goes by (is the person there, and does EmberOps already hold everything Hearth would send); the first difference stops the bulk read for the rest of the
// run, which then reads one at a time as it always did. A list that cannot be read (a field a site does not have is a 417) does the same.

import (
	"context"
	"time"

	"github.com/Embernet-ai/hearth/internal/emberops"
)

// bulkCheck is how many lookups are read both ways before the bulk read is trusted for the rest of the run (a variable so a test can lower it).
var bulkCheck = 25

// bulkContactFields are the Contact fields the sync compares or reports on, which is every scalar key a contact document carries.
var bulkContactFields = []string{"name", "hearth_id", "first_name", "last_name", "designation", "hearth_notes", "hearth_deleted_at", "hearth_url",
	"hearth_owner", "unsubscribed", "owner"}

// bulkState is the bulk read of one pass over the people.
type bulkState struct {
	rows    map[string]emberops.Row // by Hearth id
	broken  bool                    // read failed or a check differed: single reads from here on
	checked int
	served  int // lookups answered from the lists
	single  int // lookups read one at a time
	took    time.Duration
}

// contactRow is the EmberOps Contact for a Hearth id and whether there is one: from the bulk read when the pass has one that can be trusted, else read one
// at a time. doc is what the sync is about to send, which the first lookups are checked with.
func (s *Syncer) contactRow(ctx context.Context, id string, doc map[string]any) (emberops.Row, bool, error) {
	b := s.bulk
	if b == nil || b.broken {
		if b != nil {
			b.single++
		}
		return fetch(ctx, s.ops, "Contact", id)
	}
	row, ok := b.rows[id]
	if b.checked < bulkCheck {
		b.checked++
		srow, sok, err := fetch(ctx, s.ops, "Contact", id)
		if err != nil {
			return nil, false, err
		}
		if sok != ok || (ok && s.same(ctx, doc, row) != s.same(ctx, doc, srow)) {
			b.broken = true
			s.say("the bulk read of Contacts and a single read disagree on a person (%s): reading one at a time from here", id)
			b.single++
			return srow, sok, nil
		}
		if b.checked == bulkCheck {
			s.say("bulk read of Contacts checked against %d single reads: they agree", bulkCheck)
		}
		b.served++
		return srow, sok, nil
	}
	b.served++
	return row, ok, nil
}

// startBulk reads the lists. A failure is not the run's failure: it leaves the pass reading one at a time.
func (s *Syncer) startBulk(ctx context.Context) {
	s.bulk = nil
	if !s.whole || s.noBulk {
		return
	}
	began := time.Now()
	b := &bulkState{rows: map[string]emberops.Row{}}
	s.bulk = b
	fail := func(what string, err error) {
		b.broken = true
		s.say("bulk read of Contacts is off, reading one at a time (%s: %v)", what, err)
	}
	contacts, err := s.ops.ListAll(ctx, emberops.ListQuery{Doctype: "Contact", Fields: bulkContactFields, OrderBy: "name asc"}, readAll)
	if err != nil {
		fail("contacts", err)
		return
	}
	child := func(dt string, fields []string) (map[string][]any, error) {
		rows, err := s.ops.ListAll(ctx, emberops.ListQuery{Doctype: dt, Parent: "Contact", Fields: fields, OrderBy: "parent asc, idx asc"}, readAll)
		if err != nil {
			return nil, err
		}
		by := map[string][]any{}
		for _, r := range rows {
			p, _ := r["parent"].(string)
			by[p] = append(by[p], map[string]any(r))
		}
		return by, nil
	}
	mail, err := child("Contact Email", []string{"parent", "email_id", "is_primary"})
	if err != nil {
		fail("emails", err)
		return
	}
	phone, err := child("Contact Phone", []string{"parent", "phone", "is_primary_phone"})
	if err != nil {
		fail("phones", err)
		return
	}
	links, err := child("Dynamic Link", []string{"parent", "link_doctype", "link_name"})
	if err != nil {
		fail("links", err)
		return
	}
	for _, c := range contacts {
		hid, _ := c["hearth_id"].(string)
		name, _ := c["name"].(string)
		if hid == "" {
			continue
		}
		r := emberops.Row{}
		for k, v := range c {
			r[k] = v
		}
		r["email_ids"], r["phone_nos"], r["links"] = orEmpty(mail[name]), orEmpty(phone[name]), orEmpty(links[name])
		b.rows[hid] = r
	}
	b.took = time.Since(began)
	s.say("bulk read of Contacts: %d people, %d emails, %d phones, %d links in %s", len(b.rows), count(mail), count(phone), count(links), b.took.Round(time.Millisecond))
}

func orEmpty(v []any) []any {
	if v == nil {
		return []any{}
	}
	return v
}

func count(m map[string][]any) int {
	n := 0
	for _, v := range m {
		n += len(v)
	}
	return n
}

// endBulk says what the pass did, once.
func (s *Syncer) endBulk() {
	if b := s.bulk; b != nil {
		s.say("people of the Leads: %d answered from the bulk read, %d read one at a time", b.served, b.single)
		s.bulk = nil
	}
}
