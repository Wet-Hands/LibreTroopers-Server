package api

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/auth"
	"github.com/wet-hands/libretroopers-server/internal/config"
	"github.com/wet-hands/libretroopers-server/internal/rulesetstore"
	"github.com/wet-hands/libretroopers-server/internal/serverkey"
	"github.com/wet-hands/libretroopers-server/internal/settings"
	"github.com/wet-hands/libretroopers-server/internal/siteassets"
	"github.com/wet-hands/libretroopers-server/internal/store"
	"github.com/wet-hands/libretroopers-server/internal/war"
	"github.com/wet-hands/libretroopers-server/web"
)

type testServer struct {
	*httptest.Server
	key      serverkey.Key
	store    *store.Store
	war      *war.Service
	auth     *auth.Service
	settings *settings.Service
	dataDir  string
}

func newTestServer(t *testing.T, mode string) *testServer {
	t.Helper()
	return startTestServer(t, mode, false)
}

// newTestServerAtURL is newTestServer with galaxy.public_url set to the
// server's own address, for flows that check it, like OAuth.
func newTestServerAtURL(t *testing.T, mode string) *testServer {
	t.Helper()
	return startTestServer(t, mode, true)
}

func startTestServer(t *testing.T, mode string, atURL bool) *testServer {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	cfg := config.Default()
	cfg.Galaxy.Name = "Test Galaxy"
	cfg.Galaxy.Registration = mode
	var listener net.Listener
	if atURL {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		listener = l
		cfg.Galaxy.PublicURL = "http://" + l.Addr().String()
	}

	key, _, err := serverkey.LoadOrCreate(dir)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, config.Database{Driver: config.DriverSQLite, DSN: filepath.Join(dir, "galaxy.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	files, rs, _, err := rulesetstore.Open(dir, "../../rulesets/example")
	if err != nil {
		t.Fatal(err)
	}
	settingsSvc, _, err := settings.New(ctx, st, cfg)
	if err != nil {
		t.Fatal(err)
	}
	warSvc := war.New(st, rs)
	warSvc.UseRulesetStore(files)
	warSvc.UseConfig(func() config.War { return settingsSvc.Config().War })
	if _, err := warSvc.LoadRuleset(ctx); err != nil {
		t.Fatal(err)
	}

	webApp := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "web"+web.HeadFrom(r.Context()))
	})
	assets, err := siteassets.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	authSvc := auth.New(st, settingsSvc.Config, key.PublicString())
	srv := httptest.NewUnstartedServer(NewHandler(Deps{
		Settings: settingsSvc,
		Key:      key,
		Store:    st,
		Auth:     authSvc,
		War:      warSvc,
		Version:  "test",
		Web:      webApp,
		Assets:   assets,
		Warnings: []string{"test warning"},
	}))
	if listener != nil {
		_ = srv.Listener.Close()
		srv.Listener = listener
	}
	srv.Start()
	t.Cleanup(srv.Close)
	return &testServer{Server: srv, key: key, store: st, war: warSvc, auth: authSvc, settings: settingsSvc, dataDir: dir}
}

// result is the part of a response the tests check; call has already
// read and closed the body.
type result struct {
	StatusCode int
	Header     http.Header
}

// call sends a JSON request and decodes a JSON response into out.
func (ts *testServer) call(t *testing.T, method, path, token string, body, out any) result {
	t.Helper()
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, ts.URL+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatalf("%s %s: decode: %v", method, path, err)
		}
	}
	return result{StatusCode: resp.StatusCode, Header: resp.Header}
}

// player signs like the Godot launcher: RSA, PKCS #1 v1.5 over SHA-256.
type player struct {
	priv *rsa.PrivateKey
	pem  string
}

var testRSA = func() *rsa.PrivateKey {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	return k
}()

func newPlayer(t *testing.T) player {
	t.Helper()
	return playerWithKey(t, testRSA)
}

// newPlayerKey returns a player with a key of their own.
func newPlayerKey(t *testing.T) player {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return playerWithKey(t, k)
}

func playerWithKey(t *testing.T, k *rsa.PrivateKey) player {
	t.Helper()
	der, err := x509.MarshalPKIXPublicKey(&k.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return player{priv: k, pem: string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))}
}

