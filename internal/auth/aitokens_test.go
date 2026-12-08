package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/config"
	"github.com/wet-hands/libretroopers-server/internal/players"
	"github.com/wet-hands/libretroopers-server/internal/roles"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

// player registers a player with no roles.
func (f *fixture) player(name string) Principal {
	f.t.Helper()
	sess, _, err := f.register(newEd25519Key(f.t), name, "")
	if err != nil {
		f.t.Fatal(err)
	}
	return f.principal(sess)
}

// gm registers a player, gives them the Gamemaster role, and returns
// them with their permissions.
func (f *fixture) gm(name string) (Principal, roles.Access) {
	f.t.Helper()
	p := f.player(name)
	if err := roles.GiveGamemaster(context.Background(), f.st.Queries, "test", p.PlayerID, f.now); err != nil {
		f.t.Fatal(err)
	}
	return p, f.access(p.PlayerID)
}

func (f *fixture) access(playerID string) roles.Access {
	f.t.Helper()
	a, err := roles.Load(context.Background(), f.st.Queries, playerID, f.now)
	if err != nil {
		f.t.Fatal(err)
	}
	return a
}

func (f *fixture) ban(playerID string) {
	f.t.Helper()
	if err := f.st.CreateBan(context.Background(), db.CreateBanParams{Subject: playerID, Source: "local", Category: "other", CreatedAt: f.now}); err != nil {
		f.t.Fatal(err)
	}
}

func TestAITokenLifecycle(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, config.RegistrationOpen)
	gm, _ := f.gm("Ada")

	secret, tok, err := f.svc.CreateAIToken(ctx, gm, "  Claude  ", 30*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(secret, AITokenPrefix) || tok.Name != "Claude" || tok.Scope != ScopeRead || !tok.ExpiresAt.Valid || tok.ClientID != "" {
		t.Fatalf("token = %q %+v", secret, tok)
	}

	c, err := f.svc.AuthenticateAIToken(ctx, secret)
	if err != nil {
		t.Fatal(err)
	}
	if c.PlayerID != gm.PlayerID || !c.Access.Admin() || c.Token.ID != tok.ID || !c.Token.LastUsedAt.Valid || !c.Expires.Time.Equal(tok.ExpiresAt.Time) {
		t.Fatalf("authenticated as %+v", c)
	}

	// The secret is not a session, and a session is not an AI token.
	if _, err := f.svc.Authenticate(ctx, secret); err == nil {
		t.Fatal("AI token worked as a session")
	}
	_, err = f.svc.AuthenticateAIToken(ctx, AITokenPrefix+"nope")
	wantCode(t, err, "unauthorized")

	list, err := f.svc.PlayerAITokens(ctx, gm.PlayerID)
	if err != nil || len(list) != 1 || list[0].ID != tok.ID {
		t.Fatalf("list = %+v, %v", list, err)
	}

	if err := f.svc.RevokeAIToken(ctx, gm, roles.Access{}, tok.ID); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.AuthenticateAIToken(ctx, secret)
	wantCode(t, err, "unauthorized")
	if err := f.svc.RevokeAIToken(ctx, gm, roles.Access{}, tok.ID); !errors.Is(err, ErrUnknownAIToken) {
		t.Fatalf("second revoke: %v", err)
	}

	audit, err := f.st.ListAudit(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, a := range audit {
		actions = append(actions, a.Action)
	}
	if !strings.Contains(strings.Join(actions, ","), "ai_token.revoke,ai_token.create") {
		t.Fatalf("audit = %v", actions)
	}
}

func TestAITokenRules(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, config.RegistrationOpen)

	// A player with no roles can connect an assistant; it gets what they
	// could see.
	bram := f.player("Bram")
	secret, _, err := f.svc.CreateAIToken(ctx, bram, "mine", 0)
	if err != nil {
		t.Fatal(err)
	}
	if c, err := f.svc.AuthenticateAIToken(ctx, secret); err != nil || c.Access.Staff() || c.Expires.Valid {
		t.Fatalf("bram's token: %+v, %v", c, err)
	}

	_, _, err = f.svc.CreateAIToken(ctx, Principal{PlayerID: players.ConsoleID}, "console", 0)
	wantCode(t, err, "own_account_required")

	for _, name := range []string{"", "   ", strings.Repeat("x", MaxAITokenName+1), "a\x00b"} {
		_, _, err = f.svc.CreateAIToken(ctx, bram, name, 0)
		wantCode(t, err, "invalid_request")
	}
	_, _, err = f.svc.CreateAIToken(ctx, bram, "long", MaxAITokenExpiry+time.Hour)
	wantCode(t, err, "invalid_request")

	for range MaxAITokensPerAccount - 1 {
		if _, _, err := f.svc.CreateAIToken(ctx, bram, "t", 0); err != nil {
			t.Fatal(err)
		}
	}
	_, _, err = f.svc.CreateAIToken(ctx, bram, "one too many", 0)
	wantCode(t, err, "too_many_tokens")
}

