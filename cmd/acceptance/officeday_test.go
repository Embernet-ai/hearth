package main

import (
	"testing"
	"time"
)

// 00:05 UTC on 3 December is 19:05 on 2 December in the office. Yesterday, to the office, is 1 December; the runner's own
// clock said 2 December, which the server counts as today and so not overdue (the failure of run 46998052746).
func TestOfficeDayAfterUTCMidnightIsStillTheOfficesDay(t *testing.T) {
	at := time.Date(2026, 12, 3, 0, 5, 0, 0, time.UTC)
	if got := officeDay(at, -1); got != "2026-12-01" {
		t.Errorf("yesterday = %s, want 2026-12-01", got)
	}
	if got := officeDay(at, 0); got != "2026-12-02" {
		t.Errorf("today = %s, want 2026-12-02", got)
	}
	if naive := at.AddDate(0, 0, -1).Format("2006-01-02"); naive != "2026-12-02" {
		t.Fatalf("the old formula gave %s; the premise of this test changed", naive)
	}
}
