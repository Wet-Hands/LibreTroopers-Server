package auth

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/wet-hands/libretroopers-server/internal/admin"
	"github.com/wet-hands/libretroopers-server/internal/players"
	"github.com/wet-hands/libretroopers-server/internal/roles"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

// AI tokens let a player's AI assistant reach the galaxy's MCP endpoint.
// A token acts for the account that made it, with that account's
// permissions as they are at each use, only while it is active and
// unbanned, and only within the areas it was allowed (its scopes) and
// the owner's roles allow assistants now. A player makes one by
// hand, or an assistant gets one when the player signs in through it
// (see aiclients.go). They are separate from sessions: a session token
// doesn't work on the MCP endpoint, and an AI token works nowhere else.

// AI token limits.
const (
	// AITokenPrefix starts every AI token, so one pasted in the wrong
	// place is easy to recognize.
	AITokenPrefix         = "ltai_"
	MaxAITokenName        = 64
	MaxAITokensPerAccount = 20
	MaxAITokenExpiry      = 365 * 24 * time.Hour
	aiTokenTouchEvery     = time.Minute
)

// AIToken is an AI token as players see it; the secret is shown only
// once, when it is made.
type AIToken struct {
	ID       string
	PlayerID string
	// Name is the player's name for a token made by hand, or the
	// assistant's own for one it got by signing in.
	Name string
	// Scopes are the areas the token may read or write, such as
	// "news:write" (see roles.AIScope), in area order.
	Scopes []string
	// ClientID is the assistant that signed in, or "" for a token made
	// by hand.
	ClientID  string
	CreatedAt time.Time
	// ExpiresAt is when the token stops working: for a sign-in, when
	// its refresh token runs out unless the assistant renews it first.
	ExpiresAt  sql.NullTime
	LastUsedAt sql.NullTime
}

