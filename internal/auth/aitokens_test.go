package auth

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/config"
	"github.com/wet-hands/libretroopers-server/internal/players"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

// gm registers a player and makes them a GM.
func (f *fixture) gm(name string) Principal {
	f.t.Helper()
	sess, _, err := f.register(newEd25519Key(f.t), name, "")
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.st.SetPlayerRole(context.Background(), db.SetPlayerRoleParams{Role: players.RoleGM, ID: sess.PlayerID}); err != nil {
		f.t.Fatal(err)
	}
	return f.principal(sess)
}

func TestAITokenLifecycle(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, config.RegistrationOpen)
	gm := f.gm("Ada")

	secret, tok, err := f.svc.CreateAIToken(ctx, gm, "  Claude  ", 30*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(secret, AITokenPrefix) || tok.Name != "Claude" || tok.Scope != ScopeRead || !tok.ExpiresAt.Valid {
		t.Fatalf("token = %q %+v", secret, tok)
	}

	p, got, err := f.svc.AuthenticateAIToken(ctx, secret)
	if err != nil {
		t.Fatal(err)
	}
	if p.PlayerID != gm.PlayerID || !p.IsGM() || got.ID != tok.ID || !got.LastUsedAt.Valid {
		t.Fatalf("authenticated as %+v, token %+v", p, got)
	}

	// The secret is not a session, and a session is not an AI token.
	if _, err := f.svc.Authenticate(ctx, secret); err == nil {
		t.Fatal("AI token worked as a session")
	}
	_, _, err = f.svc.AuthenticateAIToken(ctx, AITokenPrefix+"nope")
	wantCode(t, err, "unauthorized")

	list, err := f.svc.ListAITokens(ctx)
	if err != nil || len(list) != 1 || list[0].ID != tok.ID {
		t.Fatalf("list = %+v, %v", list, err)
	}

	if err := f.svc.RevokeAIToken(ctx, gm.PlayerID, tok.ID); err != nil {
		t.Fatal(err)
	}
	_, _, err = f.svc.AuthenticateAIToken(ctx, secret)
	wantCode(t, err, "unauthorized")
	if err := f.svc.RevokeAIToken(ctx, gm.PlayerID, tok.ID); !errors.Is(err, ErrUnknownAIToken) {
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
	gm := f.gm("Ada")

	sess, _, err := f.register(newRSAKey(t), "Bram", "")
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = f.svc.CreateAIToken(ctx, f.principal(sess), "mine", 0)
	wantCode(t, err, "forbidden")

	_, _, err = f.svc.CreateAIToken(ctx, Principal{PlayerID: players.ConsoleID, Role: players.RoleGM}, "console", 0)
	wantCode(t, err, "own_account_required")

	for _, name := range []string{"", "   ", strings.Repeat("x", MaxAITokenName+1), "a\x00b"} {
		_, _, err = f.svc.CreateAIToken(ctx, gm, name, 0)
		wantCode(t, err, "invalid_request")
	}
	_, _, err = f.svc.CreateAIToken(ctx, gm, "long", MaxAITokenExpiry+time.Hour)
	wantCode(t, err, "invalid_request")

	for range MaxAITokensPerGM {
		if _, _, err := f.svc.CreateAIToken(ctx, gm, "t", 0); err != nil {
			t.Fatal(err)
		}
	}
	_, _, err = f.svc.CreateAIToken(ctx, gm, "one too many", 0)
	wantCode(t, err, "too_many_tokens")
}

func TestAITokenStopsWorking(t *testing.T) {
	ctx := context.Background()

	t.Run("expired", func(t *testing.T) {
		f := newFixture(t, config.RegistrationOpen)
		secret, _, err := f.svc.CreateAIToken(ctx, f.gm("Ada"), "short", 24*time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		f.now = f.now.Add(25 * time.Hour)
		_, _, err = f.svc.AuthenticateAIToken(ctx, secret)
		wantCode(t, err, "unauthorized")
	})

	t.Run("owner no longer a GM", func(t *testing.T) {
		f := newFixture(t, config.RegistrationOpen)
		gm := f.gm("Ada")
		secret, _, err := f.svc.CreateAIToken(ctx, gm, "claude", 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.st.SetPlayerRole(ctx, db.SetPlayerRoleParams{Role: players.RolePlayer, ID: gm.PlayerID}); err != nil {
			t.Fatal(err)
		}
		_, _, err = f.svc.AuthenticateAIToken(ctx, secret)
		wantCode(t, err, "forbidden")
	})

	t.Run("owner banned", func(t *testing.T) {
		f := newFixture(t, config.RegistrationOpen)
		gm := f.gm("Ada")
		secret, _, err := f.svc.CreateAIToken(ctx, gm, "claude", 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.st.CreateBan(ctx, db.CreateBanParams{Subject: gm.PlayerID, Source: "local", Category: "other", CreatedAt: f.now, ExpiresAt: sql.NullTime{}}); err != nil {
			t.Fatal(err)
		}
		_, _, err = f.svc.AuthenticateAIToken(ctx, secret)
		wantCode(t, err, "banned")
	})
}
