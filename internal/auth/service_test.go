package auth

import (
	"context"
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/admin"
	"github.com/wet-hands/libretroopers-server/internal/config"
	"github.com/wet-hands/libretroopers-server/internal/players"
	"github.com/wet-hands/libretroopers-server/internal/roles"
	"github.com/wet-hands/libretroopers-server/internal/store"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

const testServerKey = "ed25519:test-server-key"

// testKey is a player key that signs the way the launcher does.
type testKey struct {
	pem  string
	sign func(msg []byte) []byte
}

var rsaKey = func() *rsa.PrivateKey {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	return k
}()

func newRSAKey(t *testing.T) testKey {
	t.Helper()
	k := rsaKey
	der, err := x509.MarshalPKIXPublicKey(&k.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return testKey{
		pem: string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})),
		sign: func(msg []byte) []byte {
			digest := sha256.Sum256(msg)
			sig, err := rsa.SignPKCS1v15(rand.Reader, k, crypto.SHA256, digest[:])
			if err != nil {
				t.Fatal(err)
			}
			return sig
		},
	}
}

func newEd25519Key(t *testing.T) testKey {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return testKey{
		pem:  string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})),
		sign: func(msg []byte) []byte { return ed25519.Sign(priv, msg) },
	}
}

type fixture struct {
	t   *testing.T
	svc *Service
	st  *store.Store
	now time.Time
}

func newFixture(t *testing.T, mode string) *fixture {
	t.Helper()
	st, err := store.Open(context.Background(), config.Database{Driver: config.DriverSQLite, DSN: filepath.Join(t.TempDir(), "galaxy.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Galaxy.Registration = mode
	f := &fixture{t: t, st: st, now: time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)}
	f.svc = New(st, func() config.Config { return cfg }, testServerKey)
	f.svc.now = func() time.Time { return f.now }
	return f
}

// signed requests a challenge for k and signs it.
func (f *fixture) signed(k testKey) Signed {
	f.t.Helper()
	ch, err := f.svc.NewChallenge("192.0.2.1", k.pem)
	if err != nil {
		f.t.Fatal(err)
	}
	ts := f.now.Unix()
	sig := k.sign([]byte(LoginMessage(testServerKey, ch.Nonce, ts)))
	return Signed{Nonce: ch.Nonce, Timestamp: ts, Signature: base64.StdEncoding.EncodeToString(sig)}
}

func (f *fixture) register(k testKey, name, invite string) (Session, bool, error) {
	return f.svc.Register(context.Background(), "192.0.2.1", Registration{Signed: f.signed(k), Name: name, InviteCode: invite})
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("want auth error %q, got %v", code, err)
	}
	if e.Code != code {
		t.Fatalf("want code %q, got %q (%s)", code, e.Code, e.Message)
	}
}

func TestOpenRegistrationAndLogin(t *testing.T) {
	for name, key := range map[string]func(*testing.T) testKey{"rsa": newRSAKey, "ed25519": newEd25519Key} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			f := newFixture(t, config.RegistrationOpen)
			k := key(t)

			_, err := f.svc.Login(ctx, f.signed(k))
			wantCode(t, err, "not_registered")

			sess, pending, err := f.register(k, "  Ranger Vale ", "")
			if err != nil || pending {
				t.Fatalf("register: pending=%v err=%v", pending, err)
			}
			p, err := f.svc.Authenticate(ctx, sess.Token)
			if err != nil {
				t.Fatal(err)
			}
			prof, err := players.GetProfile(ctx, f.st, p.PlayerID)
			if err != nil {
				t.Fatal(err)
			}
			if prof.Name != "Ranger Vale" || !prof.OnProbation() || prof.Level != 1 {
				t.Errorf("profile = %+v", prof)
			}

			_, _, err = f.register(k, "Again", "")
			wantCode(t, err, "already_registered")

			login, err := f.svc.Login(ctx, f.signed(k))
			if err != nil {
				t.Fatal(err)
			}
			if login.PlayerID != p.PlayerID || login.Token == sess.Token {
				t.Errorf("login = %+v", login)
			}

			if err := f.svc.Logout(ctx, login.Token); err != nil {
				t.Fatal(err)
			}
			_, err = f.svc.Authenticate(ctx, login.Token)
			wantCode(t, err, "unauthorized")
		})
	}
}

