package channels

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/Embernet-ai/hearth/internal/audit"
)

// MaxNickname is the longest chat nickname, in characters.
const MaxNickname = 40

var (
	// ErrNicknameLong and ErrNicknameBad are the two things wrong with a nickname a person typed.
	ErrNicknameLong = fmt.Errorf("channels: a nickname is at most %d characters", MaxNickname)
	ErrNicknameBad  = errors.New("channels: a nickname is plain text and does not start with @")
	// ErrNicknameForbidden is a person trying to change somebody else's nickname without being an admin.
	ErrNicknameForbidden = errors.New("channels: you can change only your own nickname; an admin changes anyone's")
)

// CleanNickname tidies what was typed: edges trimmed, runs of spaces made one. Empty means "no nickname".
func CleanNickname(in string) (string, error) {
	n := strings.Join(strings.Fields(in), " ")
	if n == "" {
		return "", nil
	}
	if utf8.RuneCountInString(n) > MaxNickname {
		return "", ErrNicknameLong
	}
	if strings.HasPrefix(n, "@") {
		return "", ErrNicknameBad
	}
	for _, r := range n {
		if unicode.IsControl(r) || r == '<' || r == '>' || r == '\u200b' {
			return "", ErrNicknameBad
		}
	}
	return n, nil
}

// SetNickname sets or clears the chat nickname of target. A person changes their own; an admin (the caller says so, from the
// sign-in's claims) changes anyone's, their own included. The change and its audit row are one transaction. It returns the nickname
// as stored ("" when cleared).
func (s *Service) SetNickname(ctx context.Context, orgID, actorID, targetID string, actorIsAdmin bool, nickname string) (string, error) {
	if actorID != targetID && !actorIsAdmin {
		return "", ErrNicknameForbidden
	}
	nick, err := CleanNickname(nickname)
	if err != nil {
		return "", err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("channels: nickname: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	var before *string
	err = tx.QueryRow(ctx, `SELECT nickname FROM principals WHERE id = $1::uuid AND org_id = $2 AND kind = 'user' AND status = 'active' FOR UPDATE`,
		targetID, orgID).Scan(&before)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("channels: nickname: %w", err)
	}
	var val any
	if nick != "" {
		val = nick
	}
	if _, err := tx.Exec(ctx, `UPDATE principals SET nickname = $2, updated_at = now() WHERE id = $1::uuid`, targetID, val); err != nil {
		return "", fmt.Errorf("channels: nickname: %w", err)
	}
	was := ""
	if before != nil {
		was = *before
	}
	if was != nick {
		if err := audit.Record(ctx, tx, audit.Entry{OrgID: orgID, ActorID: actorID, Action: audit.ActionChatNickname,
			EntityType: "principal", EntityID: targetID, Before: map[string]string{"nickname": was}, After: map[string]string{"nickname": nick}}); err != nil {
			return "", err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("channels: nickname: %w", err)
	}
	return nick, nil
}

// PersonNames is what chat shows for a person and what they are really called, for the profile and the hover.
type PersonNames struct{ Real, Nickname, Shown string }

// NamesOf reads the names of one person.
func (s *Service) NamesOf(ctx context.Context, orgID, principalID string) (PersonNames, error) {
	var n PersonNames
	var nick *string
	err := s.db.QueryRow(ctx, `SELECT display_name, nickname, chat_name FROM principals WHERE id = $1::uuid AND org_id = $2`, principalID, orgID).Scan(&n.Real, &nick, &n.Shown)
	if errors.Is(err, pgx.ErrNoRows) {
		return n, ErrNotFound
	}
	if nick != nil {
		n.Nickname = *nick
	}
	return n, err
}
