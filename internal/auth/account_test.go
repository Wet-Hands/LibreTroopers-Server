package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"testing"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/config"
	"github.com/wet-hands/libretroopers-server/internal/roles"
)

// pkce returns a verifier and its S256 challenge.
func pkce(seed string) (verifier, challenge string) {
	verifier = "verifier-" + seed + "-0123456789abcdefghijklmnopqrstuvwxyz"
	sum := sha256.Sum256([]byte(verifier))
	return verifier, base64.RawURLEncoding.EncodeToString(sum[:])
}

func (f *fixture) principal(sess Session) Principal {
	f.t.Helper()
	p, err := f.svc.Authenticate(context.Background(), sess.Token)
	if err != nil {
		f.t.Fatal(err)
	}
	return p
}

func TestReplaceKey(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, config.RegistrationOpen)
	oldKey, newKey := newRSAKey(t), newEd25519Key(t)
	first, _, err := f.register(oldKey, "Vale", "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.svc.Login(ctx, f.signed(oldKey))
	if err != nil {
		t.Fatal(err)
	}

	creds, err := f.svc.AddKey(ctx, f.principal(second), f.signed(newKey), true)
	if err != nil {
		t.Fatal(err)
	}
	parsed, _ := ParsePublicKey(newKey.pem)
	if len(creds.Keys) != 1 || creds.Keys[0].Fingerprint != parsed.Fingerprint() {
		t.Fatalf("keys = %+v", creds.Keys)
	}
	// Other sessions end; the one that replaced the key stays.
	_, err = f.svc.Authenticate(ctx, first.Token)
	wantCode(t, err, "unauthorized")
	f.principal(second)

	_, err = f.svc.Login(ctx, f.signed(oldKey))
	wantCode(t, err, "not_registered")
	login, err := f.svc.Login(ctx, f.signed(newKey))
	if err != nil || login.PlayerID != first.PlayerID {
		t.Fatalf("login with the new key: %+v, %v", login, err)
	}
}

func TestAddKeyInUse(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, config.RegistrationOpen)
	a, b := newEd25519Key(t), newEd25519Key(t)
	sessA, _, err := f.register(a, "Alpha", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.register(b, "Bravo", ""); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.AddKey(ctx, f.principal(sessA), f.signed(b), false)
	wantCode(t, err, "key_in_use")
}

func TestRemoveCredentials(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, config.RegistrationOpen)
	a, b := newEd25519Key(t), newRSAKey(t)
	sess, _, err := f.register(a, "Vale", "")
	if err != nil {
		t.Fatal(err)
	}
	p := f.principal(sess)
	fpA := mustFingerprint(t, a)

	_, err = f.svc.RemoveCredential(ctx, p, CredentialKey, fpA)
	wantCode(t, err, "last_credential")

	if _, err := f.svc.AddKey(ctx, p, f.signed(b), false); err != nil {
		t.Fatal(err)
	}
	creds, err := f.svc.RemoveCredential(ctx, p, CredentialKey, fpA)
	if err != nil {
		t.Fatal(err)
	}
	if len(creds.Keys) != 1 || creds.Keys[0].Fingerprint != mustFingerprint(t, b) {
		t.Fatalf("keys = %+v", creds.Keys)
	}
	_, err = f.svc.RemoveCredential(ctx, p, CredentialPasskey, "bm9wZQ")
	wantCode(t, err, "last_credential")
}

func mustFingerprint(t *testing.T, k testKey) string {
	t.Helper()
	parsed, err := ParsePublicKey(k.pem)
	if err != nil {
		t.Fatal(err)
	}
	return parsed.Fingerprint()
}

func TestDeleteAccount(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, config.RegistrationOpen)
	k := newEd25519Key(t)
	sess, _, err := f.register(k, "Vale", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.DeleteAccount(ctx, f.principal(sess)); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.Authenticate(ctx, sess.Token)
	wantCode(t, err, "unauthorized")
	_, err = f.svc.Login(ctx, f.signed(k))
	wantCode(t, err, "not_registered")
	// The key is free to make a new account.
	if _, _, err := f.register(k, "Vale Again", ""); err != nil {
		t.Fatal(err)
	}
}

