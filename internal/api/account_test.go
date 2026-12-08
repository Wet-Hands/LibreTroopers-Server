package api

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"

	"github.com/wet-hands/libretroopers-server/internal/config"
)

func TestMyCredentialsAndReplaceKey(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	alice := newPlayer(t)
	id, first := ts.register(t, alice, "Alice", "")
	second := ts.login(t, alice)

	var creds Credentials
	if resp := ts.call(t, "GET", "/api/v1/me/credentials", second, nil, &creds); resp.StatusCode != http.StatusOK ||
		len(creds.Keys) != 1 || creds.Keys[0].Fingerprint != alice.fingerprint(t) || creds.Passkeys == nil || creds.Identities == nil {
		t.Fatalf("credentials: %d %+v", resp.StatusCode, creds)
	}

	// The last way to log in can't go.
	var e Error
	if resp := ts.call(t, "DELETE", "/api/v1/me/keys/"+alice.fingerprint(t), second, nil, &e); resp.StatusCode != http.StatusConflict || e.Error != "last_credential" {
		t.Errorf("remove last key: %d %+v", resp.StatusCode, e)
	}

	// Replace the key: proof with a challenge for the new key.
	fresh := newPlayerKey(t)
	s := fresh.signed(t, ts)
	replace := true
	if resp := ts.call(t, "POST", "/api/v1/me/keys", second, AddKeyRequest{Nonce: s.Nonce, Timestamp: s.Timestamp, Signature: s.Signature, Replace: &replace}, &creds); resp.StatusCode != http.StatusOK ||
		len(creds.Keys) != 1 || creds.Keys[0].Fingerprint != fresh.fingerprint(t) {
		t.Fatalf("replace: %d %+v", resp.StatusCode, creds)
	}
	if resp := ts.call(t, "GET", "/api/v1/me", first, nil, &e); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("other session after replace: %d", resp.StatusCode)
	}
	var me Profile
	if resp := ts.call(t, "GET", "/api/v1/me", second, nil, &me); resp.StatusCode != http.StatusOK || me.Id != id {
		t.Errorf("own session after replace: %d %+v", resp.StatusCode, me)
	}
	if resp := ts.call(t, "POST", "/api/v1/auth/verify", "", alice.signed(t, ts), &e); resp.StatusCode != http.StatusNotFound {
		t.Errorf("old key: %d %+v", resp.StatusCode, e)
	}
	if token := ts.login(t, fresh); token == "" {
		t.Error("new key can't log in")
	}

	// A key that isn't signed for is refused.
	if resp := ts.call(t, "POST", "/api/v1/me/keys", second, AddKeyRequest{Nonce: "x", Timestamp: 1, Signature: "eA=="}, &e); resp.StatusCode != http.StatusUnauthorized || e.Error != "challenge_expired" {
		t.Errorf("unsigned key: %d %+v", resp.StatusCode, e)
	}
}

func TestDeleteMe(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	p := newPlayer(t)
	_, token := ts.register(t, p, "Vale", "")
	if resp := ts.call(t, "DELETE", "/api/v1/me", token, nil, nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete: %d", resp.StatusCode)
	}
	var e Error
	if resp := ts.call(t, "GET", "/api/v1/me", token, nil, &e); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("session after delete: %d", resp.StatusCode)
	}
	if resp := ts.call(t, "POST", "/api/v1/auth/verify", "", p.signed(t, ts), &e); resp.StatusCode != http.StatusNotFound || e.Error != "not_registered" {
		t.Errorf("login after delete: %d %+v", resp.StatusCode, e)
	}
}

func TestAdminReplaceKeyAndDelete(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	console := ts.consoleToken(t)
	lost := newPlayer(t)
	id, token := ts.register(t, lost, "Vale", "")

	found := newPlayerKey(t)
	var ap AdminPlayer
	if resp := ts.call(t, "PUT", "/api/v1/admin/players/"+id+"/key", console, KeyRequest{Fingerprint: found.fingerprint(t)}, &ap); resp.StatusCode != http.StatusOK ||
		len(ap.Keys) != 1 || ap.Keys[0].Claimed || !ap.LoggedIn {
		t.Fatalf("replace key: %d %+v", resp.StatusCode, ap)
	}
	var e Error
	if resp := ts.call(t, "GET", "/api/v1/me", token, nil, &e); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("session after replace: %d", resp.StatusCode)
	}
	// The new key logs in to the same account.
	var sess Session
	if resp := ts.call(t, "POST", "/api/v1/auth/verify", "", found.signed(t, ts), &sess); resp.StatusCode != http.StatusOK || sess.Player.Id != id || sess.Player.Name != "Vale" {
		t.Fatalf("login with the new key: %d %+v", resp.StatusCode, sess)
	}

	other := newPlayer(t)
	ts.register(t, other, "Other", "")
	if resp := ts.call(t, "PUT", "/api/v1/admin/players/"+id+"/key", console, KeyRequest{Fingerprint: other.fingerprint(t)}, &e); resp.StatusCode != http.StatusConflict || e.Error != "key_in_use" {
		t.Errorf("someone else's key: %d %+v", resp.StatusCode, e)
	}

	if resp := ts.call(t, "DELETE", "/api/v1/admin/players/"+id, console, nil, nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete: %d", resp.StatusCode)
	}
	if resp := ts.call(t, "DELETE", "/api/v1/admin/players/"+id, console, nil, &e); resp.StatusCode != http.StatusNotFound {
		t.Errorf("delete again: %d %+v", resp.StatusCode, e)
	}
	if resp := ts.call(t, "DELETE", "/api/v1/admin/players/console", console, nil, &e); resp.StatusCode != http.StatusConflict || e.Error != "own_account" {
		t.Errorf("delete own account: %d %+v", resp.StatusCode, e)
	}
}

