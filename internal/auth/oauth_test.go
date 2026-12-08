package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/wet-hands/libretroopers-server/internal/admin"
	"github.com/wet-hands/libretroopers-server/internal/config"
)

// fakeIdP is an OpenID Connect provider that also answers like a plain
// OAuth2 one (a user-info address with a numeric ID).
type fakeIdP struct {
	t      *testing.T
	srv    *httptest.Server
	key    *rsa.PrivateKey
	now    func() time.Time
	mu     sync.Mutex
	grants map[string]grant
	// users maps subjects to usernames, for user info.
	users map[string]string
}

type grant struct {
	sub, username, nonce, challenge string
}

const fakeClientID = "galaxy-client"

func newFakeIdP(t *testing.T, now func() time.Time) *fakeIdP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	idp := &fakeIdP{t: t, key: key, now: now, grants: map[string]grant{}, users: map[string]string{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		u := idp.srv.URL
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                u,
			"authorization_endpoint":                u + "/authorize",
			"token_endpoint":                        u + "/token",
			"jwks_uri":                              u + "/jwks",
			"userinfo_endpoint":                     u + "/userinfo",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("POST /token", idp.token)
	mux.HandleFunc("GET /userinfo", func(w http.ResponseWriter, r *http.Request) {
		sub, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer at-")
		if !ok {
			http.Error(w, "no token", http.StatusUnauthorized)
			return
		}
		idp.mu.Lock()
		name := idp.users[sub]
		idp.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": json.Number(sub), "username": name, "global_name": ""})
	})
	idp.srv = httptest.NewServer(mux)
	t.Cleanup(idp.srv.Close)
	return idp
}

func (idp *fakeIdP) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	id, secret, ok := r.BasicAuth()
	if !ok {
		id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	if id != fakeClientID || secret != "s3cret" {
		http.Error(w, `{"error":"invalid_client"}`, http.StatusUnauthorized)
		return
	}
	idp.mu.Lock()
	g, ok := idp.grants[r.PostForm.Get("code")]
	delete(idp.grants, r.PostForm.Get("code"))
	idp.mu.Unlock()
	sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
	if !ok || base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
		return
	}
	now := idp.now()
	claims, _ := json.Marshal(map[string]any{
		"iss": idp.srv.URL, "sub": g.sub, "aud": fakeClientID,
		"iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
		"nonce": g.nonce, "preferred_username": g.username,
	})
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: idp.key, KeyID: "k1"}}, (&jose.SignerOptions{}).WithType("JWT"))
	if err != nil {
		idp.t.Error(err)
		return
	}
	jws, err := signer.Sign(claims)
	if err != nil {
		idp.t.Error(err)
		return
	}
	raw, _ := jws.CompactSerialize()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at-" + g.sub, "token_type": "Bearer", "expires_in": 3600, "id_token": raw})
}

// authorize plays the player signing in at the provider: it reads the
// address the galaxy sent the browser to and returns the state and code
// the provider would send back.
func (idp *fakeIdP) authorize(authURL, sub, username string) (state, code string) {
	idp.t.Helper()
	u, err := url.Parse(authURL)
	if err != nil {
		idp.t.Fatal(err)
	}
	q := u.Query()
	if q.Get("client_id") != fakeClientID || q.Get("code_challenge_method") != "S256" || !strings.HasSuffix(q.Get("redirect_uri"), CallbackPath) {
		idp.t.Fatalf("authorization request %s", authURL)
	}
	code = "code-" + sub + "-" + q.Get("state")[:8]
	idp.mu.Lock()
	idp.grants[code] = grant{sub: sub, username: username, nonce: q.Get("nonce"), challenge: q.Get("code_challenge")}
	idp.users[sub] = username
	idp.mu.Unlock()
	return q.Get("state"), code
}

func (f *fixture) addProvider(idp *fakeIdP, kind string) Provider {
	f.t.Helper()
	p := Provider{ID: "idp", Kind: kind, Name: "Test IdP", Enabled: true, ProviderConfig: ProviderConfig{ClientID: fakeClientID, ClientSecret: "s3cret"}}
	if kind == ProviderOIDC {
		p.Issuer = idp.srv.URL
	} else {
		p.AuthURL, p.TokenURL, p.UserinfoURL = idp.srv.URL+"/authorize", idp.srv.URL+"/token", idp.srv.URL+"/userinfo"
		p.NameField = "global_name, username"
	}
	saved, err := f.svc.SaveProvider(context.Background(), "gm", p, false)
	if err != nil {
		f.t.Fatal(err)
	}
	return saved
}

