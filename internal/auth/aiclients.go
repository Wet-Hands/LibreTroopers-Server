package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/admin"
	"github.com/wet-hands/libretroopers-server/internal/players"
	"github.com/wet-hands/libretroopers-server/internal/roles"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

// A player can also connect an AI assistant by signing in through it,
// with OAuth 2.1 as the Model Context Protocol uses it: the assistant
// registers itself (RFC 7591), sends the player to the galaxy's website
// to sign in and approve it, and swaps the code it gets back (with PKCE)
// for an access token and a refresh token. The galaxy is both the
// authorization server and the protected resource, its MCP endpoint.

// AIResourcePath is where the MCP endpoint is served; with the galaxy's
// public URL in front it is the resource assistants ask access to.
const AIResourcePath = "/mcp"

// Lifetimes and limits of assistants that sign in.
const (
	// AIAccessTTL is how long an access token works before the
	// assistant must renew it with its refresh token.
	AIAccessTTL = time.Hour
	// AIRefreshTTL is how long an assistant can go without renewing
	// before the player must sign in through it again.
	AIRefreshTTL = 90 * 24 * time.Hour
	// AICodeTTL is how long an assistant has to swap the code it got
	// when the player approved it.
	AICodeTTL = 5 * time.Minute

	MaxAIClientName   = MaxAITokenName
	MaxAIRedirectURIs = 10
	MaxAIRedirectURI  = 1000
	// MaxAIClients caps registered assistants; those nobody signed in
	// through are deleted after unusedAIClientAge to make room.
	MaxAIClients      = 10000
	AIClientsPerIP    = 20
	AIClientWindow    = time.Hour
	unusedAIClientAge = 24 * time.Hour
)

// AIClient is an assistant that registered itself to sign in.
type AIClient struct {
	ID string
	// Name is what the assistant calls itself. Anyone can register any
	// name, so it is shown with the address sign-ins return to.
	Name         string
	RedirectURIs []string
	CreatedAt    time.Time
}

// aiCode is an approval waiting for the assistant to swap it.
type aiCode struct {
	clientID    string
	playerID    string
	redirectURI string
	challenge   string
	scopes      []string
}

// ErrUnknownAIClient means no assistant registered with the ID.
var ErrUnknownAIClient = fail(http.StatusBadRequest, "invalid_client", "this AI assistant isn't registered with the galaxy; connect it again")

// AIIssuer is the galaxy's identifier as an authorization server: its
// public URL.
func (s *Service) AIIssuer() string { return strings.TrimRight(s.cfg().Galaxy.PublicURL, "/") }

// AIResource is the MCP endpoint's address, which assistants ask access
// to.
func (s *Service) AIResource() string { return s.AIIssuer() + AIResourcePath }

// checkResource accepts an empty resource (RFC 8707 indicator) or one
// naming the MCP endpoint or the galaxy.
func (s *Service) checkResource(resource string) error {
	r := strings.TrimRight(resource, "/")
	if r == "" || r == s.AIResource() || r == s.AIIssuer() {
		return nil
	}
	return fail(http.StatusBadRequest, "invalid_target", "this galaxy only grants access to %s", s.AIResource())
}