func aiToken(t db.AiToken) AIToken {
	out := AIToken{
		ID: t.ID, PlayerID: t.PlayerID, Name: t.Name, Scopes: strings.Fields(t.Scope),
		CreatedAt: t.CreatedAt, ExpiresAt: t.ExpiresAt, LastUsedAt: t.LastUsedAt,
	}
	if t.ClientID.Valid {
		out.ClientID = t.ClientID.String
		out.ExpiresAt = t.RefreshExpiresAt
	}
	return out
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

// errOwnAccount refuses the server console an AI token.
var errOwnAccount = fail(http.StatusForbidden, "own_account_required", "an AI assistant acts for your own account; sign in as yourself to connect one")

// errNoAI refuses a player whose roles let no assistant read anything.
var errNoAI = fail(http.StatusForbidden, "forbidden", "your roles don't let you connect AI assistants")

// chooseAIScopes checks the areas a player lets an assistant use against
// what their roles allow, and returns them in area order. None means
// reading everything the roles allow.
func chooseAIScopes(access roles.Access, scopes []string) ([]string, error) {
	allowed := access.AIScopes()
	if len(allowed) == 0 {
		return nil, errNoAI
	}
	if len(scopes) == 0 {
		reads := slices.DeleteFunc(slices.Clone(allowed), func(s string) bool { return !slices.Contains(roles.AIReadScopes(), s) })
		if len(reads) == 0 {
			return allowed, nil // only areas with no reading of their own
		}
		return reads, nil
	}
	out, bad := roles.NormalizeAIScopes(scopes)
	if bad != "" {
		return nil, fail(http.StatusBadRequest, "invalid_scope", "there is no AI area and mode %q", bad)
	}
	for _, sc := range out {
		if !slices.Contains(allowed, sc) {
			area, mode, _ := strings.Cut(sc, ":")
			ar, _ := roles.FindAIArea(area)
			return nil, fail(http.StatusForbidden, "forbidden", "your roles don't let assistants %s %s", mode, strings.ToLower(ar.Label))
		}
	}
	return out, nil
}

// CreateAIToken makes an AI token for p that may use the areas in
// scopes (none for reading all p's roles allow), valid for expires (0
// for until revoked). It returns the secret, which is not stored and
// can't be shown again.
func (s *Service) CreateAIToken(ctx context.Context, p Principal, name string, scopes []string, expires time.Duration) (string, AIToken, error) {
	if p.PlayerID == players.ConsoleID {
		return "", AIToken{}, errOwnAccount
	}
	name, err := cleanTokenName(name)
	if err != nil {
		return "", AIToken{}, err
	}
	access, err := roles.Load(ctx, s.store.Queries, p.PlayerID, s.now())
	if err != nil {
		return "", AIToken{}, err
	}
	scopes, err = chooseAIScopes(access, scopes)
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
	t := AIToken{ID: id, PlayerID: p.PlayerID, Name: name, Scopes: scopes, CreatedAt: now}
	if expires > 0 {
		t.ExpiresAt = sql.NullTime{Time: now.Add(expires), Valid: true}
	}
	err = s.store.InTx(ctx, func(q *db.Queries) error {
		if err := checkAITokenCount(ctx, q, p.PlayerID, ""); err != nil {
			return err
		}
		if err := q.CreateAIToken(ctx, db.CreateAITokenParams{
			ID: id, PlayerID: p.PlayerID, Name: name, Scope: strings.Join(scopes, " "),
			TokenHash: hashToken(secret), CreatedAt: now, ExpiresAt: t.ExpiresAt,
		}); err != nil {
			return err
		}
		details := map[string]any{"token": id, "name": name, "scopes": scopes}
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

// checkAITokenCount fails if the player has as many AI tokens as they
// may, not counting those of exceptClient, which are about to be
// replaced.
func checkAITokenCount(ctx context.Context, q *db.Queries, playerID, exceptClient string) error {
	n, err := q.CountPlayerAITokens(ctx, db.CountPlayerAITokensParams{
		PlayerID: playerID, ExceptClient: sql.NullString{String: exceptClient, Valid: exceptClient != ""},
	})
	if err != nil {
		return err
	}
	if n >= MaxAITokensPerAccount {
		return fail(http.StatusConflict, "too_many_tokens", "you can have at most %d AI assistants and tokens; remove one first", MaxAITokensPerAccount)
	}
	return nil
}

// PlayerAITokens returns a player's AI tokens, newest first.
func (s *Service) PlayerAITokens(ctx context.Context, playerID string) ([]AIToken, error) {
	list, err := s.store.ListPlayerAITokens(ctx, playerID)
	if err != nil {
		return nil, err
	}
	out := make([]AIToken, len(list))
	for i, t := range list {
		out[i] = aiToken(t)
	}
	return out, nil
}

// AllAITokens returns every account's AI tokens, newest first, so a GM
// with ManageAI can revoke a leaked one.
func (s *Service) AllAITokens(ctx context.Context) ([]AIToken, error) {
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

// RevokeAIToken deletes an AI token: p's own, or with ManageAI
// anyone's.
func (s *Service) RevokeAIToken(ctx context.Context, p Principal, access roles.Access, id string) error {
	return s.store.InTx(ctx, func(q *db.Queries) error {
		t, err := q.GetAITokenByID(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrUnknownAIToken
		}
		if err != nil {
			return err
		}
		if t.PlayerID != p.PlayerID && !access.Has(roles.ManageAI) {
			// Others' tokens aren't listed to them either.
			return ErrUnknownAIToken
		}
		t, err = q.DeleteAIToken(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrUnknownAIToken
		}
		if err != nil {
			return err
		}
		return admin.Audit(ctx, q, p.PlayerID, "ai_token.revoke", map[string]any{"token": t.ID, "name": t.Name, "owner": t.PlayerID})
	})
}

// AICaller is who an AI token acts for.
type AICaller struct {
	Principal
	Token AIToken
	// Access is the account's permissions now. A tool needs both the
	// token's scope and Access.AI for its area.
	Access roles.Access
	// Expires is when this secret stops working: for a sign-in, when
	// the assistant must renew it, which is sooner than Token.ExpiresAt.
	Expires sql.NullTime
}

// AuthenticateAIToken resolves an AI token to the account it acts for.
// It fails if the token is unknown, expired or revoked, or if its owner
// is no longer active and unbanned, or their roles no longer let
// assistants read anything.
func (s *Service) AuthenticateAIToken(ctx context.Context, secret string) (AICaller, error) {
	unauthorized := fail(http.StatusUnauthorized, "unauthorized", "missing, invalid, expired or revoked AI token")
	if !strings.HasPrefix(secret, AITokenPrefix) {
		return AICaller{}, unauthorized
	}
	now := s.now()
	row, err := s.store.GetAIToken(ctx, db.GetAITokenParams{TokenHash: hashToken(secret), Now: sql.NullTime{Time: now, Valid: true}})
	if errors.Is(err, sql.ErrNoRows) {
		return AICaller{}, unauthorized
	}
	if err != nil {
		return AICaller{}, err
	}
	access, err := s.aiOwnerAccess(ctx, now, row.PlayerID)
	if err != nil {
		return AICaller{}, err
	}
	// Record use at most once a minute, so a busy assistant doesn't
	// write on every call.
	if !row.LastUsedAt.Valid || now.Sub(row.LastUsedAt.Time) >= aiTokenTouchEvery {
		if err := s.store.TouchAIToken(ctx, db.TouchAITokenParams{LastUsedAt: sql.NullTime{Time: now, Valid: true}, ID: row.ID}); err != nil {
			return AICaller{}, err
		}
		row.LastUsedAt = sql.NullTime{Time: now, Valid: true}
	}
	return AICaller{Principal: Principal{PlayerID: row.PlayerID}, Token: aiToken(row), Access: access, Expires: row.ExpiresAt}, nil
}

// aiOwnerAccess returns the permissions of an AI token's owner, or fails
// if the owner is no longer active and unbanned, or may no longer use
// assistants.
func (s *Service) aiOwnerAccess(ctx context.Context, now time.Time, playerID string) (roles.Access, error) {
	p, err := s.store.GetPlayer(ctx, playerID)
	if err != nil {
		return roles.Access{}, err
	}
	if p.Status != players.StatusActive {
		return roles.Access{}, fail(http.StatusUnauthorized, "unauthorized", "this AI token's account isn't active")
	}
	if err := s.checkBan(ctx, s.store.Queries, now, p.ID); err != nil {
		return roles.Access{}, err
	}
	access, err := roles.Load(ctx, s.store.Queries, p.ID, now)
	if err != nil {
		return roles.Access{}, err
	}
	if !access.UsesAI() {
		return roles.Access{}, fail(http.StatusUnauthorized, "unauthorized", "this AI token's account may no longer use AI assistants")
	}
	return access, nil
}
