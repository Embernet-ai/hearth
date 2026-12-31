package crmsync

import "context"

// SetBulkCheck lets a test lower how many lookups are read both ways, and gives back what it was.
func SetBulkCheck(n int) (old int) { old, bulkCheck = bulkCheck, n; return old }

// SetActivityPage lets a test read the timeline a few notes at a time, and gives back what it was.
func SetActivityPage(n int) (old int) { old, activityPage = activityPage, n; return old }

// TimelineActivities is the notes and calls the timeline pass reads, as "note id:target id" in the order it reads them.
func (s *Syncer) TimelineActivities(ctx context.Context) ([]string, error) {
	acts, err := s.activities(ctx)
	var out []string
	for _, a := range acts {
		out = append(out, a.ID+":"+a.TargetID)
	}
	return out, err
}