// RegisterAIClient registers an assistant that will send players to sign
// in, from the address ip.
func (s *Service) RegisterAIClient(ctx context.Context, ip, name string, redirectURIs []string) (AIClient, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "AI assistant"
	}
	name, err := cleanTokenName(truncateRunes(name, MaxAIClientName))
	if err != nil {
		return AIClient{}, fail(http.StatusBadRequest, "invalid_client_metadata", "client_name can't contain control characters")
	}
	if len(redirectURIs) == 0 || len(redirectURIs) > MaxAIRedirectURIs {
		return AIClient{}, fail(http.StatusBadRequest, "invalid_redirect_uri", "give 1 to %d redirect_uris", MaxAIRedirectURIs)
	}
	for _, u := range redirectURIs {
		if err := checkRedirectURI(u); err != nil {
			return AIClient{}, err
		}
	}
	now := s.now()
	if ok, wait := s.aiClientLimit.allow(now, ip); !ok {
		return AIClient{}, &Error{Status: http.StatusTooManyRequests, Code: "rate_limited", Message: "too many assistants registered from this address; try again later", RetryAfter: wait}
	}
	id, err := randomToken(18)
	if err != nil {
		return AIClient{}, err
	}
	uris, err := json.Marshal(redirectURIs)
	if err != nil {
		return AIClient{}, err
	}
	c := AIClient{ID: id, Name: name, RedirectURIs: redirectURIs, CreatedAt: now}
	err = s.store.InTx(ctx, func(q *db.Queries) error {
		n, err := q.CountAIClients(ctx)
		if err != nil {
			return err
		}
		if n >= MaxAIClients {
			if _, err := q.DeleteUnusedAIClients(ctx, now.Add(-unusedAIClientAge)); err != nil {
				return err
			}
			if n, err = q.CountAIClients(ctx); err != nil {
				return err
			}
			if n >= MaxAIClients {
				return errBusy
			}
		}
		return q.CreateAIClient(ctx, db.CreateAIClientParams{ID: id, Name: name, RedirectUris: string(uris), CreatedAt: now})
	})
	if err != nil {
		return AIClient{}, err
	}
	return c, nil
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return strings.TrimSpace(string(r[:n]))
	}
	return s
}