func TestHandoffAPI(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	id, token := ts.register(t, newPlayer(t), "Vale", "")
	verifier := strings.Repeat("v", 50)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	var e Error
	if resp := ts.call(t, "POST", "/api/v1/auth/handoff", "", HandoffRequest{CodeChallenge: challenge, RedirectUri: "http://127.0.0.1:9/cb"}, &e); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("handoff without a session: %d", resp.StatusCode)
	}
	if resp := ts.call(t, "POST", "/api/v1/auth/handoff", token, HandoffRequest{CodeChallenge: challenge, RedirectUri: "https://example.com/cb"}, &e); resp.StatusCode != http.StatusBadRequest || e.Error != "invalid_redirect" {
		t.Errorf("remote redirect: %d %+v", resp.StatusCode, e)
	}
	var h Handoff
	if resp := ts.call(t, "POST", "/api/v1/auth/handoff", token, HandoffRequest{CodeChallenge: challenge, RedirectUri: "http://127.0.0.1:9/cb"}, &h); resp.StatusCode != http.StatusOK || h.Code == "" {
		t.Fatalf("handoff: %d %+v", resp.StatusCode, h)
	}
	var sess Session
	if resp := ts.call(t, "POST", "/api/v1/auth/token", "", TokenRequest{Code: h.Code, CodeVerifier: verifier}, &sess); resp.StatusCode != http.StatusOK || sess.Player.Id != id || sess.Token == token {
		t.Fatalf("token: %d %+v", resp.StatusCode, sess)
	}
	if resp := ts.call(t, "POST", "/api/v1/auth/token", "", TokenRequest{Code: h.Code, CodeVerifier: verifier}, &e); resp.StatusCode != http.StatusBadRequest || e.Error != "invalid_code" {
		t.Errorf("code reused: %d %+v", resp.StatusCode, e)
	}
}

