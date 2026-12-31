package crmsync_test

// The timeline is read a page of notes at a time, each a short statement, so a slow or cold database cannot run one read past the web pool's statement
// limit. Every note is read once and in order across the pages, whatever its targets, including a note about nothing and notes made at the same moment.

import (
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/crmsync"
)

func TestTheTimelineIsReadInPagesAndNoNoteIsLostOrRepeated(t *testing.T) {
	ctx, exec, org, contacts, ops, db, _, _ := placeFixture(t, 3)
	who := uuid.NewString()
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Pat Seller')`, who, org)
	// 11 notes: ties on the time, one about nothing, one about two people.
	for i := 0; i < 11; i++ {
		id := uuid.NewString()
		exec(`INSERT INTO crm_activities (id, org_id, kind, title, body, created_by, occurred_at) VALUES ($1,$2,'note','n','b', $4, timestamptz '2026-12-30 10:00+00' + make_interval(mins => $3::int))`,
			id, org, i/3, who)
		targets := []string{contacts[i%len(contacts)]}
		switch i {
		case 4:
			targets = nil
		case 7:
			targets = []string{contacts[0], contacts[1]}
		}
		for _, c := range targets {
			exec(`INSERT INTO crm_activity_targets (activity_id, target_type, target_id) VALUES ($1,'contact',$2::uuid)`, id, c)
		}
	}
	s := crmsync.New(db, ops, org)
	all, err := s.TimelineActivities(ctx)
	if err != nil {
		t.Fatal(err)
	}
	old := crmsync.SetActivityPage(2)
	defer crmsync.SetActivityPage(old)
	paged, err := s.TimelineActivities(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(paged) != 11 || len(all) != 11 { // 11 notes, one with no target and one with two: 11 - 1 + 1
		t.Fatalf("whole read %d, paged read %d, want 11 each", len(all), len(paged))
	}
	for i := range all {
		if all[i] != paged[i] {
			t.Fatalf("row %d differs: whole %s, paged %s", i, all[i], paged[i])
		}
	}
	seen := map[string]bool{}
	for _, p := range paged {
		if seen[p] {
			t.Fatalf("%s read twice", p)
		}
		seen[p] = true
	}
}