func TestChallengeRules(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, config.RegistrationOpen)
	k := newRSAKey(t)
	if _, _, err := f.register(k, "Vale", ""); err != nil {
		t.Fatal(err)
	}

	t.Run("nonce is single use", func(t *testing.T) {
		sg := f.signed(k)
		if _, err := f.svc.Login(ctx, sg); err != nil {
			t.Fatal(err)
		}
		_, err := f.svc.Login(ctx, sg)
		wantCode(t, err, "challenge_expired")
	})
	t.Run("challenge expires", func(t *testing.T) {
		sg := f.signed(k)
		f.now = f.now.Add(ChallengeTTL)
		_, err := f.svc.Login(ctx, sg)
		wantCode(t, err, "challenge_expired")
	})
	t.Run("signature for another galaxy", func(t *testing.T) {
		ch, err := f.svc.NewChallenge("192.0.2.1", k.pem)
		if err != nil {
			t.Fatal(err)
		}
		sig := k.sign([]byte(LoginMessage("ed25519:some-other-galaxy", ch.Nonce, f.now.Unix())))
		_, err = f.svc.Login(ctx, Signed{Nonce: ch.Nonce, Timestamp: f.now.Unix(), Signature: base64.StdEncoding.EncodeToString(sig)})
		wantCode(t, err, "invalid_signature")
	})
	t.Run("someone else's challenge", func(t *testing.T) {
		other := newEd25519Key(t)
		ch, err := f.svc.NewChallenge("192.0.2.1", k.pem)
		if err != nil {
			t.Fatal(err)
		}
		sig := other.sign([]byte(LoginMessage(testServerKey, ch.Nonce, f.now.Unix())))
		_, err = f.svc.Login(ctx, Signed{Nonce: ch.Nonce, Timestamp: f.now.Unix(), Signature: base64.StdEncoding.EncodeToString(sig)})
		wantCode(t, err, "invalid_signature")
	})
	t.Run("clock skew", func(t *testing.T) {
		ch, err := f.svc.NewChallenge("192.0.2.1", k.pem)
		if err != nil {
			t.Fatal(err)
		}
		ts := f.now.Add(-10 * time.Minute).Unix()
		sig := k.sign([]byte(LoginMessage(testServerKey, ch.Nonce, ts)))
		_, err = f.svc.Login(ctx, Signed{Nonce: ch.Nonce, Timestamp: ts, Signature: base64.StdEncoding.EncodeToString(sig)})
		wantCode(t, err, "invalid_timestamp")
	})
	t.Run("bad key", func(t *testing.T) {
		_, err := f.svc.NewChallenge("192.0.2.1", "-----BEGIN PUBLIC KEY-----\nAAAA\n-----END PUBLIC KEY-----")
		wantCode(t, err, "invalid_key")
	})
	t.Run("small RSA key", func(t *testing.T) {
		small, err := rsa.GenerateKey(rand.Reader, 1024)
		if err != nil {
			t.Fatal(err)
		}
		der, _ := x509.MarshalPKIXPublicKey(&small.PublicKey)
		_, err = f.svc.NewChallenge("192.0.2.1", string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})))
		wantCode(t, err, "invalid_key")
	})
	t.Run("challenge rate limit", func(t *testing.T) {
		for i := 0; i < ChallengesPerIP; i++ {
			if _, err := f.svc.NewChallenge("198.51.100.7", k.pem); err != nil {
				t.Fatal(err)
			}
		}
		_, err := f.svc.NewChallenge("198.51.100.7", k.pem)
		wantCode(t, err, "rate_limited")
		if _, err := f.svc.NewChallenge("198.51.100.8", k.pem); err != nil {
			t.Fatal("other addresses should not be limited")
		}
	})
}

func TestSessionExpiry(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, config.RegistrationOpen)
	sess, _, err := f.register(newRSAKey(t), "Vale", "")
	if err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(24 * time.Hour)
	_, err = f.svc.Authenticate(ctx, sess.Token)
	wantCode(t, err, "unauthorized")
}

func TestInviteRegistration(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, config.RegistrationInvite)
	if err := f.st.CreateInvite(ctx, db.CreateInviteParams{Code: "orion-123", CreatedBy: "cli", UsesLeft: 1, CreatedAt: f.now}); err != nil {
		t.Fatal(err)
	}

	_, _, err := f.register(newRSAKey(t), "Vale", "")
	wantCode(t, err, "invite_required")
	_, _, err = f.register(newRSAKey(t), "Vale", "wrong")
	wantCode(t, err, "invite_invalid")

	if _, _, err := f.register(newRSAKey(t), "Vale", "orion-123"); err != nil {
		t.Fatal(err)
	}
	_, _, err = f.register(newEd25519Key(t), "Second", "orion-123")
	wantCode(t, err, "invite_invalid") // used up
}

