//go:build !(js && wasm)

package sheets

import (
	"errors"
	"sort"
	"time"
)

// Range history: what a block of cells held at each saved version of the sheet, and who changed it. The saved versions
// are the snapshots the editing layer keeps (one at least every minute while people edit), so a run of quick edits shows
// as one change by the person who made the last of them.

// Snapshot is one saved version of a sheet.
type Snapshot struct {
	Version int64
	By      string
	At      time.Time
	Name    string
	Body    string
}

// CellChange is one cell that differs from the version before.
type CellChange struct {
	C    string `json:"c"`
	From string `json:"from"`
	To   string `json:"to"`
}

// HistoryEntry is a version in which the range changed.
type HistoryEntry struct {
	Version int64        `json:"version"`
	By      string       `json:"by"`
	At      time.Time    `json:"at"`
	Name    string       `json:"name,omitempty"`
	Changes []CellChange `json:"changes"`
	// Cells is the whole range as the version held it, for restoring it; absent when the range is too big to carry.
	Cells map[string]string `json:"cells,omitempty"`
}

// Limits of one history answer.
const (
	MaxHistoryCells = 2000 // the largest range asked about
	maxHistoryFull  = 400  // the largest range whose every cell travels with an entry
	maxHistoryChg   = 200  // changes listed for one entry
)

// ErrRangeTooBig is a history asked for a range with more cells than MaxHistoryCells.
var ErrRangeTooBig = errors.New("pick a smaller range: history is kept for up to 2,000 cells at a time")

// RangeHistory reads snapshots (oldest first) and answers, newest first, the versions in which the range of the tab
// changed. The first snapshot is the baseline: it is listed only for what it already held when the oldest kept version
// began, never as a change.
func RangeHistory(snaps []Snapshot, tab, rng string) ([]HistoryEntry, error) {
	rects := parseRanges(rng)
	if len(rects) == 0 {
		return nil, ErrBad
	}
	var addrs []string
	for _, r := range rects {
		if (r.r2-r.r1+1)*(r.c2-r.c1+1) > MaxHistoryCells || len(addrs) > MaxHistoryCells {
			return nil, ErrRangeTooBig
		}
		for row := r.r1; row <= r.r2; row++ {
			for c := r.c1; c <= r.c2; c++ {
				addrs = append(addrs, Addr(row, c))
			}
		}
	}
	if len(addrs) > MaxHistoryCells {
		return nil, ErrRangeTooBig
	}
	var prev map[string]string
	var out []HistoryEntry
	for i, sn := range snaps {
		cur := map[string]string{}
		if g, err := Parse(sn.Body); err == nil {
			if t := g.Tab(tab); t != nil {
				for _, a := range addrs {
					if c := t.Cells[a]; c != nil && c.V != "" {
						cur[a] = c.V
					}
				}
			}
		}
		if i > 0 {
			var ch []CellChange
			for _, a := range addrs {
				if prev[a] != cur[a] {
					ch = append(ch, CellChange{C: a, From: prev[a], To: cur[a]})
				}
			}
			if len(ch) > 0 {
				if len(ch) > maxHistoryChg {
					ch = ch[:maxHistoryChg]
				}
				e := HistoryEntry{Version: sn.Version, By: sn.By, At: sn.At, Name: sn.Name, Changes: ch}
				if len(addrs) <= maxHistoryFull {
					e.Cells = map[string]string{}
					for _, a := range addrs {
						e.Cells[a] = cur[a]
					}
				}
				out = append(out, e)
			}
		}
		prev = cur
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Version > out[j].Version })
	return out, nil
}
