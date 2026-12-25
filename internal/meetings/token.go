// Package meetings is Hearth's video meetings on the company's own LiveKit server (the Video meetings Store app). Hearth never
// carries media: it keeps who started what, and signs the short tokens that let a person's browser join a room. A token is an HS256
// JWT signed with the server's API secret, valid for minutes, naming one room and one person.
package meetings

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Config is where the LiveKit server is and the key pair that signs for it. All of it comes from the install's environment.
type Config struct {
	// URL is the address a browser connects to (wss://...).
	URL string
	// APIURL is the address Hearth calls the server's API on (http://livekit.ns.svc:7880).
	APIURL string
	// APIKey and APISecret are the key pair. The secret is 32 characters or more.
	APIKey, APISecret string
	// DialIn is the phone number people call to join by phone, shown on the meeting. Empty when dial-in is not set up.
	DialIn string
}

// On reports whether meetings are set up.
func (c Config) On() bool {
	return c.URL != "" && c.APIURL != "" && c.APIKey != "" && len(c.APISecret) >= 32
}

// video is LiveKit's "video" grant.
type video struct {
	Room           string `json:"room,omitempty"`
	RoomJoin       bool   `json:"roomJoin,omitempty"`
	CanPublish     *bool  `json:"canPublish,omitempty"`
	CanSubscribe   *bool  `json:"canSubscribe,omitempty"`
	CanPublishData *bool  `json:"canPublishData,omitempty"`
	RoomAdmin      bool   `json:"roomAdmin,omitempty"`
	RoomRecord     bool   `json:"roomRecord,omitempty"`
	RoomCreate     bool   `json:"roomCreate,omitempty"`
}

type claims struct {
	Iss  string `json:"iss"`
	Sub  string `json:"sub,omitempty"`
	Name string `json:"name,omitempty"`
	// Metadata rides on the participant; Hearth puts the real name there when the tile shows a nickname.
	Metadata string `json:"metadata,omitempty"`
	Nbf      int64  `json:"nbf"`
	Exp      int64  `json:"exp"`
	Jti      string `json:"jti,omitempty"`
	Video    *video `json:"video,omitempty"`
	SIP      *sip   `json:"sip,omitempty"`
}

type sip struct {
	Admin bool `json:"admin,omitempty"`
	Call  bool `json:"call,omitempty"`
}

func ptr(b bool) *bool { return &b }

var b64 = base64.RawURLEncoding

func (c Config) sign(cl claims) (string, error) {
	if !c.On() {
		return "", ErrOff
	}
	h, _ := json.Marshal(map[string]string{"alg": "HS256", "typ": "JWT"})
	p, err := json.Marshal(cl)
	if err != nil {
		return "", err
	}
	in := b64.EncodeToString(h) + "." + b64.EncodeToString(p)
	m := hmac.New(sha256.New, []byte(c.APISecret))
	m.Write([]byte(in))
	return in + "." + b64.EncodeToString(m.Sum(nil)), nil
}

// JoinToken lets one person into one room. The identity is their principal id, so a second tab replaces the first rather than
// showing them twice. The host may also remove people and mute them.
func (c Config) JoinToken(room, identity, name string, host bool, now time.Time, ttl time.Duration) (string, error) {
	return c.JoinTokenReal(room, identity, name, "", host, now, ttl)
}

// JoinTokenReal is JoinToken for somebody who goes by a nickname: name is what the tiles show, real is the person's own name, which
// the tile shows on hover.
func (c Config) JoinTokenReal(room, identity, name, real string, host bool, now time.Time, ttl time.Duration) (string, error) {
	meta := ""
	if real != "" && real != name {
		b, _ := json.Marshal(map[string]string{"realName": real})
		meta = string(b)
	}
	if room == "" || identity == "" {
		return "", errors.New("meetings: a token needs a room and a person")
	}
	return c.sign(claims{
		Iss: c.APIKey, Sub: identity, Name: name, Metadata: meta, Jti: identity,
		Nbf: now.Add(-10 * time.Second).Unix(), Exp: now.Add(ttl).Unix(),
		Video: &video{Room: room, RoomJoin: true, CanPublish: ptr(true), CanSubscribe: ptr(true), CanPublishData: ptr(true), RoomAdmin: host},
	})
}

// adminToken is what Hearth itself presents to the server's API: to record a room, or to make a dial-in rule.
func (c Config) adminToken(now time.Time, record, sipAdmin bool) (string, error) {
	cl := claims{Iss: c.APIKey, Nbf: now.Add(-10 * time.Second).Unix(), Exp: now.Add(time.Minute).Unix()}
	if record {
		cl.Video = &video{RoomRecord: true, RoomCreate: true}
	}
	if sipAdmin {
		cl.SIP = &sip{Admin: true}
	}
	return c.sign(cl)
}

// Verify checks a token this config signed and returns its claims as a map; the tests use it, and so can anything that needs to
// know a token is ours.
func (c Config) Verify(tok string, now time.Time) (map[string]any, error) {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return nil, errors.New("meetings: not a token")
	}
	m := hmac.New(sha256.New, []byte(c.APISecret))
	m.Write([]byte(parts[0] + "." + parts[1]))
	want := m.Sum(nil)
	got, err := b64.DecodeString(parts[2])
	if err != nil || !hmac.Equal(got, want) {
		return nil, errors.New("meetings: the signature is wrong")
	}
	raw, err := b64.DecodeString(parts[1])
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	if exp, _ := out["exp"].(float64); int64(exp) < now.Unix() {
		return nil, errors.New("meetings: the token has expired")
	}
	return out, nil
}
