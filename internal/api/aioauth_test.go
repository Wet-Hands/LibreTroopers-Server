package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	mcpauth "github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"github.com/wet-hands/libretroopers-server/internal/config"
)

const assistantRedirect = "http://127.0.0.1:9/callback"

// signInAssistant plays the player in the browser: it opens the
// assistant's authorize URL as the web UI's /oauth/authorize page does,
// checks who is asking, and approves (or refuses) with session.
func (ts *testServer) signInAssistant(t *testing.T, session string, approve bool) mcpauth.AuthorizationCodeFetcher {
	return func(ctx context.Context, args *mcpauth.AuthorizationArgs) (*mcpauth.AuthorizationResult, error) {
		u, err := url.Parse(args.URL)
		if err != nil {
			return nil, err
		}
		if want := ts.URL + "/oauth/authorize"; u.Scheme+"://"+u.Host+u.Path != want {
			return nil, fmt.Errorf("authorize URL %s, want %s", args.URL, want)
		}
		q := u.Query()
		var info AIConnectInfo
		check := "/api/v1/ai-connect?" + url.Values{"client_id": {q.Get("client_id")}, "redirect_uri": {q.Get("redirect_uri")}, "state": {q.Get("state")}}.Encode()
		if resp := ts.call(t, "GET", check, "", nil, &info); resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("check: %d", resp.StatusCode)
		}
		if info.ClientName != "Test assistant" || info.RedirectHost != "127.0.0.1:9" {
			return nil, fmt.Errorf("info = %+v", info)
		}
		back := info.DenyUrl
		if approve {
			var ok AIConnectApproved
			req := AIConnectRequest{
				ClientId: q.Get("client_id"), RedirectUri: q.Get("redirect_uri"),
				CodeChallenge: q.Get("code_challenge"), CodeChallengeMethod: q.Get("code_challenge_method"),
				Scope: ptr(q.Get("scope")), State: ptr(q.Get("state")), Resource: ptr(q.Get("resource")),
			}
			if resp := ts.call(t, "POST", "/api/v1/me/ai-connect", session, req, &ok); resp.StatusCode != http.StatusOK {
				return nil, fmt.Errorf("approve: %d", resp.StatusCode)
			}
			back = ok.RedirectUrl
		}
		r, err := url.Parse(back)
		if err != nil {
			return nil, err
		}
		if !strings.HasPrefix(back, assistantRedirect+"?") {
			return nil, fmt.Errorf("sent back to %s", back)
		}
		rq := r.Query()
		if e := rq.Get("error"); e != "" {
			return nil, errors.New(e)
		}
		return &mcpauth.AuthorizationResult{Code: rq.Get("code"), State: rq.Get("state"), Iss: rq.Get("iss")}, nil
	}
}