func TestSignInMethodsAdmin(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	console := ts.consoleToken(t)

	var a AdminAuth
	if resp := ts.call(t, "GET", "/api/v1/admin/auth", console, nil, &a); resp.StatusCode != http.StatusOK ||
		a.CallbackUrl != "http://localhost:8080/api/v1/auth/oidc/callback" || a.Passkeys.Enabled || a.Passkeys.RpId != "localhost" || len(a.Providers) != 0 {
		t.Fatalf("auth: %d %+v", resp.StatusCode, a)
	}

	secret := "s3cret"
	scopes := []string{"identify"}
	discord := ProviderInput{
		Kind: "oauth2", Name: "Discord", Enabled: true, ClientId: "123", ClientSecret: &secret, Scopes: &scopes,
		AuthUrl: ptr("https://discord.com/oauth2/authorize"), TokenUrl: ptr("https://discord.com/api/oauth2/token"),
		UserinfoUrl: ptr("https://discord.com/api/users/@me"), NameField: ptr("global_name,username"),
	}
	var p AdminProvider
	if resp := ts.call(t, "PUT", "/api/v1/admin/auth/providers/discord", console, discord, &p); resp.StatusCode != http.StatusOK ||
		!p.HasSecret || deref(p.IdField) != "id" || p.Accounts != 0 {
		t.Fatalf("put provider: %d %+v", resp.StatusCode, p)
	}
	// The secret never comes back, and leaving it out keeps it.
	discord.ClientSecret = nil
	discord.Name = "Discord!"
	if resp := ts.call(t, "PUT", "/api/v1/admin/auth/providers/discord", console, discord, &p); resp.StatusCode != http.StatusOK || !p.HasSecret || p.Name != "Discord!" {
		t.Fatalf("update provider: %d %+v", resp.StatusCode, p)
	}
	var e Error
	if resp := ts.call(t, "PUT", "/api/v1/admin/auth/providers/Bad_ID", console, discord, &e); resp.StatusCode != http.StatusBadRequest || e.Error != "invalid_provider" {
		t.Errorf("bad id: %d %+v", resp.StatusCode, e)
	}

	// Players see enabled providers in the manifest and can start with them.
	var m Manifest
	ts.call(t, "GET", "/.well-known/libretroopers.json", "", nil, &m)
	if len(m.Auth.Providers) != 1 || m.Auth.Providers[0].Name != "Discord!" || m.Auth.Passkeys || m.Auth.BrowserLogin != "/login" {
		t.Errorf("manifest auth = %+v", m.Auth)
	}
	var start ProviderStart
	challenge := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	if resp := ts.call(t, "POST", "/api/v1/auth/providers/discord/start", "", ProviderStartRequest{CodeChallenge: challenge}, &start); resp.StatusCode != http.StatusOK ||
		!strings.HasPrefix(start.Url, "https://discord.com/oauth2/authorize?") || !strings.Contains(start.Url, "code_challenge_method=S256") {
		t.Errorf("start: %d %+v", resp.StatusCode, start)
	}

	// A callback with an unknown state goes back to the sign-in page.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(ts.URL + "/api/v1/auth/oidc/callback?state=nope&code=x")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther || !strings.HasPrefix(resp.Header.Get("Location"), "/login#error=flow_expired") {
		t.Errorf("callback: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}

	if resp := ts.call(t, "DELETE", "/api/v1/admin/auth/providers/discord", console, nil, nil); resp.StatusCode != http.StatusNoContent {
		t.Errorf("delete provider: %d", resp.StatusCode)
	}
	if resp := ts.call(t, "POST", "/api/v1/auth/providers/discord/start", "", ProviderStartRequest{CodeChallenge: challenge}, &e); resp.StatusCode != http.StatusNotFound {
		t.Errorf("start deleted: %d %+v", resp.StatusCode, e)
	}

	// Passkeys follow their setting.
	if resp := ts.call(t, "POST", "/api/v1/auth/passkey/login/options", "", nil, &e); resp.StatusCode != http.StatusForbidden || e.Error != "passkeys_disabled" {
		t.Errorf("passkeys off: %d %+v", resp.StatusCode, e)
	}
	if resp := ts.call(t, "PUT", "/api/v1/admin/settings/auth.passkeys", console, SettingValue{Value: true}, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("enable passkeys: %d", resp.StatusCode)
	}
	var opts PasskeyOptions
	if resp := ts.call(t, "POST", "/api/v1/auth/passkey/login/options", "", nil, &opts); resp.StatusCode != http.StatusOK || opts.Flow == "" {
		t.Fatalf("passkey options: %d %+v", resp.StatusCode, opts)
	}
	pk, _ := opts.Options["publicKey"].(map[string]any)
	if pk["rpId"] != "localhost" || pk["challenge"] == "" {
		t.Errorf("options = %+v", opts.Options)
	}
	if resp := ts.call(t, "POST", "/api/v1/auth/passkey/signup/options", "", SignupDetails{Name: "x"}, &e); resp.StatusCode != http.StatusBadRequest || e.Error != "invalid_name" {
		t.Errorf("signup bad name: %d %+v", resp.StatusCode, e)
	}
	if resp := ts.call(t, "POST", "/api/v1/auth/passkey/login", "", PasskeyResponse{Flow: opts.Flow, Credential: map[string]any{"id": "x"}}, &e); resp.StatusCode != http.StatusUnauthorized || e.Error != "passkey_failed" {
		t.Errorf("bad passkey: %d %+v", resp.StatusCode, e)
	}
}

// Linking a provider is finished by the signed-in account page, with
// the verifier of the challenge it started with.
func TestLinkProviderAPI(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	_, token := ts.register(t, newPlayer(t), "Alice", "")
	var e Error
	if resp := ts.call(t, "POST", "/api/v1/me/identities/link", "", TokenRequest{Code: "x", CodeVerifier: "y"}, &e); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("finish signed out: %d %+v", resp.StatusCode, e)
	}
	if resp := ts.call(t, "POST", "/api/v1/me/identities/link", token, TokenRequest{Code: "x", CodeVerifier: "y"}, &e); resp.StatusCode != http.StatusBadRequest || e.Error != "invalid_code" {
		t.Errorf("finish unknown code: %d %+v", resp.StatusCode, e)
	}
	if resp := ts.call(t, "POST", "/api/v1/me/identities/nope/start", token, ProviderStartRequest{CodeChallenge: "short"}, &e); resp.StatusCode != http.StatusBadRequest || e.Error != "invalid_request" {
		t.Errorf("start without a challenge: %d %+v", resp.StatusCode, e)
	}
}

func ptr[T any](v T) *T { return &v }
