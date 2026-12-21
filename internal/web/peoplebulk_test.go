package web

import "testing"

func TestParseBulkPeople(t *testing.T) {
	rows := parseBulkPeople("# crew\r\nsam@example.com\n\nDana Whitfield, dana@example.com\nLee Park <lee@example.com>\nPat\tpat@example.com\nkim@example.com;Kim Ng\n")
	want := []bulkRow{{"", "sam@example.com"}, {"Dana Whitfield", "dana@example.com"}, {"Lee Park", "lee@example.com"}, {"Pat", "pat@example.com"}, {"Kim Ng", "kim@example.com"}}
	if len(rows) != len(want) {
		t.Fatalf("got %d rows %v, want %d", len(rows), rows, len(want))
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Errorf("row %d: got %+v want %+v", i, rows[i], want[i])
		}
	}
}