func TestLastGMCantDeleteAccount(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, config.RegistrationOpen)
	k := newEd25519Key(t)
	sess, _, err := f.register(k, "Overseer", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := roles.GiveGamemaster(ctx, f.st.Queries, "test", sess.PlayerID, time.Now()); err != nil {
		t.Fatal(err)
	}
	err = f.svc.DeleteAccount(ctx, f.principal(sess))
	if err == nil || err.Error() != "Overseer is the galaxy's last administrator" {
		t.Fatalf("err = %v", err)
	}
}

func TestHandoff(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, config.RegistrationOpen)
	sess, _, err := f.register(newEd25519Key(t), "Vale", "")
	if err != nil {
		t.Fatal(err)
	}
	p := f.principal(sess)
	verifier, challenge := pkce("launcher")

	_, _, err = f.svc.Handoff(ctx, p, challenge, "https://evil.example/cb")
	wantCode(t, err, "invalid_redirect")
	_, _, err = f.svc.Handoff(ctx, p, "short", "http://127.0.0.1:4000/cb")
	wantCode(t, err, "invalid_request")

	code, _, err := f.svc.Handoff(ctx, p, challenge, "http://127.0.0.1:4000/cb")
	if err != nil {
		t.Fatal(err)
	}
	other, _ := pkce("other")
	_, err = f.svc.Redeem(ctx, code, other)
	wantCode(t, err, "invalid_code")

	// A wrong verifier uses the code up.
	code, _, err = f.svc.Handoff(ctx, p, challenge, "http://localhost:4000/cb")
	if err != nil {
		t.Fatal(err)
	}
	launcher, err := f.svc.Redeem(ctx, code, verifier)
	if err != nil {
		t.Fatal(err)
	}
	if launcher.PlayerID != sess.PlayerID || launcher.Token == sess.Token {
		t.Fatalf("launcher session = %+v", launcher)
	}
	_, err = f.svc.Redeem(ctx, code, verifier)
	wantCode(t, err, "invalid_code")

	// Codes expire.
	code, _, _ = f.svc.Handoff(ctx, p, challenge, "http://[::1]:4000/cb")
	f.now = f.now.Add(CodeTTL)
	_, err = f.svc.Redeem(ctx, code, verifier)
	wantCode(t, err, "invalid_code")
}

func TestLoopbackRedirect(t *testing.T) {
	for u, want := range map[string]bool{
		"http://127.0.0.1:5000/callback": true,
		"http://localhost:5000/":         true,
		"http://[::1]:80/cb":             true,
		"http://127.0.0.1:5000/cb#frag":  false,
		"https://127.0.0.1:5000/cb":      false,
		"http://example.com/cb":          false,
		"http://user@127.0.0.1/cb":       false,
		"http://127.0.0.1.example.com/":  false,
		"javascript:alert(1)":            false,
	} {
		if got := LoopbackRedirect(u); got != want {
			t.Errorf("LoopbackRedirect(%q) = %v", u, got)
		}
	}
}

func TestPasskeySetup(t *testing.T) {
	for url, problem := range map[string]bool{
		"https://orion.example.net":  false,
		"http://localhost:8080":      false,
		"http://orion.example.net":   true,
		"https://192.0.2.10":         true,
		"http://127.0.0.1:8080/path": true,
	} {
		cfg := config.Default()
		cfg.Galaxy.PublicURL = url
		ps := PasskeySetupFor(cfg)
		if (ps.Problem != "") != problem {
			t.Errorf("%s: %+v", url, ps)
		}
	}
	cfg := config.Default()
	cfg.Galaxy.PublicURL = "https://orion.example.net:8443"
	if ps := PasskeySetupFor(cfg); ps.RPID != "orion.example.net" || ps.Origin != "https://orion.example.net:8443" {
		t.Errorf("setup = %+v", ps)
	}
}

func TestPasskeysOffByDefault(t *testing.T) {
	f := newFixture(t, config.RegistrationOpen)
	_, _, err := f.svc.PasskeyLoginOptions(context.Background(), "192.0.2.1")
	wantCode(t, err, "passkeys_disabled")
}
