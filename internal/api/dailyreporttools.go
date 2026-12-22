package api

// The daily report through the connector. A person's own Claude files and reads their report with the
// same docs calls the web form uses: the same department (DefaultReportSpace), the same one-a-day
// rule (ErrReportExists) and the same audit trail. Nothing here chooses a day: the report is always
// today's, in the office's time zone, so a report can never be filed for another day from here.

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/agents"
	"github.com/Embernet-ai/hearth/internal/audit"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
)

// reportStore is the part of the documents service the daily report tools need beyond Spine.
type reportStore interface {
	DefaultReportSpace(ctx context.Context, orgID, principalID string) (string, error)
	ReportOn(ctx context.Context, orgID, principalID, day string) (string, error)
	Reports(ctx context.Context, orgID string, actor core.Subjects, f docs.ReportFilter) ([]*docs.ReportEntry, error)
}

func (s *Service) reportStore() reportStore {
	rs, _ := s.docs.(reportStore)
	return rs
}

// reportBodySeparator keeps an appended paragraph apart from what was already there.
func reportBodySeparator(old string) string {
	switch {
	case old == "", strings.HasSuffix(old, "\n\n"):
		return ""
	case strings.HasSuffix(old, "\n"):
		return "\n"
	}
	return "\n\n"
}

var dailyReportTools = []appTool{
	{name: "daily_report", write: true,
		desc: "File your own daily report for today, as the signed-in person. Send the text of the report in body. It goes " +
			"to your department like the Daily report page does, and there is one report a day: if today's is already filed, " +
			"set append to true to add to it. It only ever files today, in the office's time zone (America/New_York). " +
			"Show the person the text and get their OK before calling it.",
		props: map[string]any{
			"body":   p("string", "The report, in the person's own words."),
			"append": p("boolean", "Optional. Add this text to the end of today's report instead of filing a new one. Needed when today's report is already filed."),
		},
		required: []string{"body"},
		run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
			rs := s.reportStore()
			if rs == nil {
				return "", userError("daily reports are not available on this deployment")
			}
			if !c.Person {
				return "", userError("a daily report is filed by the person it belongs to, signed in as themselves")
			}
			body := argStr(a, "body")
			if body == "" {
				return "", userError("body is empty: write what was done today")
			}
			add, _ := a["append"].(bool)
			day := docs.ReportDay(time.Now())
			existing, err := rs.ReportOn(ctx, c.OrgID, c.AgentID, day)
			if err != nil {
				return "", err
			}
			if existing != "" {
				if !add {
					return "", userError("you already filed a daily report for " + day + " (document " + existing + "). Call daily_report again with append set to true to add to it.")
				}
				cur, err := s.docs.Get(ctx, c.OrgID, c.Subjects, existing)
				if err != nil {
					return "", err
				}
				if strings.Contains(cur.Body, body) {
					return "Today's report (" + day + ") already holds this text, so nothing was added.", nil
				}
				nb := cur.Body + reportBodySeparator(cur.Body) + body + "\n"
				if _, err := s.docs.Update(ctx, c.OrgID, c.Subjects, existing, docs.UpdateParams{Body: &nb, ExpectedVersion: cur.Version}); err != nil {
					return "", err
				}
				s.reportAudit(ctx, c, existing, day, "", "append")
				return "Added to today's report (" + day + "), document " + existing + ".", nil
			}
			if add {
				return "", userError("there is no report filed for " + day + " yet to add to; call daily_report without append to file it")
			}
			space, err := rs.DefaultReportSpace(ctx, c.OrgID, c.AgentID)
			if err != nil {
				return "", err
			}
			var sp *string
			if space != "" {
				sp = &space
			}
			d, err := s.docs.Create(ctx, c.OrgID, c.Subjects, docs.CreateParams{
				Kind: docs.KindDailyReport, Title: "Daily report, " + day, Body: body, SpaceID: sp,
			})
			if err != nil {
				return "", err
			}
			s.reportAudit(ctx, c, d.ID, day, space, "file")
			return "Filed today's report (" + day + "), document " + d.ID + ".", nil
		}},
	{name: "list_daily_reports",
		desc: "Your own daily reports, newest first, with their text, and whether today's is filed. Default the last 14 days. " +
			"Use it before daily_report to see if today is already filed, and to read what you wrote on earlier days.",
		props: map[string]any{
			"from": p("string", "Optional. YYYY-MM-DD, the first day. Default 14 days ago."),
			"to":   p("string", "Optional. YYYY-MM-DD, the last day. Default today."),
		},
		run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
			rs := s.reportStore()
			if rs == nil {
				return "", userError("daily reports are not available on this deployment")
			}
			now := time.Now()
			today := docs.ReportDay(now)
			f := docs.ReportFilter{PersonID: c.AgentID, From: argStr(a, "from"), To: argStr(a, "to")}
			for _, v := range []string{f.From, f.To} {
				if v == "" {
					continue
				}
				if _, err := time.Parse("2006-01-02", v); err != nil {
					return "", userError("dates are YYYY-MM-DD")
				}
			}
			if f.To == "" {
				f.To = today
			}
			if f.From == "" {
				f.From = docs.ReportDay(now.AddDate(0, 0, -14))
			}
			list, err := rs.Reports(ctx, c.OrgID, c.Subjects, f)
			if err != nil {
				return "", err
			}
			filed, err := rs.ReportOn(ctx, c.OrgID, c.AgentID, today)
			if err != nil {
				return "", err
			}
			var b strings.Builder
			if filed != "" {
				fmt.Fprintf(&b, "Today (%s) is filed.\n", today)
			} else {
				fmt.Fprintf(&b, "Today (%s) is not filed yet.\n", today)
			}
			if len(list) == 0 {
				b.WriteString("No reports between " + f.From + " and " + f.To + ".")
				return b.String(), nil
			}
			for _, r := range list {
				fmt.Fprintf(&b, "\n## %s (%s)\n%s\n", r.Day, r.SpacePath, strings.TrimSpace(r.Body))
			}
			return b.String(), nil
		}},
}

func (s *Service) reportAudit(ctx context.Context, c *agents.Caller, docID, day, space, how string) {
	if s.db == nil {
		return
	}
	_ = audit.Record(ctx, s.db, audit.Entry{
		OrgID: c.OrgID, ActorID: c.AgentID, Action: audit.ActionDailyReportFile,
		EntityType: "document", EntityID: docID,
		After: map[string]string{"day": day, "space_id": space, "via": "mcp " + how},
	})
}