// Players see and revoke only their own tokens; Administrators anyone's.
func TestAITokensOfOthers(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, config.RegistrationOpen)
	gm, gmAccess := f.gm("Ada")
	_, gmTok, err := f.svc.CreateAIToken(ctx, gm, "ada's", 0)
	if err != nil {
		t.Fatal(err)
	}
	bram := f.player("Bram")
	_, bramTok, err := f.svc.CreateAIToken(ctx, bram, "bram's", 0)
	if err != nil {
		t.Fatal(err)
	}

	if list, _ := f.svc.PlayerAITokens(ctx, bram.PlayerID); len(list) != 1 || list[0].ID != bramTok.ID {
		t.Fatalf("bram sees %+v", list)
	}
	if err := f.svc.RevokeAIToken(ctx, bram, f.access(bram.PlayerID), gmTok.ID); !errors.Is(err, ErrUnknownAIToken) {
		t.Fatalf("bram revoked ada's token: %v", err)
	}
	if list, _ := f.svc.AllAITokens(ctx); len(list) != 2 {
		t.Fatalf("all tokens: %d", len(list))
	}
	if err := f.svc.RevokeAIToken(ctx, gm, gmAccess, bramTok.ID); err != nil {
		t.Fatal(err)
	}
}

func TestAITokenStopsWorking(t *testing.T) {
	ctx := context.Background()

	t.Run("expired", func(t *testing.T) {
		f := newFixture(t, config.RegistrationOpen)
		secret, _, err := f.svc.CreateAIToken(ctx, f.player("Ada"), "short", 24*time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		f.now = f.now.Add(25 * time.Hour)
		_, err = f.svc.AuthenticateAIToken(ctx, secret)
		wantCode(t, err, "unauthorized")
	})

	t.Run("roles taken away", func(t *testing.T) {
		f := newFixture(t, config.RegistrationOpen)
		gm, _ := f.gm("Ada")
		secret, _, err := f.svc.CreateAIToken(ctx, gm, "claude", 0)
		if err != nil {
			t.Fatal(err)
		}
		role, err := f.st.GetBuiltinRole(ctx, roles.BuiltinGamemaster)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.st.TakePlayerRole(ctx, db.TakePlayerRoleParams{PlayerID: gm.PlayerID, RoleID: role.ID}); err != nil {
			t.Fatal(err)
		}
		// Still works, with only what a player may do.
		c, err := f.svc.AuthenticateAIToken(ctx, secret)
		if err != nil || c.Access.Staff() {
			t.Fatalf("after losing roles: %+v, %v", c.Access, err)
		}
	})

	t.Run("owner banned", func(t *testing.T) {
		f := newFixture(t, config.RegistrationOpen)
		p := f.player("Ada")
		secret, _, err := f.svc.CreateAIToken(ctx, p, "claude", 0)
		if err != nil {
			t.Fatal(err)
		}
		f.ban(p.PlayerID)
		_, err = f.svc.AuthenticateAIToken(ctx, secret)
		wantCode(t, err, "banned")
	})
}

const testRedirect = "https://claude.ai/api/mcp/auth_callback"

func (f *fixture) aiClient(redirects ...string) AIClient {
	f.t.Helper()
	if len(redirects) == 0 {
		redirects = []string{testRedirect}
	}
	c, err := f.svc.RegisterAIClient(context.Background(), "192.0.2.9", "Claude", redirects)
	if err != nil {
		f.t.Fatal(err)
	}
	return c
}

// approve signs p in through c and returns the code and its verifier.
func (f *fixture) approve(p Principal, c AIClient) (code, verifier string) {
	f.t.Helper()
	verifier, challenge := pkce("v")
	code, err := f.svc.ApproveAIClient(context.Background(), p, AIApproval{
		ClientID: c.ID, RedirectURI: testRedirect, CodeChallenge: challenge, CodeChallengeMethod: "S256",
		Scope: "read", Resource: "http://localhost:8080/mcp",
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return code, verifier
}

func TestAIClientRegistration(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, config.RegistrationOpen)

	c := f.aiClient(testRedirect, "http://127.0.0.1:33418/callback", "cursor://anysphere.cursor-mcp/oauth/callback")
	for uri, ok := range map[string]bool{
		testRedirect:          true,
		testRedirect + "?x=1": false,
		"https://evil.example/api/mcp/auth_callback":   false,
		"http://127.0.0.1:50000/callback":              true, // any loopback port
		"http://127.0.0.1:50000/other":                 false,
		"http://localhost:33418/callback":              false, // not the registered host
		"cursor://anysphere.cursor-mcp/oauth/callback": true,
	} {
		if _, err := f.svc.AIClient(ctx, c.ID, uri); (err == nil) != ok {
			t.Errorf("redirect %s: %v", uri, err)
		}
	}
	_, err := f.svc.AIClient(ctx, "nope", testRedirect)
	wantCode(t, err, "invalid_client")

	for _, uris := range [][]string{
		nil,
		{"http://evil.example/cb"},
		{"javascript:alert(1)"},
		{"https://claude.ai/cb#frag"},
		{"/relative"},
	} {
		_, err := f.svc.RegisterAIClient(ctx, "192.0.2.9", "x", uris)
		wantCode(t, err, "invalid_redirect_uri")
	}

	// A long name is cut short; a missing one gets a default.
	c, err = f.svc.RegisterAIClient(ctx, "192.0.2.9", strings.Repeat("n", 100), []string{testRedirect})
	if err != nil || len(c.Name) != MaxAIClientName {
		t.Fatalf("long name: %q, %v", c.Name, err)
	}
	if c, _ := f.svc.RegisterAIClient(ctx, "192.0.2.9", " ", []string{testRedirect}); c.Name != "AI assistant" {
		t.Fatalf("no name: %q", c.Name)
	}

	for range AIClientsPerIP {
		_, _ = f.svc.RegisterAIClient(ctx, "192.0.2.10", "x", []string{testRedirect})
	}
	_, err = f.svc.RegisterAIClient(ctx, "192.0.2.10", "x", []string{testRedirect})
	wantCode(t, err, "rate_limited")
}

func TestAIClientSignIn(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, config.RegistrationOpen)
	c := f.aiClient()
	p := f.player("Ada")

	code, verifier := f.approve(p, c)
	// Wrong verifier, client or redirect: refused, and the code is used up.
	_, err := f.svc.ExchangeAICode(ctx, c.ID, code, testRedirect, strings.Repeat("w", 43), "")
	wantCode(t, err, "invalid_grant")
	_, err = f.svc.ExchangeAICode(ctx, c.ID, code, testRedirect, verifier, "")
	wantCode(t, err, "invalid_grant")

	code, verifier = f.approve(p, c)
	_, err = f.svc.ExchangeAICode(ctx, c.ID, code, testRedirect, verifier, "https://elsewhere.example/mcp")
	wantCode(t, err, "invalid_target")

	code, verifier = f.approve(p, c)
	g, err := f.svc.ExchangeAICode(ctx, c.ID, code, testRedirect, verifier, "http://localhost:8080/mcp")
	if err != nil {
		t.Fatal(err)
	}
	if g.Scope != ScopeRead || g.ExpiresIn != AIAccessTTL || !strings.HasPrefix(g.AccessToken, AITokenPrefix) || g.RefreshToken == "" {
		t.Fatalf("grant = %+v", g)
	}
	caller, err := f.svc.AuthenticateAIToken(ctx, g.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if caller.PlayerID != p.PlayerID || caller.Token.ClientID != c.ID || caller.Token.Name != "Claude" ||
		!caller.Expires.Time.Equal(f.now.Add(AIAccessTTL)) || !caller.Token.ExpiresAt.Time.Equal(f.now.Add(AIRefreshTTL)) {
		t.Fatalf("caller = %+v", caller)
	}
	// The refresh token isn't an access token.
	_, err = f.svc.AuthenticateAIToken(ctx, g.RefreshToken)
	wantCode(t, err, "unauthorized")

	// After an hour the access token stops; the refresh token renews it,
	// once.
	f.now = f.now.Add(AIAccessTTL + time.Minute)
	_, err = f.svc.AuthenticateAIToken(ctx, g.AccessToken)
	wantCode(t, err, "unauthorized")
	_, err = f.svc.RefreshAIToken(ctx, "other-client", g.RefreshToken, "")
	wantCode(t, err, "invalid_grant")
	g2, err := f.svc.RefreshAIToken(ctx, c.ID, g.RefreshToken, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.AuthenticateAIToken(ctx, g2.AccessToken); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.RefreshAIToken(ctx, c.ID, g.RefreshToken, "")
	wantCode(t, err, "invalid_grant")

	// Signing in again through the same assistant replaces the sign-in.
	code, verifier = f.approve(p, c)
	g3, err := f.svc.ExchangeAICode(ctx, c.ID, code, testRedirect, verifier, "")
	if err != nil {
		t.Fatal(err)
	}
	if list, _ := f.svc.PlayerAITokens(ctx, p.PlayerID); len(list) != 1 {
		t.Fatalf("after signing in again: %+v", list)
	}
	_, err = f.svc.AuthenticateAIToken(ctx, g2.AccessToken)
	wantCode(t, err, "unauthorized")

	// A banned player's assistant can't renew.
	f.ban(p.PlayerID)
	_, err = f.svc.RefreshAIToken(ctx, c.ID, g3.RefreshToken, "")
	wantCode(t, err, "invalid_grant")
}

func TestAIClientApprovalRules(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, config.RegistrationOpen)
	c := f.aiClient()
	p := f.player("Ada")
	_, challenge := pkce("v")
	ok := AIApproval{ClientID: c.ID, RedirectURI: testRedirect, CodeChallenge: challenge, CodeChallengeMethod: "S256"}

	_, err := f.svc.ApproveAIClient(ctx, Principal{PlayerID: players.ConsoleID}, ok)
	wantCode(t, err, "own_account_required")

	for code, a := range map[string]AIApproval{
		"invalid_client":       {ClientID: "nope", RedirectURI: testRedirect, CodeChallenge: challenge, CodeChallengeMethod: "S256"},
		"invalid_redirect_uri": {ClientID: c.ID, RedirectURI: "https://evil.example/", CodeChallenge: challenge, CodeChallengeMethod: "S256"},
		"invalid_request":      {ClientID: c.ID, RedirectURI: testRedirect, CodeChallenge: challenge, CodeChallengeMethod: "plain"},
		"invalid_target":       {ClientID: c.ID, RedirectURI: testRedirect, CodeChallenge: challenge, CodeChallengeMethod: "S256", Resource: "https://elsewhere.example/mcp"},
	} {
		_, err := f.svc.ApproveAIClient(ctx, p, a)
		wantCode(t, err, code)
	}

	// The cap counts sign-ins, but not the one being replaced.
	for range MaxAITokensPerAccount - 1 {
		if _, _, err := f.svc.CreateAIToken(ctx, p, "t", 0); err != nil {
			t.Fatal(err)
		}
	}
	code, verifier := f.approve(p, c)
	if _, err := f.svc.ExchangeAICode(ctx, c.ID, code, testRedirect, verifier, ""); err != nil {
		t.Fatal(err)
	}
	f.approve(p, c) // replacing it is fine
	other := f.aiClient()
	_, err = f.svc.ApproveAIClient(ctx, p, AIApproval{ClientID: other.ID, RedirectURI: testRedirect, CodeChallenge: challenge, CodeChallengeMethod: "S256"})
	wantCode(t, err, "too_many_tokens")
}

func TestPruneAI(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, config.RegistrationOpen)
	p := f.player("Ada")
	used, unused := f.aiClient(), f.aiClient()
	code, verifier := f.approve(p, used)
	if _, err := f.svc.ExchangeAICode(ctx, used.ID, code, testRedirect, verifier, ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.CreateAIToken(ctx, p, "day", 24*time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.CreateAIToken(ctx, p, "forever", 0); err != nil {
		t.Fatal(err)
	}

	f.now = f.now.Add(2 * 24 * time.Hour)
	tokens, clients, err := f.svc.pruneAI(ctx)
	if err != nil || tokens != 1 || clients != 1 {
		t.Fatalf("pruned %d tokens, %d clients: %v", tokens, clients, err)
	}
	if _, err := f.svc.AIClient(ctx, unused.ID, testRedirect); err == nil {
		t.Fatal("unused assistant kept")
	}

	// Once the sign-in can't be renewed, it and its assistant go too.
	f.now = f.now.Add(AIRefreshTTL)
	tokens, clients, err = f.svc.pruneAI(ctx)
	if err != nil || tokens != 1 || clients != 1 {
		t.Fatalf("pruned %d tokens, %d clients: %v", tokens, clients, err)
	}
	if list, _ := f.svc.PlayerAITokens(ctx, p.PlayerID); len(list) != 1 || list[0].Name != "forever" {
		t.Fatalf("left %+v", list)
	}
}
