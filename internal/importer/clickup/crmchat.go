package clickup

// ClickUp chat: the channels people talked in, the direct messages, and every
// message with its replies. It is read through the v3 chat API and brought into
// Hearth's channels with the members each had, so a private channel or a direct
// message stays visible only to the people in it.

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// ChatMember is somebody in a channel.
type ChatMember struct {
	ID       string
	Name     string
	Username string
	Email    string
}

// ChatMessage is one message. ParentID is set on a reply.
type ChatMessage struct {
	ID       string
	UserID   string
	Content  string
	At       *time.Time
	ParentID string
}

// ChatChannel is a channel or a direct message with what was said in it.
type ChatChannel struct {
	ID         string
	Type       string // CHANNEL, DM, GROUP_DM
	Name       string
	Visibility string // PUBLIC, PRIVATE
	Archived   bool
	CreatorID  string
	ParentID   string
	ParentType int
	CreatedAt  *time.Time
	Members    []ChatMember
	Messages   []ChatMessage
}

type chatMsgJSON struct {
	ID           string    `json:"id"`
	Content      string    `json:"content"`
	Date         numString `json:"date"`
	UserID       numString `json:"user_id"`
	RepliesCount int       `json:"replies_count"`
}

// Chat reads every chat channel in the workspace with its members and messages.
func (c *Client) Chat(ctx context.Context, teamID string, logf func(string, ...any)) ([]ChatChannel, []string, error) {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	var problems []string
	var raw []struct {
		ID         string    `json:"id"`
		Type       string    `json:"type"`
		Name       string    `json:"name"`
		Visibility string    `json:"visibility"`
		Archived   bool      `json:"archived"`
		Creator    numString `json:"creator"`
		CreatedAt  numString `json:"created_at"`
		Parent     struct {
			ID   numString `json:"id"`
			Type int       `json:"type"`
		} `json:"parent"`
	}
	cursor := ""
	for page := 0; page < 100; page++ {
		q := url.Values{}
		q.Set("limit", "100")
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		var resp struct {
			Data []struct {
				ID         string    `json:"id"`
				Type       string    `json:"type"`
				Name       string    `json:"name"`
				Visibility string    `json:"visibility"`
				Archived   bool      `json:"archived"`
				Creator    numString `json:"creator"`
				CreatedAt  numString `json:"created_at"`
				Parent     struct {
					ID   numString `json:"id"`
					Type int       `json:"type"`
				} `json:"parent"`
			} `json:"data"`
			NextCursor string `json:"next_cursor"`
		}
		if err := c.get(ctx, "/v3/workspaces/"+teamID+"/chat/channels?"+q.Encode(), &resp); err != nil {
			return nil, problems, err
		}
		raw = append(raw, resp.Data...)
		if resp.NextCursor == "" || len(resp.Data) == 0 {
			break
		}
		cursor = resp.NextCursor
	}
	out := make([]ChatChannel, 0, len(raw))
	for i, r := range raw {
		if ctx.Err() != nil {
			return out, problems, ctx.Err()
		}
		ch := ChatChannel{ID: r.ID, Type: r.Type, Name: strings.TrimSpace(r.Name), Visibility: r.Visibility, Archived: r.Archived,
			CreatorID: string(r.Creator), ParentID: string(r.Parent.ID), ParentType: r.Parent.Type, CreatedAt: parseUnixMillis(string(r.CreatedAt))}
		var mem struct {
			Data []struct {
				ID       numString `json:"id"`
				Name     string    `json:"name"`
				Username string    `json:"username"`
				Email    string    `json:"email"`
			} `json:"data"`
		}
		if err := c.get(ctx, "/v3/workspaces/"+teamID+"/chat/channels/"+r.ID+"/members", &mem); err != nil {
			problems = append(problems, fmt.Sprintf("members of chat %s: %v", r.ID, err))
		}
		for _, m := range mem.Data {
			ch.Members = append(ch.Members, ChatMember{ID: string(m.ID), Name: m.Name, Username: m.Username, Email: strings.ToLower(strings.TrimSpace(m.Email))})
		}
		cursor := ""
		for page := 0; page < 400; page++ {
			q := url.Values{}
			q.Set("limit", "100")
			if cursor != "" {
				q.Set("cursor", cursor)
			}
			var resp struct {
				Data       []chatMsgJSON `json:"data"`
				NextCursor string        `json:"next_cursor"`
			}
			if err := c.get(ctx, "/v3/workspaces/"+teamID+"/chat/channels/"+r.ID+"/messages?"+q.Encode(), &resp); err != nil {
				problems = append(problems, fmt.Sprintf("messages of chat %s: %v", r.ID, err))
				break
			}
			for _, m := range resp.Data {
				ch.Messages = append(ch.Messages, ChatMessage{ID: m.ID, UserID: string(m.UserID), Content: m.Content, At: parseUnixMillis(string(m.Date))})
				if m.RepliesCount > 0 {
					var rep struct {
						Data []chatMsgJSON `json:"data"`
					}
					if err := c.get(ctx, "/v3/workspaces/"+teamID+"/chat/messages/"+m.ID+"/replies", &rep); err != nil {
						problems = append(problems, fmt.Sprintf("replies of chat message %s: %v", m.ID, err))
						continue
					}
					for _, p := range rep.Data {
						ch.Messages = append(ch.Messages, ChatMessage{ID: p.ID, UserID: string(p.UserID), Content: p.Content, At: parseUnixMillis(string(p.Date)), ParentID: m.ID})
					}
				}
			}
			if resp.NextCursor == "" || len(resp.Data) == 0 {
				break
			}
			cursor = resp.NextCursor
		}
		out = append(out, ch)
		if (i+1)%20 == 0 {
			logf("read %d of %d chat channels", i+1, len(raw))
		}
	}
	return out, problems, nil
}

