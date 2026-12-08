package auth

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/wet-hands/libretroopers-server/internal/admin"
	"github.com/wet-hands/libretroopers-server/internal/players"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

// AI tokens let a GM's AI assistant reach the galaxy's MCP endpoint. A
// token acts for the GM who made it, only while they are an active,
// unbanned GM, and only within its scope. They are separate from
// sessions: a session token doesn't work on the MCP endpoint, and an AI
// token works nowhere else.

// AI token scopes. Only reading exists so far.
const ScopeRead = "read"

// AI token limits.
const (
	// AITokenPrefix starts every AI token, so one pasted in the wrong
	// place is easy to recognize.
	AITokenPrefix     = "ltai_"
	MaxAITokenName    = 64
	MaxAITokensPerGM  = 20
	MaxAITokenExpiry  = 365 * 24 * time.Hour
	aiTokenTouchEvery = time.Minute
)

// AIToken is an AI token as GMs see it; the secret is shown only once,
// when it is made.
type AIToken struct {
	ID         string
	PlayerID   string
	Name       string
	Scope      string
	CreatedAt  time.Time
	ExpiresAt  sql.NullTime
	LastUsedAt sql.NullTime
}

func aiToken(t db.AiToken) AIToken {
	return AIToken{
		ID: t.ID, PlayerID: t.PlayerID, Name: t.Name, Scope: t.Scope,
		CreatedAt: t.CreatedAt, ExpiresAt: t.ExpiresAt, LastUsedAt: t.LastUsedAt,
	}
}

// cleanTokenName trims a token's name and checks it.
func cleanTokenName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxAITokenName {
		return "", fail(http.StatusBadRequest, "invalid_request", "a token's name must be 1 to %d characters", MaxAITokenName)
	}
	for _, r := range name {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return "", fail(http.StatusBadRequest, "invalid_request", "a token's name can't contain control characters")
		}
	}
	return name, nil
}

// CreateAIToken makes a read-only AI token for the GM p, valid for
// expires (0 for until revoked). It returns the secret, which is not
// stored and can't be shown again.
func (s *Service) CreateAIToken(ctx context.Context, p Principal, name string, expires time.Duration) (string, AIToken, error) {
	if !p.IsGM() {
		return "", AIToken{}, fail(http.StatusForbidden, "forbidden", "only GMs can make AI tokens")
	}
	if p.PlayerID == players.ConsoleID {
		return "", AIToken{}, fail(http.StatusForbidden, "own_account_required", "an AI token acts for a GM's own account; log in as yourself to make one")
	}
	name, err := cleanTokenName(name)
	if err != nil {
		return "", AIToken{}, err
	}
	if expires < 0 || expires > MaxAITokenExpiry {
		return "", AIToken{}, fail(http.StatusBadRequest, "invalid_request", "an AI token can last at most %d days", int(MaxAITokenExpiry.Hours()/24))
	}
	id, err := randomToken(9)
	if err != nil {
		return "", AIToken{}, err
	}
	secret, err := randomToken(32)
	if err != nil {
		return "", AIToken{}, err
	}
	secret = AITokenPrefix + secret
	now := s.now()
	t := AIToken{ID: id, PlayerID: p.PlayerID, Name: name, Scope: ScopeRead, CreatedAt: now}
	if expires > 0 {
		t.ExpiresAt = sql.NullTime{Time: now.Add(expires), Valid: true}
	}
	err = s.store.InTx(ctx, func(q *db.Queries) error {
		n, err := q.CountPlayerAITokens(ctx, p.PlayerID)
		if err != nil {
			return err
		}
		if n >= MaxAITokensPerGM {
			return fail(http.StatusConflict, "too_many_tokens", "a GM can have at most %d AI tokens; revoke one first", MaxAITokensPerGM)
		}
		if err := q.CreateAIToken(ctx, db.CreateAITokenParams{
			ID: id, PlayerID: p.PlayerID, Name: name, Scope: t.Scope,
			TokenHash: hashToken(secret), CreatedAt: now, ExpiresAt: t.ExpiresAt,
		}); err != nil {
			return err
		}
		details := map[string]any{"token": id, "name": name, "scope": t.Scope}
		if t.ExpiresAt.Valid {
			details["expires_at"] = t.ExpiresAt.Time.Format(time.RFC3339)
		}
		return admin.Audit(ctx, q, p.PlayerID, "ai_token.create", details)
	})
	if err != nil {
		return "", AIToken{}, err
	}
	return secret, t, nil
}

// ListAITokens returns every GM's AI tokens, newest first, so any GM can
// revoke one that leaked.
func (s *Service) ListAITokens(ctx context.Context) ([]AIToken, error) {
	list, err := s.store.ListAITokens(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]AIToken, len(list))
	for i, t := range list {
		out[i] = aiToken(t)
	}
	return out, nil
}

// ErrUnknownAIToken means no AI token has the given ID.
var ErrUnknownAIToken = errors.New("unknown AI token")

// RevokeAIToken deletes an AI token. Any GM can revoke any GM's token.
func (s *Service) RevokeAIToken(ctx context.Context, actor, id string) error {
	return s.store.InTx(ctx, func(q *db.Queries) error {
		t, err := q.DeleteAIToken(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrUnknownAIToken
		}
		if err != nil {
			return err
		}
		return admin.Audit(ctx, q, actor, "ai_token.revoke", map[string]any{"token": t.ID, "name": t.Name, "owner": t.PlayerID})
	})
}

// AuthenticateAIToken resolves an AI token to the GM it acts for. It
// fails if the token is unknown, expired or revoked, or if its owner is
// no longer an active, unbanned GM.
func (s *Service) AuthenticateAIToken(ctx context.Context, secret string) (Principal, AIToken, error) {
	unauthorized := fail(http.StatusUnauthorized, "unauthorized", "missing, invalid, expired or revoked AI token")
	if !strings.HasPrefix(secret, AITokenPrefix) {
		return Principal{}, AIToken{}, unauthorized
	}
	now := s.now()
	row, err := s.store.GetAIToken(ctx, db.GetAITokenParams{TokenHash: hashToken(secret), Now: sql.NullTime{Time: now, Valid: true}})
	if errors.Is(err, sql.ErrNoRows) {
		return Principal{}, AIToken{}, unauthorized
	}
	if err != nil {
		return Principal{}, AIToken{}, err
	}
	p, err := s.store.GetPlayer(ctx, row.PlayerID)
	if err != nil {
		return Principal{}, AIToken{}, err
	}
	if p.Status != players.StatusActive || p.Role != players.RoleGM {
		return Principal{}, AIToken{}, fail(http.StatusForbidden, "forbidden", "this AI token's owner is no longer a GM")
	}
	if err := s.checkBan(ctx, s.store.Queries, now, p.ID); err != nil {
		return Principal{}, AIToken{}, err
	}
	// Record use at most once a minute, so a busy assistant doesn't
	// write on every call.
	if !row.LastUsedAt.Valid || now.Sub(row.LastUsedAt.Time) >= aiTokenTouchEvery {
		if err := s.store.TouchAIToken(ctx, db.TouchAITokenParams{LastUsedAt: sql.NullTime{Time: now, Valid: true}, ID: row.ID}); err != nil {
			return Principal{}, AIToken{}, err
		}
		row.LastUsedAt = sql.NullTime{Time: now, Valid: true}
	}
	return Principal{PlayerID: p.ID, Role: p.Role}, aiToken(row), nil
}