// fingerprint returns the player's key fingerprint.
func (p player) fingerprint(t *testing.T) string {
	t.Helper()
	der, err := x509.MarshalPKIXPublicKey(&p.priv.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}

func (p player) signed(t *testing.T, ts *testServer) SignedRequest {
	t.Helper()
	var ch Challenge
	if resp := ts.call(t, "POST", "/api/v1/auth/challenge", "", ChallengeRequest{PublicKey: p.pem}, &ch); resp.StatusCode != http.StatusOK {
		t.Fatalf("challenge: %d", resp.StatusCode)
	}
	now := time.Now().Unix()
	digest := sha256.Sum256([]byte(auth.LoginMessage(ts.key.PublicString(), ch.Nonce, now)))
	sig, err := rsa.SignPKCS1v15(rand.Reader, p.priv, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return SignedRequest{Nonce: ch.Nonce, Timestamp: now, Signature: base64.StdEncoding.EncodeToString(sig)}
}

func TestManifestAndRuleset(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)

	var m Manifest
	ts.call(t, "GET", "/.well-known/libretroopers.json", "", nil, &m)
	if m.Name != "Test Galaxy" || m.ServerKey != ts.key.PublicString() || !m.Registration.Valid() {
		t.Errorf("manifest = %+v", m)
	}
	if m.Ruleset.Version != "0.1.0" || m.Ruleset.Url != "/ruleset/0.1.0.zip" || m.RequiredMods == nil {
		t.Errorf("manifest ruleset = %+v, mods = %v", m.Ruleset, m.RequiredMods)
	}

	resp, err := http.Get(ts.URL + m.Ruleset.Url)
	if err != nil {
		t.Fatal(err)
	}
	archive, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	sum := sha256.Sum256(archive)
	if resp.StatusCode != http.StatusOK || hex.EncodeToString(sum[:]) != m.Ruleset.Sha256 || int64(len(archive)) != m.Ruleset.Size {
		t.Fatalf("download: status %d, %d bytes, hash mismatch=%v", resp.StatusCode, len(archive), hex.EncodeToString(sum[:]) != m.Ruleset.Sha256)
	}
	if resp.Header.Get("Content-Type") != "application/zip" {
		t.Errorf("content type %q", resp.Header.Get("Content-Type"))
	}

	// Revalidation with the ETag costs nothing.
	req, _ := http.NewRequest("GET", ts.URL+m.Ruleset.Url, nil)
	req.Header.Set("If-None-Match", resp.Header.Get("ETag"))
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotModified {
		t.Errorf("revalidate: %d", resp.StatusCode)
	}

	var e Error
	if resp := ts.call(t, "GET", "/ruleset/9.9.9.zip", "", nil, &e); resp.StatusCode != http.StatusNotFound || e.Error != "not_found" {
		t.Errorf("old version: %d %+v", resp.StatusCode, e)
	}
}

func TestLauncherFlow(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	p := newPlayer(t)

	var e Error
	resp := ts.call(t, "POST", "/api/v1/auth/verify", "", p.signed(t, ts), &e)
	if resp.StatusCode != http.StatusNotFound || e.Error != "not_registered" || e.Details == nil || (*e.Details)["registration"] != "open" {
		t.Fatalf("verify before register: %d %+v", resp.StatusCode, e)
	}

	s := p.signed(t, ts)
	var sess Session
	resp = ts.call(t, "POST", "/api/v1/auth/register", "", RegisterRequest{Nonce: s.Nonce, Timestamp: s.Timestamp, Signature: s.Signature, Name: "Vale"}, &sess)
	if resp.StatusCode != http.StatusOK || sess.Token == "" || sess.Player.Name != "Vale" || !sess.Player.Probation {
		t.Fatalf("register: %d %+v", resp.StatusCode, sess)
	}

	var login Session
	if resp := ts.call(t, "POST", "/api/v1/auth/verify", "", p.signed(t, ts), &login); resp.StatusCode != http.StatusOK {
		t.Fatalf("verify: %d", resp.StatusCode)
	}

	var me Profile
	if resp := ts.call(t, "GET", "/api/v1/me", login.Token, nil, &me); resp.StatusCode != http.StatusOK || me.Id != sess.Player.Id || me.Progress.Level != 1 {
		t.Fatalf("me: %d %+v", resp.StatusCode, me)
	}

	if resp := ts.call(t, "POST", "/api/v1/auth/logout", login.Token, nil, nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("logout: %d", resp.StatusCode)
	}
	resp = ts.call(t, "GET", "/api/v1/me", login.Token, nil, &e)
	if resp.StatusCode != http.StatusUnauthorized || e.Error != "unauthorized" || resp.Header.Get("WWW-Authenticate") == "" {
		t.Fatalf("me after logout: %d %+v", resp.StatusCode, e)
	}
}

func TestApprovalFlow(t *testing.T) {
	ts := newTestServer(t, config.RegistrationApproval)
	p := newPlayer(t)
	s := p.signed(t, ts)
	var pending PendingApproval
	resp := ts.call(t, "POST", "/api/v1/auth/register", "", RegisterRequest{Nonce: s.Nonce, Timestamp: s.Timestamp, Signature: s.Signature, Name: "Vale"}, &pending)
	if resp.StatusCode != http.StatusAccepted || pending.Status != "pending_approval" || len(pending.PlayerId) != 32 {
		t.Fatalf("register: %d %+v", resp.StatusCode, pending)
	}
	var e Error
	if resp := ts.call(t, "POST", "/api/v1/auth/verify", "", p.signed(t, ts), &e); resp.StatusCode != http.StatusForbidden || e.Error != "pending_approval" {
		t.Fatalf("verify: %d %+v", resp.StatusCode, e)
	}
}

func TestAuthErrors(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	var e Error

	if resp := ts.call(t, "POST", "/api/v1/auth/challenge", "", ChallengeRequest{PublicKey: "nope"}, &e); resp.StatusCode != http.StatusBadRequest || e.Error != "invalid_key" {
		t.Errorf("bad key: %d %+v", resp.StatusCode, e)
	}
	if resp := ts.call(t, "POST", "/api/v1/auth/challenge", "", map[string]string{}, &e); resp.StatusCode != http.StatusBadRequest || e.Error != "invalid_request" {
		t.Errorf("missing key: %d %+v", resp.StatusCode, e)
	}
	if resp := ts.call(t, "POST", "/api/v1/auth/verify", "", SignedRequest{Nonce: "x", Timestamp: 1, Signature: "eA=="}, &e); resp.StatusCode != http.StatusUnauthorized || e.Error != "challenge_expired" {
		t.Errorf("unknown nonce: %d %+v", resp.StatusCode, e)
	}

	resp, err := http.Post(ts.URL+"/api/v1/auth/challenge", "application/json", strings.NewReader(`{"public_key": "`+strings.Repeat("A", MaxBodyBytes)+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("huge body: %d", resp.StatusCode)
	}

	p := newPlayer(t)
	for i := 0; i < auth.ChallengesPerIP; i++ {
		ts.call(t, "POST", "/api/v1/auth/challenge", "", ChallengeRequest{PublicKey: p.pem}, nil)
	}
	r := ts.call(t, "POST", "/api/v1/auth/challenge", "", ChallengeRequest{PublicKey: p.pem}, &e)
	if r.StatusCode != http.StatusTooManyRequests || e.Error != "rate_limited" || r.Header.Get("Retry-After") == "" {
		t.Errorf("rate limit: %d %+v retry-after=%q", r.StatusCode, e, r.Header.Get("Retry-After"))
	}
}

func TestWar(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	ctx := context.Background()

	var ws WarState
	if resp := ts.call(t, "GET", "/api/v1/war", "", nil, &ws); resp.StatusCode != http.StatusOK {
		t.Fatalf("war: %d", resp.StatusCode)
	}
	if len(ws.Planets) != 10 || len(ws.Factions) != 3 || len(ws.SupplyLines) != 12 || ws.TickMinutes != 5 || ws.RulesetVersion != "0.1.0" {
		t.Fatalf("war = %d planets, %d factions, %d lines, tick %d, ruleset %q", len(ws.Planets), len(ws.Factions), len(ws.SupplyLines), ws.TickMinutes, ws.RulesetVersion)
	}
	if ws.DefenseEvents == nil || ws.MajorOrders == nil {
		t.Error("empty lists should be [] not null")
	}
	if len(ws.Biomes) != 5 || len(ws.MissionTypes) != 3 || ws.Enlisted != 0 {
		t.Errorf("war = %d biomes, %d mission types, %d enlisted", len(ws.Biomes), len(ws.MissionTypes), ws.Enlisted)
	}
	for _, f := range ws.Factions {
		if f.Description == nil {
			t.Errorf("faction %s has no description", f.Id)
		}
	}
	// Each sector belongs to the faction holding most of its planets;
	// a tie leaves it without one.
	owners := map[string]string{}
	for _, sec := range ws.Sectors {
		owners[sec.Id] = deref(sec.Owner)
	}
	if owners["haven"] != "coalition" || owners["dustway"] != "brood" || owners["cinder"] != "lattice" {
		t.Errorf("sector owners = %v", owners)
	}
	coalition := "coalition"
	if _, err := ts.war.SetPlanet(ctx, "test", "rime", war.PlanetChange{Owner: &coalition}); err != nil {
		t.Fatal(err)
	}
	if _, err := ts.war.SetPlanet(ctx, "test", "kiln", war.PlanetChange{Owner: &coalition}); err != nil {
		t.Fatal(err)
	}
	var tied WarState
	ts.call(t, "GET", "/api/v1/war", "", nil, &tied)
	for _, sec := range tied.Sectors {
		if sec.Id == "cinder" && sec.Owner != nil {
			t.Errorf("cinder is 2–2, but has owner %s", *sec.Owner)
		}
	}

	ts.register(t, newPlayer(t), "Rookie", "")
	ts.call(t, "GET", "/api/v1/war", "", nil, &ws)
	if ws.Enlisted != 1 {
		t.Errorf("enlisted = %d after one registration", ws.Enlisted)
	}
	for _, p := range ws.Planets {
		if p.Id == "ochre" && (p.Owner != "brood" || p.Liberation != 20 || len(p.MissionTypes) != 2 || p.Sector != "dustway") {
			t.Errorf("ochre = %+v", p)
		}
	}

	lib := 64.0
	if _, err := ts.war.SetPlanet(ctx, "test", "ochre", war.PlanetChange{Liberation: &lib}); err != nil {
		t.Fatal(err)
	}
	ts.call(t, "GET", "/api/v1/war", "", nil, &ws)
	for _, p := range ws.Planets {
		if p.Id == "ochre" && p.Liberation != 64 {
			t.Errorf("edit not visible: %+v", p)
		}
	}

	now := time.Now().UTC()
	if _, err := ts.store.DB.ExecContext(ctx, `INSERT INTO war_history (tick, planet_id, liberation, owner_faction, recorded_at) VALUES (1, 'ochre', 21, 'brood', ?)`, now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	var h PlanetHistory
	if resp := ts.call(t, "GET", "/api/v1/war/history?planet=ochre", "", nil, &h); resp.StatusCode != http.StatusOK || len(h.Points) != 1 || h.Points[0].Liberation != 21 {
		t.Fatalf("history: %d %+v", resp.StatusCode, h)
	}
	var e Error
	if resp := ts.call(t, "GET", "/api/v1/war/history?planet=atlantis", "", nil, &e); resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown planet: %d", resp.StatusCode)
	}
	if resp := ts.call(t, "GET", "/api/v1/war/history", "", nil, &e); resp.StatusCode != http.StatusBadRequest || e.Error != "invalid_request" {
		t.Errorf("missing planet: %d %+v", resp.StatusCode, e)
	}
	if resp := ts.call(t, "GET", "/api/v1/war/history?planet=ochre&from=yesterday", "", nil, &e); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("bad time: %d", resp.StatusCode)
	}
}

func TestHealthzAndWebFallback(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)

	for path, want := range map[string]string{
		"/healthz":    "ok\n",
		"/":           "web",
		"/admin/wars": "web",
	} {
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !strings.HasPrefix(string(body), want) {
			t.Errorf("%s: %d %q, want %q", path, resp.StatusCode, body, want)
		}
	}
}
