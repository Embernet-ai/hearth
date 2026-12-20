package meetings

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// client calls the LiveKit server's Twirp API over JSON.
type client struct {
	cfg  Config
	http *http.Client
}

func newClient(cfg Config) *client {
	return &client{cfg: cfg, http: &http.Client{Timeout: 15 * time.Second}}
}

func (c *client) call(ctx context.Context, svc, method string, in, out any, tok string) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	u := strings.TrimSuffix(c.cfg.APIURL, "/") + "/twirp/livekit." + svc + "/" + method
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("meetings: the meetings server did not answer: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 != 2 {
		var te struct{ Code, Msg string }
		_ = json.Unmarshal(raw, &te)
		if te.Code == "" {
			te.Code, te.Msg = fmt.Sprint(resp.StatusCode), strings.TrimSpace(string(raw[:min(len(raw), 200)]))
		}
		return fmt.Errorf("meetings: %s %s: %s %s", svc, method, te.Code, te.Msg)
	}
	if out != nil {
		return json.Unmarshal(raw, out)
	}
	return nil
}

// startRecording records a room as one file in the server's storage and returns the egress id.
func (c *client) startRecording(ctx context.Context, room, file string, now time.Time) (string, error) {
	tok, err := c.cfg.adminToken(now, true, false)
	if err != nil {
		return "", err
	}
	var out struct {
		EgressID string `json:"egressId"`
	}
	err = c.call(ctx, "Egress", "StartRoomCompositeEgress", map[string]any{
		"roomName": room, "layout": "speaker",
		"fileOutputs": []map[string]any{{"fileType": "MP4", "filepath": file}},
	}, &out, tok)
	if err != nil {
		if strings.Contains(err.Error(), "unavailable") || strings.Contains(err.Error(), "not_found") {
			return "", ErrNoRecorder
		}
		return "", err
	}
	return out.EgressID, nil
}

func (c *client) stopRecording(ctx context.Context, egressID string, now time.Time) error {
	tok, err := c.cfg.adminToken(now, true, false)
	if err != nil {
		return err
	}
	return c.call(ctx, "Egress", "StopEgress", map[string]any{"egressId": egressID}, nil, tok)
}

// dialInRule sends a phone caller who keys the PIN into the room.
func (c *client) dialInRule(ctx context.Context, room, pin string, now time.Time) error {
	tok, err := c.cfg.adminToken(now, false, true)
	if err != nil {
		return err
	}
	return c.call(ctx, "SIP", "CreateSIPDispatchRule", map[string]any{
		"name": room,
		"rule": map[string]any{"dispatchRuleDirect": map[string]any{"roomName": room, "pin": pin}},
	}, nil, tok)
}

func (c *client) deleteRoom(ctx context.Context, room string, now time.Time) error {
	// Deleting a room needs room admin on that room, so the token is made for it.
	tok, err := c.cfg.sign(claims{Iss: c.cfg.APIKey, Nbf: now.Add(-10 * time.Second).Unix(), Exp: now.Add(time.Minute).Unix(), Video: &video{Room: room, RoomCreate: true, RoomAdmin: true}})
	if err != nil {
		return err
	}
	return c.call(ctx, "RoomService", "DeleteRoom", map[string]any{"room": room}, nil, tok)
}

// participantCount is how many people (and phone callers) are in a room right now. A room the server does not have counts as empty.
func (c *client) participantCount(ctx context.Context, room string, now time.Time) (int, error) {
	tok, err := c.cfg.sign(claims{Iss: c.cfg.APIKey, Nbf: now.Add(-10 * time.Second).Unix(), Exp: now.Add(time.Minute).Unix(), Video: &video{Room: room, RoomAdmin: true}})
	if err != nil {
		return 0, err
	}
	var out struct {
		Participants []json.RawMessage `json:"participants"`
	}
	if err := c.call(ctx, "RoomService", "ListParticipants", map[string]any{"room": room}, &out, tok); err != nil {
		if strings.Contains(err.Error(), "not_found") {
			return 0, nil
		}
		return 0, err
	}
	return len(out.Participants), nil
}
