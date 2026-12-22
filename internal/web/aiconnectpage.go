package web

// Connect your AI: one page under Settings that gives each person what they need to hand their daily report to an assistant, Hearth's
// own or one they bring (Claude, ChatGPT, Grok), and gives an admin the org's controls over the assistants people connect. Bring-your-own
// assistants arrive through Hearth's connector (internal/mcpserver), signed in through Vord as the person, so what they may do is what
// the person may do.

import (
	"net/http"
	"net/url"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/docs"
)

// AIConnectLine is how to connect one assistant, with the page of that product's own docs it was checked against.
type AIConnectLine struct {
	Name, Steps, DocsURL string
}

// AIConnection is one person's use of one assistant, for the admin's list.
type AIConnection struct {
	PrincipalID, Person, Client, LastUsed string
	Calls                                 int64
	Revoked                               bool
}

// AIConnectPage is the data of /settings/ai.
type AIConnectPage struct {
	MCPURL, ClientID, Audience, Role string
	AssistantOn                      bool
	Lines                            []AIConnectLine
	Prompt                           string
	ReportDay                        string
	ReportFiled                      bool
	Admin                            bool
	BYOAllowed                       bool
	Connections                      []AIConnection
	Notice                           string
}

// dailyReportPrompt is the paste-in prompt: it works in any assistant that has the Hearth connector, and files only today's report,
// only after the person says yes.
const dailyReportPrompt = `You are my assistant for my end-of-day report. I want my daily report filed in Hearth, our company's work hub, every workday, and I want it to take me about a minute. You have my go-ahead to do all of this for me, using the Hearth connector.

SET UP (once): if you cannot see Hearth's tools (daily_report, list_daily_reports, list, search), tell me to add the Hearth connector for you with the server URL and sign-in I was given, then carry on when it is there.

EVERY WORKDAY, when I say "report" or "end of day":
1. Call list_daily_reports. If today is already filed, show me what is there and ask if I want to add something to it.
2. Gather what I did today. Use the Hearth tools: list my tasks and work orders that changed today, my time entries, and my calendar events and chat if you can see them. Use any other connector you have that shows my work today, such as my calendar. Do not invent anything: every line comes from something you found or something I told you.
3. Write a short report in my own words, first person, plain and specific: what I finished, what I am in the middle of, what is blocking me, and what is next. A few short lines or bullets is right. Ask me about gaps, such as time that has nothing behind it.
4. Show me the draft and wait. Change it until I say it is good.
5. When I say yes, call daily_report with the text. If today is already filed, call it again with append set to true so my earlier text stays.
6. Tell me it is filed, in one line.

RULES: only ever file today's report, never another day's. Never file or add anything until I have seen the text and said yes. Never file for anyone but me. If a tool refuses, show me the message and stop. If I tell you to skip today, skip it.`

func (s *Server) aiConnectBase(r *http.Request) AIConnectPage {
	id := auth.From(r.Context())
	pg := AIConnectPage{
		MCPURL: s.mcpURL, ClientID: s.mcpClientID, Audience: s.mcpAudience, Role: s.mcpRole,
		AssistantOn: s.ai != nil && s.ai.Enabled(), Prompt: dailyReportPrompt, BYOAllowed: true,
		ReportDay: docs.ReportDay(time.Now()),
	}
	pg.Lines = []AIConnectLine{
		{Name: "Hearth's own Assistant", Steps: "Open Assistant in the rail and ask it to file your daily report, or paste the prompt below. It already has every tool, and nothing to connect."},
		{Name: "Claude (claude.ai, Desktop, mobile)", Steps: "Settings, Connectors, Add custom connector. Name it Hearth, paste the server URL, open Advanced settings, choose Use your own OAuth client, enter the client ID and leave the secret empty. Click Connect and sign in. On a Team or Enterprise plan an Owner adds it in Organization settings first.",
			DocsURL: "https://support.claude.com/en/articles/11175166-get-started-with-custom-connectors-using-remote-mcp"},
		{Name: "ChatGPT", Steps: "Settings, Apps, Advanced settings, turn on Developer mode, then create an app with the server URL and OAuth sign-in, and connect. Filing a report writes to Hearth, and OpenAI allows write actions for custom apps on Business, Enterprise and Education plans.",
			DocsURL: "https://developers.openai.com/api/docs/guides/developer-mode"},
		{Name: "Grok", Steps: "Open grok.com/connectors, New Connector, Custom, paste the server URL and sign in when it asks. On Business or Enterprise an admin adds it with Add Connector, Other.",
			DocsURL: "https://docs.x.ai/grok/connectors"},
	}
	if s.docs != nil && id != nil {
		if got, err := s.docs.ReportOn(r.Context(), id.OrgID, id.PrincipalID, pg.ReportDay); err == nil && got != "" {
			pg.ReportFiled = true
		}
	}
	if s.mcpConn != nil && id != nil {
		if ok, err := s.auth.IsAdmin(r.Context(), id.OrgID, id.PrincipalID); err == nil && ok {
			pg.Admin = true
			if on, err := s.mcpConn.Allowed(r.Context(), id.OrgID); err == nil {
				pg.BYOAllowed = on
			}
			if list, err := s.mcpConn.List(r.Context(), id.OrgID); err == nil {
				for _, c := range list {
					pg.Connections = append(pg.Connections, AIConnection{PrincipalID: c.PrincipalID, Person: c.Person, Client: c.Client,
						LastUsed: c.LastUsed.In(docs.OfficeZone()).Format("2006-01-02 15:04"), Calls: c.Calls, Revoked: c.Revoked})
				}
			}
		}
	}
	return pg
}

func (s *Server) getAIConnect(w http.ResponseWriter, r *http.Request) {
	pg := s.aiConnectBase(r)
	pg.Notice = r.URL.Query().Get("notice")
	s.render(w, r, "aiconnect", page{Title: "Connect your AI", AIConnect: &pg})
}

// postAIConnectPolicy turns bring-your-own assistants on or off for the org. Administrators only.
func (s *Server) postAIConnectPolicy(w http.ResponseWriter, r *http.Request) {
	if s.mcpConn == nil || !s.requireAdmin(w, r) {
		return
	}
	id := auth.From(r.Context())
	on := r.FormValue("allowed") == "on"
	if err := s.mcpConn.SetAllowed(r.Context(), id.OrgID, id.PrincipalID, on); err != nil {
		s.log.ErrorContext(r.Context(), "mcp policy", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not save that")
		return
	}
	msg := "Bring-your-own assistants are on."
	if !on {
		msg = "Bring-your-own assistants are off. Hearth's own Assistant is not affected."
	}
	http.Redirect(w, r, "/settings/ai?notice="+url.QueryEscape(msg), http.StatusSeeOther)
}

// postAIConnectRevoke revokes one person's connection to one assistant. Administrators only.
func (s *Server) postAIConnectRevoke(w http.ResponseWriter, r *http.Request) {
	if s.mcpConn == nil || !s.requireAdmin(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := s.mcpConn.Revoke(r.Context(), id.OrgID, id.PrincipalID, r.FormValue("person"), r.FormValue("client")); err != nil {
		s.fail(w, r, http.StatusBadRequest, err.Error())
		return
	}
	http.Redirect(w, r, "/settings/ai?notice="+url.QueryEscape("Connection revoked. They sign in again to use it."), http.StatusSeeOther)
}