// fragment parses the outcome the callback put in its redirect.
func fragment(t *testing.T, loc, page string) url.Values {
	t.Helper()
	path, frag, ok := strings.Cut(loc, "#")
	if !ok || path != page {
		t.Fatalf("redirect = %q, want %s#...", loc, page)
	}
	v, err := url.ParseQuery(frag)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// signIn runs a provider sign-in and returns the callback's redirect.
func (f *fixture) signIn(idp *fakeIdP, challenge, sub, username string) string {
	f.t.Helper()
	ctx := context.Background()
	authURL, err := f.svc.StartProvider(ctx, "192.0.2.1", "idp", challenge)
	if err != nil {
		f.t.Fatal(err)
	}
	state, code := idp.authorize(authURL, sub, username)
	return f.svc.Callback(ctx, state, code, "", "")
}

func TestProviderSignupAndLogin(t *testing.T) {
	for _, kind := range []string{ProviderOIDC, ProviderOAuth2} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			f := newFixture(t, config.RegistrationOIDC)
			idp := newFakeIdP(t, func() time.Time { return f.now })
			f.addProvider(idp, kind)
			verifier, challenge := pkce("page")

			v := fragment(t, f.signIn(idp, challenge, "4242", "ranger"), "/login")
			if v.Get("signup") == "" || v.Get("name") != "ranger" || v.Get("provider") != "Test IdP" {
				t.Fatalf("signup redirect = %v", v)
			}
			other, _ := pkce("other")
			_, _, err := f.svc.ProviderSignup(ctx, "192.0.2.1", v.Get("signup"), other, "Ranger", "")
			wantCode(t, err, "invalid_ticket")
			// A bad name keeps the ticket for another try.
			_, _, err = f.svc.ProviderSignup(ctx, "192.0.2.1", v.Get("signup"), verifier, "x", "")
			wantCode(t, err, "invalid_name")
			sess, pending, err := f.svc.ProviderSignup(ctx, "192.0.2.1", v.Get("signup"), verifier, "Ranger", "")
			if err != nil || pending {
				t.Fatalf("signup: pending=%v err=%v", pending, err)
			}
			_, _, err = f.svc.ProviderSignup(ctx, "192.0.2.1", v.Get("signup"), verifier, "Ranger", "")
			wantCode(t, err, "invalid_ticket")

			creds, err := f.svc.Credentials(ctx, f.principal(sess))
			if err != nil {
				t.Fatal(err)
			}
			if len(creds.Identities) != 1 || creds.Identities[0].Subject != "4242" || creds.Identities[0].Display != "ranger" {
				t.Fatalf("identities = %+v", creds.Identities)
			}

			v = fragment(t, f.signIn(idp, challenge, "4242", "ranger"), "/login")
			if v.Get("code") == "" {
				t.Fatalf("login redirect = %v", v)
			}
			login, err := f.svc.Redeem(ctx, v.Get("code"), verifier)
			if err != nil || login.PlayerID != sess.PlayerID {
				t.Fatalf("login = %+v, %v", login, err)
			}
		})
	}
}

func TestProviderLink(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, config.RegistrationOpen)
	idp := newFakeIdP(t, func() time.Time { return f.now })
	f.addProvider(idp, ProviderOIDC)
	sessA, _, err := f.register(newEd25519Key(t), "Alpha", "")
	if err != nil {
		t.Fatal(err)
	}
	sessB, _, err := f.register(newEd25519Key(t), "Bravo", "")
	if err != nil {
		t.Fatal(err)
	}

	link := func(sess Session) error {
		verifier, challenge := pkce("account")
		authURL, err := f.svc.StartLink(ctx, f.principal(sess), "idp", challenge)
		if err != nil {
			t.Fatal(err)
		}
		state, code := idp.authorize(authURL, "77", "alpha")
		v := fragment(t, f.svc.Callback(ctx, state, code, "", ""), "/account")
		if v.Get("link") == "" || v.Get("provider") != "idp" {
			t.Fatalf("callback = %v", v)
		}
		_, err = f.svc.FinishLink(ctx, f.principal(sess), v.Get("link"), verifier)
		return err
	}
	if err := link(sessA); err != nil {
		t.Fatalf("link: %v", err)
	}
	wantCode(t, link(sessB), "identity_in_use")

	// The linked identity signs in to Alpha's account.
	verifier, challenge := pkce("page")
	v := fragment(t, f.signIn(idp, challenge, "77", "alpha"), "/login")
	login, err := f.svc.Redeem(ctx, v.Get("code"), verifier)
	if err != nil || login.PlayerID != sessA.PlayerID {
		t.Fatalf("login = %+v, %v", login, err)
	}

	// Banning the account bans its identity too.
	if _, err := admin.New(f.st).Ban(ctx, "cli", sessA.PlayerID, admin.BanInput{Category: "other"}); err != nil {
		t.Fatal(err)
	}
	var bans []string
	rows, _ := f.st.ListLocalBans(ctx)
	for _, b := range rows {
		bans = append(bans, b.Subject)
	}
	if !slices.Contains(bans, idp.srv.URL+"#77") {
		t.Errorf("bans = %v", bans)
	}
	if v := fragment(t, f.signIn(idp, challenge, "77", "alpha"), "/login"); v.Get("error") != "banned" {
		t.Fatalf("banned sign-in = %v", v)
	}
}

