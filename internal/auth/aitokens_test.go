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
	"github.com/wet-hands/libretroopers-server/internal/roles"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

// gm registers a player, gives them the Gamemaster role, and returns
// them with their permissions.
func (f *fixture) gm(name string) (Principal, roles.Access) {
	f.t.Helper()
	ctx := context.Background()
	sess, _, err := f.register(newEd25519Key(f.t), name, "")
	if err != nil {
		f.t.Fatal(err)
	}
	if err := roles.GiveGamemaster(ctx, f.st.Queries, "test", sess.PlayerID, f.now); err != nil {
		f.t.Fatal(err)
	}
	return f.principal(sess), f.access(sess.PlayerID)
}

func (f *fixture) access(playerID string) roles.Access {
	f.t.Helper()
	a, err := roles.Load(context.Background(), f.st.Queries, playerID, f.now)
	if err != nil {
		f.t.Fatal(err)
	}
	return a
}

func TestAITokenLifecycle(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, config.RegistrationOpen)
	gm, gmAccess := f.gm("Ada")

	secret, tok, err := f.svc.CreateAIToken(ctx, gm, gmAccess, "  Claude  ", 30*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(secret, AITokenPrefix) || tok.Name != "Claude" || tok.Scope != ScopeRead || !tok.ExpiresAt.Valid {
		t.Fatalf("token = %q %+v", secret, tok)
	}

	p, got, access, err := f.svc.AuthenticateAIToken(ctx, secret)
	if err != nil {
		t.Fatal(err)
	}
	if p.PlayerID != gm.PlayerID || !access.Admin() || got.ID != tok.ID || !got.LastUsedAt.Valid {
		t.Fatalf("authenticated as %+v, token %+v", p, got)
	}

	// The secret is not a session, and a session is not an AI token.
	if _, err := f.svc.Authenticate(ctx, secret); err == nil {
		t.Fatal("AI token worked as a session")
	}
	_, _, _, err = f.svc.AuthenticateAIToken(ctx, AITokenPrefix+"nope")
	wantCode(t, err, "unauthorized")

	list, err := f.svc.ListAITokens(ctx, gm, gmAccess)
	if err != nil || len(list) != 1 || list[0].ID != tok.ID {
		t.Fatalf("list = %+v, %v", list, err)
	}

	if err := f.svc.RevokeAIToken(ctx, gm, gmAccess, tok.ID); err != nil {
		t.Fatal(err)
	}
	_, _, _, err = f.svc.AuthenticateAIToken(ctx, secret)
	wantCode(t, err, "unauthorized")
	if err := f.svc.RevokeAIToken(ctx, gm, gmAccess, tok.ID); !errors.Is(err, ErrUnknownAIToken) {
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
	gm, gmAccess := f.gm("Ada")

	sess, _, err := f.register(newRSAKey(t), "Bram", "")
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = f.svc.CreateAIToken(ctx, f.principal(sess), f.access(sess.PlayerID), "mine", 0)
	wantCode(t, err, "forbidden")

	_, _, err = f.svc.CreateAIToken(ctx, Principal{PlayerID: players.ConsoleID}, roles.ConsoleAccess(), "console", 0)
	wantCode(t, err, "own_account_required")

	for _, name := range []string{"", "   ", strings.Repeat("x", MaxAITokenName+1), "a\x00b"} {
		_, _, err = f.svc.CreateAIToken(ctx, gm, gmAccess, name, 0)
		wantCode(t, err, "invalid_request")
	}
	_, _, err = f.svc.CreateAIToken(ctx, gm, gmAccess, "long", MaxAITokenExpiry+time.Hour)
	wantCode(t, err, "invalid_request")

	for range MaxAITokensPerAccount {
		if _, _, err := f.svc.CreateAIToken(ctx, gm, gmAccess, "t", 0); err != nil {
			t.Fatal(err)
		}
	}
	_, _, err = f.svc.CreateAIToken(ctx, gm, gmAccess, "one too many", 0)
	wantCode(t, err, "too_many_tokens")
}

// Staff without Administrator see and revoke only their own tokens.
func TestAITokensOfOthers(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, config.RegistrationOpen)
	gm, gmAccess := f.gm("Ada")
	_, gmTok, err := f.svc.CreateAIToken(ctx, gm, gmAccess, "ada's", 0)
	if err != nil {
		t.Fatal(err)
	}

	sess, _, err := f.register(newRSAKey(t), "Bram", "")
	if err != nil {
		t.Fatal(err)
	}
	rs := roles.New(f.st)
	writer, err := rs.Create(ctx, players.ConsoleID, roles.Draft{Name: "Writer", Permissions: []roles.Permission{roles.WritePosts}})
	if err != nil {
		t.Fatal(err)
	}
	if err := rs.Give(ctx, players.ConsoleID, sess.PlayerID, writer.ID, nil); err != nil {
		t.Fatal(err)
	}
	bram, bramAccess := f.principal(sess), f.access(sess.PlayerID)
	secret, bramTok, err := f.svc.CreateAIToken(ctx, bram, bramAccess, "bram's", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, a, err := f.svc.AuthenticateAIToken(ctx, secret); err != nil || a.Admin() || !a.Has(roles.WritePosts) {
		t.Fatalf("bram's token: %v, admin %v", err, a.Admin())
	}

	list, err := f.svc.ListAITokens(ctx, bram, bramAccess)
	if err != nil || len(list) != 1 || list[0].ID != bramTok.ID {
		t.Fatalf("bram sees %+v, %v", list, err)
	}
	if err := f.svc.RevokeAIToken(ctx, bram, bramAccess, gmTok.ID); !errors.Is(err, ErrUnknownAIToken) {
		t.Fatalf("bram revoked ada's token: %v", err)
	}
	if list, _ := f.svc.ListAITokens(ctx, gm, gmAccess); len(list) != 2 {
		t.Fatalf("administrator sees %d tokens", len(list))
	}
	if err := f.svc.RevokeAIToken(ctx, gm, gmAccess, bramTok.ID); err != nil {
		t.Fatal(err)
	}
}

func TestAITokenStopsWorking(t *testing.T) {
	ctx := context.Background()

	t.Run("expired", func(t *testing.T) {
		f := newFixture(t, config.RegistrationOpen)
		gm, access := f.gm("Ada")
		secret, _, err := f.svc.CreateAIToken(ctx, gm, access, "short", 24*time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		f.now = f.now.Add(25 * time.Hour)
		_, _, _, err = f.svc.AuthenticateAIToken(ctx, secret)
		wantCode(t, err, "unauthorized")
	})

	t.Run("owner no longer staff", func(t *testing.T) {
		f := newFixture(t, config.RegistrationOpen)
		gm, access := f.gm("Ada")
		secret, _, err := f.svc.CreateAIToken(ctx, gm, access, "claude", 0)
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
		_, _, _, err = f.svc.AuthenticateAIToken(ctx, secret)
		wantCode(t, err, "forbidden")
	})

	t.Run("owner banned", func(t *testing.T) {
		f := newFixture(t, config.RegistrationOpen)
		gm, access := f.gm("Ada")
		secret, _, err := f.svc.CreateAIToken(ctx, gm, access, "claude", 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.st.CreateBan(ctx, db.CreateBanParams{Subject: gm.PlayerID, Source: "local", Category: "other", CreatedAt: f.now, ExpiresAt: sql.NullTime{}}); err != nil {
			t.Fatal(err)
		}
		_, _, _, err = f.svc.AuthenticateAIToken(ctx, secret)
		wantCode(t, err, "banned")
	})
}