// checkRedirectURI accepts an https address, an http one on this
// computer (RFC 8252 loopback, for assistants that run there), or an
// app's own scheme.
func checkRedirectURI(raw string) error {
	bad := func(why string) error {
		return fail(http.StatusBadRequest, "invalid_redirect_uri", "redirect URI %q %s", truncateRunes(raw, 100), why)
	}
	if len(raw) > MaxAIRedirectURI {
		return bad("is too long")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || !u.IsAbs() {
		return bad("isn't an absolute URI")
	}
	if u.Fragment != "" || strings.Contains(raw, "#") {
		return bad("can't have a fragment")
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		if u.Host == "" {
			return bad("has no host")
		}
	case "http":
		if !isLoopback(u.Hostname()) {
			return bad("must use https, unless it is on this computer (localhost)")
		}
	case "javascript", "data", "file", "vbscript", "about", "blob", "ftp", "ws", "wss":
		return bad("uses a scheme that can't receive a sign-in")
	}
	return nil
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// redirectAllowed reports whether uri is one c registered. A loopback
// address may use any port (RFC 8252, section 7.3), since an assistant
// on the player's computer listens on whichever is free.
func (c AIClient) redirectAllowed(uri string) bool {
	if slices.Contains(c.RedirectURIs, uri) {
		return true
	}
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "http" || !isLoopback(u.Hostname()) {
		return false
	}
	for _, r := range c.RedirectURIs {
		ru, err := url.Parse(r)
		if err != nil || ru.Scheme != "http" || ru.Hostname() != u.Hostname() {
			continue
		}
		if ru.Path == u.Path && ru.RawQuery == u.RawQuery {
			return true
		}
	}
	return false
}

// AIClient returns a registered assistant, checking that redirectURI is
// one it may return to. Until both are known good, a sign-in can't
// return to the assistant, even with an error.
func (s *Service) AIClient(ctx context.Context, clientID, redirectURI string) (AIClient, error) {
	row, err := s.store.GetAIClient(ctx, clientID)
	if errors.Is(err, sql.ErrNoRows) {
		return AIClient{}, ErrUnknownAIClient
	}
	if err != nil {
		return AIClient{}, err
	}
	c := AIClient{ID: row.ID, Name: row.Name, CreatedAt: row.CreatedAt}
	if err := json.Unmarshal([]byte(row.RedirectUris), &c.RedirectURIs); err != nil {
		return AIClient{}, err
	}
	if !c.redirectAllowed(redirectURI) {
		return AIClient{}, fail(http.StatusBadRequest, "invalid_redirect_uri", "this AI assistant didn't register that redirect URI")
	}
	return c, nil
}

// AIApproval is a player's yes to an assistant's sign-in request.
type AIApproval struct {
	ClientID            string
	RedirectURI         string
	CodeChallenge       string
	CodeChallengeMethod string
	// Scope is what the assistant asked for; Scopes what the player
	// chose to allow (see RequestedAIScopes). The player's choice wins;
	// without one, the assistant gets what it asked for that the roles
	// allow, or if none of that, reading what they allow.
	Scope    string
	Scopes   []string
	Resource string
}

// RequestedAIScopes picks out of an assistant's scope parameter the AI
// areas it asked for. Assistants ask for other things too, such as
// offline_access for a refresh token, which needs no grant, or "read"
// from before there were areas; none of them names an area.
func RequestedAIScopes(scope string) []string {
	var out []string
	for _, s := range strings.Fields(scope) {
		if slices.Contains(roles.AllAIScopes(), s) {
			out = append(out, s)
		}
	}
	return out
}

// ApproveAIClient records that p lets an assistant act for them, and
// returns the code to send back to the assistant.
func (s *Service) ApproveAIClient(ctx context.Context, p Principal, a AIApproval) (string, error) {
	if p.PlayerID == players.ConsoleID {
		return "", errOwnAccount
	}
	if _, err := s.AIClient(ctx, a.ClientID, a.RedirectURI); err != nil {
		return "", err
	}
	if a.CodeChallengeMethod != "S256" || !validChallenge(a.CodeChallenge) {
		return "", fail(http.StatusBadRequest, "invalid_request", "the assistant must use PKCE with S256")
	}
	if err := s.checkResource(a.Resource); err != nil {
		return "", err
	}
	if err := s.allowFlow(accountClient(p)); err != nil {
		return "", err
	}
	access, err := roles.Load(ctx, s.store.Queries, p.PlayerID, s.now())
	if err != nil {
		return "", err
	}
	asked := a.Scopes
	if asked == nil {
		// Without the player's choice, what the assistant asked for that
		// the roles allow. Assistants often ask for every scope there is.
		allowed := access.AIScopes()
		asked = slices.DeleteFunc(RequestedAIScopes(a.Scope), func(s string) bool { return !slices.Contains(allowed, s) })
	}
	scopes, err := chooseAIScopes(access, asked)
	if err != nil {
		return "", err
	}
	// Refuse here, where the player sees why, rather than when the
	// assistant swaps the code.
	if err := checkAITokenCount(ctx, s.store.Queries, p.PlayerID, a.ClientID); err != nil {
		return "", err
	}
	code, _, err := s.aiCodes.put(s.now(), aiCode{
		clientID: a.ClientID, playerID: p.PlayerID, redirectURI: a.RedirectURI,
		challenge: a.CodeChallenge, scopes: scopes,
	})
	return code, err
}

// AIGrant is what an assistant gets for a code or a refresh token.
type AIGrant struct {
	AccessToken  string
	RefreshToken string
	ExpiresIn    time.Duration
	// Scope is the areas allowed, space-separated, as OAuth sends them.
	Scope string
}

// errBadGrant is the token endpoint's answer to a code or refresh token
// that is unknown, used, expired, or not the client's.
var errBadGrant = fail(http.StatusBadRequest, "invalid_grant", "the code or refresh token is invalid, expired or already used; sign in again")

// newAIGrant makes a fresh access and refresh token pair.
func newAIGrant(now time.Time, scope string) (g AIGrant, access, refresh []byte, err error) {
	a, err := randomToken(32)
	if err != nil {
		return AIGrant{}, nil, nil, err
	}
	r, err := randomToken(32)
	if err != nil {
		return AIGrant{}, nil, nil, err
	}
	g = AIGrant{AccessToken: AITokenPrefix + a, RefreshToken: AITokenPrefix + "r_" + r, ExpiresIn: AIAccessTTL, Scope: scope}
	return g, hashToken(g.AccessToken), hashToken(g.RefreshToken), nil
}

// ExchangeAICode swaps an approval's code for tokens. It replaces any
// earlier sign-in of the same player through the same assistant.
func (s *Service) ExchangeAICode(ctx context.Context, clientID, code, redirectURI, verifier, resource string) (AIGrant, error) {
	now := s.now()
	c, ok := s.aiCodes.take(now, code)
	if !ok || c.clientID != clientID || c.redirectURI != redirectURI || !verifierMatches(verifier, c.challenge) {
		return AIGrant{}, errBadGrant
	}
	if err := s.checkResource(resource); err != nil {
		return AIGrant{}, err
	}
	if _, err := s.aiOwnerAccess(ctx, now, c.playerID); err != nil {
		return AIGrant{}, errBadGrant
	}
	client, err := s.store.GetAIClient(ctx, clientID)
	if errors.Is(err, sql.ErrNoRows) {
		return AIGrant{}, ErrUnknownAIClient
	}
	if err != nil {
		return AIGrant{}, err
	}
	g, access, refresh, err := newAIGrant(now, strings.Join(c.scopes, " "))
	if err != nil {
		return AIGrant{}, err
	}
	id, err := randomToken(9)
	if err != nil {
		return AIGrant{}, err
	}
	err = s.store.InTx(ctx, func(q *db.Queries) error {
		cid := sql.NullString{String: clientID, Valid: true}
		if err := q.DeletePlayerClientAITokens(ctx, db.DeletePlayerClientAITokensParams{PlayerID: c.playerID, ClientID: cid}); err != nil {
			return err
		}
		if err := checkAITokenCount(ctx, q, c.playerID, clientID); err != nil {
			return err
		}
		if err := q.CreateAIToken(ctx, db.CreateAITokenParams{
			ID: id, PlayerID: c.playerID, Name: client.Name, Scope: strings.Join(c.scopes, " "),
			TokenHash: access, CreatedAt: now, ExpiresAt: sql.NullTime{Time: now.Add(AIAccessTTL), Valid: true},
			ClientID: cid, RefreshHash: refresh, RefreshExpiresAt: sql.NullTime{Time: now.Add(AIRefreshTTL), Valid: true},
		}); err != nil {
			return err
		}
		return admin.Audit(ctx, q, c.playerID, "ai_token.create", map[string]any{
			"token": id, "name": client.Name, "scopes": c.scopes, "client": clientID, "signed_in": true,
		})
	})
	if err != nil {
		return AIGrant{}, err
	}
	return g, nil
}

// RefreshAIToken swaps a refresh token for a new pair; the old pair
// stops working.
func (s *Service) RefreshAIToken(ctx context.Context, clientID, refreshToken, resource string) (AIGrant, error) {
	now := s.now()
	if err := s.checkResource(resource); err != nil {
		return AIGrant{}, err
	}
	old := hashToken(refreshToken)
	row, err := s.store.GetAITokenByRefresh(ctx, db.GetAITokenByRefreshParams{RefreshHash: old, Now: sql.NullTime{Time: now, Valid: true}})
	if errors.Is(err, sql.ErrNoRows) {
		return AIGrant{}, errBadGrant
	}
	if err != nil {
		return AIGrant{}, err
	}
	if row.ClientID.String != clientID {
		return AIGrant{}, errBadGrant
	}
	// The owner may have been banned or deactivated since.
	if _, err := s.aiOwnerAccess(ctx, now, row.PlayerID); err != nil {
		return AIGrant{}, errBadGrant
	}
	g, access, refresh, err := newAIGrant(now, row.Scope)
	if err != nil {
		return AIGrant{}, err
	}
	n, err := s.store.RenewAIToken(ctx, db.RenewAITokenParams{
		TokenHash: access, ExpiresAt: sql.NullTime{Time: now.Add(AIAccessTTL), Valid: true},
		RefreshHash: refresh, RefreshExpiresAt: sql.NullTime{Time: now.Add(AIRefreshTTL), Valid: true},
		ID: row.ID, OldRefreshHash: old,
	})
	if err != nil {
		return AIGrant{}, err
	}
	if n == 0 {
		return AIGrant{}, errBadGrant // used by a request that got there first
	}
	return g, nil
}

// pruneAI deletes AI tokens that can't be used or renewed any more, and
// registered assistants nobody signs in through.
func (s *Service) pruneAI(ctx context.Context) (tokens, clients int64, err error) {
	now := s.now()
	if tokens, err = s.store.DeleteExpiredAITokens(ctx, sql.NullTime{Time: now, Valid: true}); err != nil {
		return 0, 0, err
	}
	clients, err = s.store.DeleteUnusedAIClients(ctx, now.Add(-unusedAIClientAge))
	return tokens, clients, err
}
