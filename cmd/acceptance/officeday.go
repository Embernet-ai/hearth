package main

import (
	"time"

	"github.com/Embernet-ai/hearth/internal/docs"
)

// officeDay is the calendar date, as YYYY-MM-DD, that t falls on in the office, plus days. The server counts a due date,
// a day, a week and a month in the office's zone, so a check that builds a date from the runner's own clock (UTC on CI)
// is a day ahead of the server between 00:00 UTC and the office's midnight: a task due "yesterday" by the runner's
// clock was due today by the server's, and the dashboard's overdue number did not move.
func officeDay(t time.Time, days int) string {
	return t.In(docs.OfficeZone()).AddDate(0, 0, days).Format("2006-01-02")
}