func TestApprovalRegistration(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, config.RegistrationApproval)
	k := newRSAKey(t)

	sess, pending, err := f.register(k, "Vale", "")
	if err != nil || !pending || sess.PlayerID == "" || sess.Token != "" {
		t.Fatalf("session=%+v pending=%v err=%v", sess, pending, err)
	}
	_, err = f.svc.Login(ctx, f.signed(k))
	wantCode(t, err, "pending_approval")

	if _, err := f.st.SetPlayerStatus(ctx, db.SetPlayerStatusParams{Status: players.StatusActive, ID: sess.PlayerID}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Login(ctx, f.signed(k)); err != nil {
		t.Fatal(err)
	}
}

func TestOIDCModeNeedsProvider(t *testing.T) {
	f := newFixture(t, config.RegistrationOIDC)
	_, _, err := f.register(newRSAKey(t), "Vale", "")
	wantCode(t, err, "provider_required")
}

func TestRegistrationRateLimit(t *testing.T) {
	f := newFixture(t, config.RegistrationOpen)
	for i := 0; i < 5; i++ {
		if _, _, err := f.register(newEd25519Key(t), "Player", ""); err != nil {
			t.Fatal(err)
		}
	}
	_, _, err := f.register(newEd25519Key(t), "Player", "")
	wantCode(t, err, "rate_limited")
	var e *Error
	if errors.As(err, &e); e.Status != http.StatusTooManyRequests || e.RetryAfter <= 0 {
		t.Errorf("error = %+v", e)
	}
	f.now = f.now.Add(time.Hour)
	if _, _, err := f.register(newEd25519Key(t), "Player", ""); err != nil {
		t.Fatalf("limit should reset after an hour: %v", err)
	}
}

func TestBans(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, config.RegistrationOpen)
	k := newRSAKey(t)
	sess, _, err := f.register(k, "Vale", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.st.CreateBan(ctx, db.CreateBanParams{Subject: sess.PlayerID, Source: "local", Category: "cheating", CreatedAt: f.now}); err != nil {
		t.Fatal(err)
	}

	_, err = f.svc.Authenticate(ctx, sess.Token)
	wantCode(t, err, "banned")
	if _, err := f.st.GetSession(ctx, db.GetSessionParams{TokenHash: hashToken(sess.Token), Now: f.now}); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("ban should end sessions, got %v", err)
	}
	_, err = f.svc.Login(ctx, f.signed(k))
	wantCode(t, err, "banned")

	// A ban from a subscribed list only blocks if the subscription says so.
	other := newEd25519Key(t)
	otherKey, _ := ParsePublicKey(other.pem)
	if err := f.st.CreateBan(ctx, db.CreateBanParams{Subject: otherKey.Fingerprint(), Source: "https://other.example/api/v1/banlist.json", Category: "griefing", CreatedAt: f.now}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.DB.ExecContext(ctx, `INSERT INTO ban_list_subscriptions (list_url, list_key, policy) VALUES ('https://other.example/api/v1/banlist.json', 'k', 'flag')`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.register(other, "Flagged", ""); err != nil {
		t.Fatalf("flag-only list should not block: %v", err)
	}
	if _, err := f.st.DB.ExecContext(ctx, `UPDATE ban_list_subscriptions SET policy = 'block'`); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.Login(ctx, f.signed(other))
	wantCode(t, err, "banned")
	var e *Error
	errors.As(err, &e)
	if e.Details["source"] != "https://other.example/api/v1/banlist.json" {
		t.Errorf("details = %v", e.Details)
	}
}

func TestGMAddedByFingerprintClaimsOnFirstLogin(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, config.RegistrationInvite)
	k := newEd25519Key(t)
	key, _ := ParsePublicKey(k.pem)
	gm, err := admin.New(f.st).AddGM(ctx, "cli", key.Fingerprint())
	if err != nil {
		t.Fatal(err)
	}

	// No invite needed: the key already belongs to an account.
	sess, _, err := f.register(k, "Overseer", "")
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.svc.Authenticate(ctx, sess.Token)
	if err != nil {
		t.Fatal(err)
	}
	access, err := roles.Load(ctx, f.st.Queries, p.PlayerID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !access.Admin() || p.PlayerID != gm.ID {
		t.Errorf("principal = %+v, want GM %s", p, gm.ID)
	}
	prof, err := players.GetProfile(ctx, f.st, p.PlayerID)
	if err != nil {
		t.Fatal(err)
	}
	if prof.Name != "Overseer" || prof.OnProbation() {
		t.Errorf("profile = %+v", prof)
	}
}

func TestLoginMessage(t *testing.T) {
	got := LoginMessage("ed25519:abc", "n0nce", 1796600000)
	want := "LibreTroopers login v1\nserver_key: ed25519:abc\nnonce: n0nce\ntimestamp: 1796600000"
	if got != want {
		t.Fatalf("got %q", got)
	}
}