// ChatChannelPlan is one channel and what is missing from it.
type ChatChannelPlan struct {
	Key        string
	Name       string
	Private    bool
	Archived   bool
	Members    []string
	Creator    string
	CreatedAt  *time.Time
	Messages   []ChatMessagePlan
	ExistingID string
	Done       bool
}

// ChatMessagePlan is one message to write: who said it, when, and whose reply it is.
type ChatMessagePlan struct {
	Key      string
	ParentID string
	Author   string
	Body     string
	At       *time.Time
	Done     bool
}

// planChat decides how every chat channel lands. A channel and a direct message
// keep the members they had who have an account here; a message by somebody
// without one is written under the fallback person and says who said it.
func (pl *planner) chat() {
	byID := map[string]string{} // clickup user id -> email
	nameOf := map[string]string{}
	for _, m := range pl.snap.Members {
		byID[m.ExternalID] = m.Email
		nameOf[m.ExternalID] = m.DisplayName
	}
	principal := func(userID string, ch ChatChannel) (string, string) {
		email := byID[userID]
		who := nameOf[userID]
		for _, m := range ch.Members {
			if m.ID == userID {
				if email == "" {
					email = m.Email
				}
				if who == "" {
					who = m.Name
				}
			}
		}
		if id := pl.st.People[strings.ToLower(email)]; id != "" {
			return id, ""
		}
		if id := pl.st.People[strings.ToLower(who)]; id != "" {
			return id, ""
		}
		if who == "" {
			who = "ClickUp user " + userID
		}
		return pl.fallback, who
	}
	for _, ch := range pl.snap.Chat {
		cp := &ChatChannelPlan{Key: ch.ID, Private: !strings.EqualFold(ch.Visibility, "PUBLIC"), Archived: ch.Archived, CreatedAt: ch.CreatedAt}
		seen := map[string]bool{}
		var names []string
		for _, m := range ch.Members {
			id, unknown := principal(m.ID, ch)
			if unknown == "" && !seen[id] {
				seen[id] = true
				cp.Members = append(cp.Members, id)
			}
			if n := strings.TrimSpace(m.Name); n != "" && !strings.EqualFold(n, "answers") && len(names) < 6 {
				names = append(names, n)
			}
		}
		name := ch.Name
		switch {
		case ch.Type == "DM":
			name = "Direct message: " + strings.Join(names, ", ")
		case ch.Type == "GROUP_DM":
			name = "Group message: " + strings.Join(names, ", ")
		case name == "":
			name = "Channel " + ch.ID
		}
		cp.Name = name
		if id, unknown := principal(ch.CreatorID, ch); unknown == "" {
			cp.Creator = id
		}
		if cp.Creator == "" && len(cp.Members) > 0 {
			cp.Creator = cp.Members[0]
		}
		if cp.Creator == "" {
			cp.Creator = pl.fallback
		}
		if len(cp.Members) == 0 {
			cp.Members = []string{cp.Creator}
		}
		if id := pl.st.Refs["channel:"+ch.ID]; id != "" {
			cp.ExistingID, cp.Done = id, true
		}
		for _, m := range ch.Messages {
			body := strings.TrimSpace(m.Content)
			if body == "" {
				continue
			}
			author, unknown := principal(m.UserID, ch)
			if unknown != "" {
				body = "[" + unknown + " in ClickUp] " + body
			}
			mp := ChatMessagePlan{Key: m.ID, ParentID: m.ParentID, Author: author, Body: body, At: m.At}
			mp.Done = pl.st.Refs["msg:"+m.ID] != ""
			cp.Messages = append(cp.Messages, mp)
		}
		pl.p.Chat = append(pl.p.Chat, cp)
	}
}