func (ts *testServer) assistant(t *testing.T, fetch mcpauth.AuthorizationCodeFetcher) *mcp.StreamableClientTransport {
	t.Helper()
	h, err := mcpauth.NewAuthorizationCodeHandler(&mcpauth.AuthorizationCodeHandlerConfig{
		DynamicClientRegistrationConfig: &mcpauth.DynamicClientRegistrationConfig{
			Metadata: &oauthex.ClientRegistrationMetadata{
				ClientName:   "Test assistant",
				RedirectURIs: []string{assistantRedirect},
				GrantTypes:   []string{"authorization_code", "refresh_token"},
			},
		},
		AuthorizationCodeFetcher: fetch,
		RequestRefreshToken:      true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return &mcp.StreamableClientTransport{Endpoint: ts.URL + "/mcp", OAuthHandler: h}
}

// An assistant connects by having the player sign in through it, with
// nothing but the galaxy's address.
func TestMCPOAuthSignIn(t *testing.T) {
	ctx := context.Background()
	ts := newTestServerAtURL(t, config.RegistrationOpen)
	playerID, player := ts.register(t, newPlayerKey(t), "Bram", "")

	signIns := 0
	approve := ts.signInAssistant(t, player, true)
	counted := func(ctx context.Context, args *mcpauth.AuthorizationArgs) (*mcpauth.AuthorizationResult, error) {
		signIns++
		return approve(ctx, args)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := client.Connect(ctx, ts.assistant(t, counted), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	var overview struct{ Galaxy struct{ Name string } }
	if msg := callTool(t, cs, "galaxy_overview", nil, &overview); msg != "" || overview.Galaxy.Name != "Test Galaxy" {
		t.Fatalf("overview: %q %+v", msg, overview)
	}

	// The sign-in is listed with the player's tokens, and revoking it
	// disconnects the assistant.
	var list AITokenList
	ts.call(t, "GET", "/api/v1/me/ai-tokens", player, nil, &list)
	if len(list.Tokens) != 1 || list.Tokens[0].Name != "Test assistant" || list.Tokens[0].SignedIn == nil || list.Tokens[0].PlayerId != playerID {
		t.Fatalf("tokens = %+v", list.Tokens)
	}
	if resp := ts.call(t, "DELETE", "/api/v1/me/ai-tokens/"+list.Tokens[0].Id, player, nil, nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke: %d", resp.StatusCode)
	}
	if signIns != 1 {
		t.Fatalf("signed in %d times", signIns)
	}
	// Its token is refused, so the assistant has the player sign in again.
	if msg := callTool(t, cs, "galaxy_overview", nil, nil); msg != "" || signIns != 2 {
		t.Fatalf("after revoking: %q, %d sign-ins", msg, signIns)
	}

	// A player who says no sends the assistant away empty-handed.
	refused := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	if _, err := refused.Connect(ctx, ts.assistant(t, ts.signInAssistant(t, player, false)), nil); err == nil || !strings.Contains(err.Error(), "access_denied") {
		t.Fatalf("refused sign-in: %v", err)
	}
}

func TestOAuthEndpoints(t *testing.T) {
	ts := newTestServerAtURL(t, config.RegistrationOpen)
	get := func(path string, out any) (int, http.Header) {
		t.Helper()
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		if out != nil {
			if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
				t.Fatal(err)
			}
		}
		return resp.StatusCode, resp.Header
	}

	var prm oauthex.ProtectedResourceMetadata
	if code, h := get("/.well-known/oauth-protected-resource/mcp", &prm); code != http.StatusOK || h.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("resource metadata: %d", code)
	}
	if prm.Resource != ts.URL+"/mcp" || len(prm.AuthorizationServers) != 1 || prm.AuthorizationServers[0] != ts.URL || prm.ResourceName != "Test Galaxy" {
		t.Fatalf("resource metadata = %+v", prm)
	}
	var asm map[string]any
	get("/.well-known/oauth-authorization-server", &asm)
	if asm["issuer"] != ts.URL || asm["authorization_endpoint"] != ts.URL+"/oauth/authorize" || asm["registration_endpoint"] != ts.URL+"/oauth/register" {
		t.Fatalf("server metadata = %v", asm)
	}
	if _, ok := asm["jwks_uri"]; ok {
		t.Error("server metadata has an empty jwks_uri")
	}
	if code, _ := get("/oauth/token", nil); code != http.StatusMethodNotAllowed {
		t.Errorf("GET token: %d", code)
	}

	// The authorize page is the web UI's.
	resp, err := http.Get(ts.URL + "/oauth/authorize?client_id=x")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain") {
		t.Errorf("authorize page: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}

	// Preflight for assistants in a browser.
	req, _ := http.NewRequest("OPTIONS", ts.URL+"/oauth/token", nil)
	req.Header.Set("Origin", "https://inspector.example")
	req.Header.Set("Access-Control-Request-Method", "POST")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || resp.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("preflight: %d", resp.StatusCode)
	}

	post := func(path, contentType, body string) (int, map[string]any) {
		t.Helper()
		resp, err := http.Post(ts.URL+path, contentType, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	if code, out := post("/oauth/register", "application/json", `{"redirect_uris":["http://evil.example/cb"]}`); code != http.StatusBadRequest || out["error"] != "invalid_redirect_uri" {
		t.Errorf("bad register: %d %v", code, out)
	}
	code, reg := post("/oauth/register", "application/json", `{"client_name":"X","redirect_uris":["https://claude.ai/cb"],"token_endpoint_auth_method":"client_secret_post"}`)
	if code != http.StatusCreated || reg["client_id"] == "" || reg["token_endpoint_auth_method"] != "none" {
		t.Fatalf("register: %d %v", code, reg)
	}
	if code, out := post("/oauth/token", "application/x-www-form-urlencoded", "grant_type=password&client_id=x"); code != http.StatusBadRequest || out["error"] != "unsupported_grant_type" {
		t.Errorf("password grant: %d %v", code, out)
	}
	form := url.Values{"grant_type": {"authorization_code"}, "client_id": {reg["client_id"].(string)}, "code": {"nope"}, "redirect_uri": {"https://claude.ai/cb"}, "code_verifier": {strings.Repeat("v", 43)}}
	if code, out := post("/oauth/token", "application/x-www-form-urlencoded", form.Encode()); code != http.StatusBadRequest || out["error"] != "invalid_grant" {
		t.Errorf("made-up code: %d %v", code, out)
	}

	// The approval page refuses unknown assistants and addresses before
	// showing anything.
	var e Error
	check := "/api/v1/ai-connect?" + url.Values{"client_id": {reg["client_id"].(string)}, "redirect_uri": {"https://evil.example/cb"}}.Encode()
	if resp := ts.call(t, "GET", check, "", nil, &e); resp.StatusCode != http.StatusBadRequest || e.Error != "invalid_redirect_uri" {
		t.Errorf("wrong redirect: %d %s", resp.StatusCode, e.Error)
	}
	var info AIConnectInfo
	check = "/api/v1/ai-connect?" + url.Values{"client_id": {reg["client_id"].(string)}, "redirect_uri": {"https://claude.ai/cb"}, "state": {"s1"}}.Encode()
	if resp := ts.call(t, "GET", check, "", nil, &info); resp.StatusCode != http.StatusOK || info.RedirectHost != "claude.ai" ||
		info.DenyUrl != "https://claude.ai/cb?error=access_denied&error_description=the+player+said+no&iss="+url.QueryEscape(ts.URL)+"&state=s1" {
		t.Errorf("check: %d %+v", resp.StatusCode, info)
	}
	if resp := ts.call(t, "POST", "/api/v1/me/ai-connect", "", AIConnectRequest{ClientId: "x"}, &e); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("approved without signing in: %d", resp.StatusCode)
	}
}