func TestProviderCallbackErrors(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, config.RegistrationOpen)
	idp := newFakeIdP(t, func() time.Time { return f.now })
	f.addProvider(idp, ProviderOIDC)
	_, challenge := pkce("page")

	if v := fragment(t, f.svc.Callback(ctx, "unknown", "x", "", ""), "/login"); v.Get("error") != "flow_expired" {
		t.Errorf("unknown state = %v", v)
	}

	authURL, _ := f.svc.StartProvider(ctx, "192.0.2.1", "idp", challenge)
	state, _ := idp.authorize(authURL, "1", "u")
	if v := fragment(t, f.svc.Callback(ctx, state, "", "access_denied", "The user said no"), "/login"); v.Get("error") != "provider_error" || !strings.Contains(v.Get("message"), "The user said no") {
		t.Errorf("denied = %v", v)
	}

	// A code for another sign-in (wrong PKCE verifier) is refused.
	authURL, _ = f.svc.StartProvider(ctx, "192.0.2.1", "idp", challenge)
	state, _ = idp.authorize(authURL, "1", "u")
	otherURL, _ := f.svc.StartProvider(ctx, "192.0.2.1", "idp", challenge)
	_, otherCode := idp.authorize(otherURL, "1", "u")
	if v := fragment(t, f.svc.Callback(ctx, state, otherCode, "", ""), "/login"); v.Get("error") != "provider_failed" {
		t.Errorf("swapped code = %v", v)
	}

	_, err := f.svc.StartProvider(ctx, "192.0.2.1", "nope", challenge)
	wantCode(t, err, "not_found")
}

func TestSaveProvider(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, config.RegistrationOpen)
	idp := newFakeIdP(t, func() time.Time { return f.now })
	saved := f.addProvider(idp, ProviderOIDC)
	if saved.Scopes[0] != "openid" {
		t.Errorf("scopes = %v", saved.Scopes)
	}

	// Leaving the secret out keeps it.
	saved.ClientSecret = ""
	saved.Name = "Renamed"
	if _, err := f.svc.SaveProvider(ctx, "gm", saved, true); err != nil {
		t.Fatal(err)
	}
	list, err := f.svc.ListProviders(ctx)
	if err != nil || len(list) != 1 || list[0].ClientSecret != "s3cret" || list[0].Name != "Renamed" {
		t.Fatalf("providers = %+v, %v", list, err)
	}

	for name, p := range map[string]Provider{
		"bad id":        {ID: "Bad ID", Kind: ProviderOIDC, Name: "x", ProviderConfig: ProviderConfig{ClientID: "c", Issuer: idp.srv.URL}},
		"http issuer":   {ID: "x", Kind: ProviderOIDC, Name: "x", ProviderConfig: ProviderConfig{ClientID: "c", Issuer: "http://idp.example"}},
		"no client":     {ID: "x", Kind: ProviderOIDC, Name: "x", ProviderConfig: ProviderConfig{Issuer: idp.srv.URL}},
		"oauth2 no url": {ID: "x", Kind: ProviderOAuth2, Name: "x", ProviderConfig: ProviderConfig{ClientID: "c"}},
	} {
		_, err := f.svc.SaveProvider(ctx, "gm", p, false)
		var e *Error
		if !errors.As(err, &e) || e.Code != "invalid_provider" {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, err = f.svc.SaveProvider(ctx, "gm", Provider{ID: "dead", Kind: ProviderOIDC, Name: "Dead", Enabled: true, ProviderConfig: ProviderConfig{ClientID: "c", Issuer: "http://127.0.0.1:1"}}, false)
	wantCode(t, err, "provider_unreachable")

	if err := f.svc.DeleteProvider(ctx, "gm", "idp"); err != nil {
		t.Fatal(err)
	}
	err = f.svc.DeleteProvider(ctx, "gm", "idp")
	wantCode(t, err, "not_found")
}

// A link started by one account and finished in someone else's browser
// must not add that person's provider account to the first account.
func TestLinkNeedsTheAccountThatStartedIt(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, config.RegistrationOpen)
	idp := newFakeIdP(t, func() time.Time { return f.now })
	f.addProvider(idp, ProviderOIDC)
	attacker, _, err := f.register(newEd25519Key(t), "Mallory", "")
	if err != nil {
		t.Fatal(err)
	}
	victim, _, err := f.register(newEd25519Key(t), "Victor", "")
	if err != nil {
		t.Fatal(err)
	}

	start := func() (string, string) {
		verifier, challenge := pkce("mallory")
		authURL, err := f.svc.StartLink(ctx, f.principal(attacker), "idp", challenge)
		if err != nil {
			t.Fatal(err)
		}
		// The victim's browser goes through the provider and comes back.
		state, code := idp.authorize(authURL, "victim-sub", "victor@example.com")
		v := fragment(t, f.svc.Callback(ctx, state, code, "", ""), "/account")
		return v.Get("link"), verifier
	}
	linked := func() {
		t.Helper()
		creds, err := f.svc.Credentials(ctx, f.principal(attacker))
		if err != nil {
			t.Fatal(err)
		}
		if len(creds.Identities) != 0 {
			t.Fatalf("attacker's account got %+v", creds.Identities)
		}
	}

	// Coming back is not enough to link anything.
	start()
	linked()

	// The victim's signed-in page finishing it doesn't link to either
	// account: the code belongs to the attacker's account, and the
	// victim's page doesn't have the verifier.
	code, _ := start()
	victimVerifier, _ := pkce("victor")
	_, err = f.svc.FinishLink(ctx, f.principal(victim), code, victimVerifier)
	wantCode(t, err, "invalid_code")
	linked()

	// A code can't be finished without its verifier, and is used up by
	// a wrong one.
	code, verifier := start()
	_, err = f.svc.FinishLink(ctx, f.principal(attacker), code, victimVerifier)
	wantCode(t, err, "invalid_code")
	_, err = f.svc.FinishLink(ctx, f.principal(attacker), code, verifier)
	wantCode(t, err, "invalid_code")
	linked()

	// Linking needs a challenge.
	_, err = f.svc.StartLink(ctx, f.principal(attacker), "idp", "")
	wantCode(t, err, "invalid_request")
}

// One client can't fill the tables of pending sign-ins for everyone.
func TestSignInFlowsAreLimitedPerClient(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, config.RegistrationOpen)
	idp := newFakeIdP(t, func() time.Time { return f.now })
	f.addProvider(idp, ProviderOIDC)
	_, challenge := pkce("page")

	for i := range FlowsPerClient {
		if _, err := f.svc.StartProvider(ctx, "192.0.2.1", "idp", challenge); err != nil {
			t.Fatalf("start %d: %v", i, err)
		}
	}
	_, err := f.svc.StartProvider(ctx, "192.0.2.1", "idp", challenge)
	wantCode(t, err, "rate_limited")
	var e *Error
	if !errors.As(err, &e) || e.RetryAfter <= 0 {
		t.Errorf("err = %#v, want a Retry-After", err)
	}
	// Other addresses are unaffected, and the limit lifts with time.
	if _, err := f.svc.StartProvider(ctx, "192.0.2.2", "idp", challenge); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(FlowWindow + time.Second)
	if _, err := f.svc.StartProvider(ctx, "192.0.2.1", "idp", challenge); err != nil {
		t.Fatal(err)
	}
}

// A full table of pending sign-ins answers busy, not an internal error.
func TestFullFlowTableIsBusy(t *testing.T) {
	f := newFlows[int](time.Minute)
	now := time.Now()
	for i := range MaxPendingFlow {
		if _, _, err := f.put(now, i); err != nil {
			t.Fatal(err)
		}
	}
	_, _, err := f.put(now, 0)
	wantCode(t, err, "busy")
	var e *Error
	if !errors.As(err, &e) || e.Status != http.StatusServiceUnavailable {
		t.Errorf("err = %#v", err)
	}
	// Expired entries make room.
	if _, _, err := f.put(now.Add(time.Minute), 0); err != nil {
		t.Fatal(err)
	}
}
