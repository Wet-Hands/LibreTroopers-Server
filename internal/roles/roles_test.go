package roles

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/config"
	"github.com/wet-hands/libretroopers-server/internal/store"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

type fixture struct {
	t   *testing.T
	st  *store.Store
	svc *Service
	now *time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	st, err := store.Open(context.Background(), config.Database{Driver: config.DriverSQLite, DSN: filepath.Join(t.TempDir(), "galaxy.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	svc := New(st)
	svc.now = func() time.Time { return now }
	return &fixture{t: t, st: st, svc: svc, now: &now}
}

func (f *fixture) player(id string) string {
	f.t.Helper()
	if err := f.st.CreatePlayer(context.Background(), db.CreatePlayerParams{ID: id, Name: id, Status: "active", CreatedAt: *f.now}); err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *fixture) role(name string, perms ...Permission) Role {
	f.t.Helper()
	r, err := f.svc.Create(context.Background(), ConsoleID, Draft{Name: name, Permissions: perms, Public: true})
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

func (f *fixture) give(actor, player string, r Role) error {
	return f.svc.Give(context.Background(), actor, player, r.ID, nil)
}

func (f *fixture) access(id string) Access {
	f.t.Helper()
	a, err := f.svc.Access(context.Background(), id)
	if err != nil {
		f.t.Fatal(err)
	}
	return a
}

func (f *fixture) gamemaster() Role {
	f.t.Helper()
	r, err := f.st.GetBuiltinRole(context.Background(), BuiltinGamemaster)
	if err != nil {
		f.t.Fatal(err)
	}
	return decode(r)
}

func code(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

func TestBuiltinRoles(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	list, _, err := f.svc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Name != "Gamemaster" || !list[0].Has(Administrator) || list[1].Name != "Everyone" || !slices.Contains(list[1].Perms, FoundClans) {
		t.Fatalf("built-in roles = %+v", list)
	}
	// Every player can found clans, through Everyone, and nothing more.
	p := f.access(f.player("p"))
	if !p.Has(FoundClans) || p.Has(ManageRoles) || p.Staff() || p.Rank != 0 {
		t.Errorf("a new player's access = %+v", p.Permissions())
	}
	// The console and the command line can do everything.
	for _, id := range []string{ConsoleID, CommandLine} {
		if a := f.access(id); !a.Admin() || !a.Has(ManageWar) {
			t.Errorf("%s can't do everything", id)
		}
	}

	gm := f.gamemaster()
	if err := f.svc.Delete(ctx, ConsoleID, gm.ID); code(err) != "builtin" {
		t.Errorf("deleting Gamemaster: %v", err)
	}
	if _, err := f.svc.Update(ctx, ConsoleID, gm.ID, Draft{Name: "Overseer", Permissions: []Permission{ViewAudit}}); code(err) != "invalid_request" {
		t.Errorf("taking Administrator from Gamemaster: %v", err)
	}
	if r, err := f.svc.Update(ctx, ConsoleID, gm.ID, Draft{Name: "Overseer", Color: "#AA0000", Permissions: []Permission{Administrator}, Public: true}); err != nil || r.Name != "Overseer" || r.Color != "#aa0000" {
		t.Errorf("renaming Gamemaster: %+v, %v", r, err)
	}
	everyone := list[1]
	if _, err := f.svc.Update(ctx, ConsoleID, everyone.ID, Draft{Name: "x", Permissions: []Permission{Administrator}}); code(err) != "invalid_request" {
		t.Errorf("Administrator for everyone: %v", err)
	}
	if r, err := f.svc.Update(ctx, ConsoleID, everyone.ID, Draft{Name: "Renamed", Permissions: []Permission{WritePosts}}); err != nil || r.Name != "Everyone" || !slices.Equal(r.Perms, []Permission{WritePosts}) {
		t.Errorf("everyone's permissions: %+v, %v", r, err)
	}
	if err := f.give(ConsoleID, "p", everyone); code(err) != "invalid_request" {
		t.Errorf("giving Everyone: %v", err)
	}
}

func TestRolesAreRanked(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.player("admin")
	f.player("mod")
	f.player("helper")
	f.player("other")
	if err := f.give(ConsoleID, "admin", f.gamemaster()); err != nil {
		t.Fatal(err)
	}
	// Created bottom-up: each new role goes just above Everyone.
	helper := f.role("Helper", WritePosts)
	mod := f.role("Moderator", ManageRoles, BanPlayers, WritePosts)
	if err := f.svc.Reorder(ctx, "admin", []int64{f.gamemaster().ID, mod.ID, helper.ID}); err != nil {
		t.Fatal(err)
	}
	if err := f.give("admin", "mod", mod); err != nil {
		t.Fatal(err)
	}
	if a := f.access("mod"); !a.Has(BanPlayers) || a.Has(ManageWar) || !a.Staff() {
		t.Fatalf("moderator's access = %v", a.Permissions())
	}

	// A moderator manages roles below theirs, for players below them...
	if err := f.give("mod", "helper", helper); err != nil {
		t.Errorf("mod gives Helper: %v", err)
	}
	if err := f.svc.Take(ctx, "mod", "helper", helper.ID); err != nil {
		t.Errorf("mod takes Helper: %v", err)
	}
	// ...but not their own role, nor higher ones, nor for their equals.
	if err := f.give("mod", "other", mod); code(err) != "outranked" {
		t.Errorf("mod gives Moderator: %v", err)
	}
	if err := f.give("mod", "other", f.gamemaster()); code(err) != "outranked" {
		t.Errorf("mod gives Gamemaster: %v", err)
	}
	if _, err := f.svc.Update(ctx, "mod", mod.ID, Draft{Name: "Mod", Permissions: mod.Perms}); code(err) != "outranked" {
		t.Errorf("mod edits Moderator: %v", err)
	}
	if err := f.give("admin", "other", mod); err != nil {
		t.Fatal(err)
	}
	if err := f.give("mod", "other", helper); code(err) != "outranked" {
		t.Errorf("mod gives a role to another moderator: %v", err)
	}

	// No escalation: a role can only carry permissions its maker has, and
	// a moderator can't give out a lower role holding permissions they lack.
	if _, err := f.svc.Create(ctx, "mod", Draft{Name: "Sneaky", Permissions: []Permission{ManageWar}}); code(err) != "forbidden" {
		t.Errorf("mod grants Run the war: %v", err)
	}
	if _, err := f.svc.Create(ctx, "mod", Draft{Name: "Sneaky", Permissions: []Permission{Administrator}}); code(err) != "forbidden" {
		t.Errorf("mod grants Administrator: %v", err)
	}
	warden := f.role("Warden", ManageWar) // made by the console, ranked lowest
	if err := f.give("mod", "mod", warden); code(err) != "forbidden" {
		t.Errorf("mod gives themselves Warden: %v", err)
	}
	if _, err := f.svc.Update(ctx, "mod", warden.ID, Draft{Name: "Warden", Permissions: nil}); code(err) != "forbidden" {
		t.Errorf("mod takes Run the war from Warden: %v", err)
	}
	// What they can do: make a role below theirs with their permissions.
	scribe, err := f.svc.Create(ctx, "mod", Draft{Name: "Scribe", Permissions: []Permission{WritePosts}})
	if err != nil {
		t.Fatalf("mod creates Scribe: %v", err)
	}
	if err := f.give("mod", "helper", scribe); err != nil {
		t.Errorf("mod gives Scribe: %v", err)
	}

	// Reordering: a moderator can't move roles at or above theirs.
	list, _, _ := f.svc.List(ctx)
	var ids []int64
	for _, r := range list {
		if r.Role.Builtin != BuiltinEveryone {
			ids = append(ids, r.ID)
		}
	}
	slices.Reverse(ids) // Gamemaster to the bottom
	if err := f.svc.Reorder(ctx, "mod", ids); code(err) != "outranked" {
		t.Errorf("mod moves Gamemaster: %v", err)
	}

	// Bans and account changes need the actor to outrank the target.
	if a := f.access("mod"); a.Outranks(f.access("other")) || !a.Outranks(f.access("helper")) || a.Outranks(f.access("admin")) {
		t.Error("moderators outrank the wrong players")
	}
	if a := f.access("admin"); a.Outranks(f.access("admin")) || !a.Outranks(f.access("mod")) {
		t.Error("administrators outrank the wrong players")
	}
}

func TestAdministratorsStay(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.player("a")
	f.player("b")
	gm := f.gamemaster()
	if err := f.give(ConsoleID, "a", gm); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Take(ctx, ConsoleID, "a", gm.ID); code(err) != "last_administrator" {
		t.Errorf("taking the last administrator's role: %v", err)
	}
	if err := f.give("a", "b", gm); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Take(ctx, "a", "a", gm.ID); code(err) != "own_account" {
		t.Errorf("taking Administrator from yourself: %v", err)
	}
	if err := f.svc.Take(ctx, "a", "b", gm.ID); err != nil {
		t.Errorf("taking another administrator's role: %v", err)
	}
	// A second role with Administrator: taking it away from the only
	// holder of both still leaves them Gamemaster.
	boss := f.role("Boss", Administrator)
	if err := f.give("a", "a", boss); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Delete(ctx, "a", boss.ID); err != nil {
		t.Errorf("deleting a redundant admin role: %v", err)
	}
	until := f.now.Add(time.Hour)
	if err := f.svc.Give(ctx, "a", "b", gm.ID, &until); code(err) != "invalid_request" {
		t.Errorf("Administrator until a date: %v", err)
	}
}

func TestTerms(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.player("p")
	admiral := f.role("Fleet Admiral")
	until := f.now.Add(30 * 24 * time.Hour)
	if err := f.svc.Give(ctx, ConsoleID, "p", admiral.ID, &until); err != nil {
		t.Fatal(err)
	}
	if a := f.access("p"); len(a.Roles) != 1 || a.Roles[0].Name != "Fleet Admiral" || a.Rank != admiral.Position {
		t.Fatalf("during the term: %+v", a.Roles)
	}
	*f.now = until.Add(time.Second)
	if a := f.access("p"); len(a.Roles) != 0 || a.Rank != 0 {
		t.Fatalf("after the term: %+v", a.Roles)
	}
	past := f.now.Add(-time.Hour)
	if err := f.svc.Give(ctx, ConsoleID, "p", admiral.ID, &past); code(err) != "invalid_request" {
		t.Errorf("a term already over: %v", err)
	}
	// Giving it again starts a new term.
	if err := f.svc.Give(ctx, ConsoleID, "p", admiral.ID, nil); err != nil || len(f.access("p").Roles) != 1 {
		t.Errorf("a new term: %v", err)
	}
}

func TestDrafts(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.role("Officer")
	for name, d := range map[string]Draft{
		"no name":            {Name: "  "},
		"long name":          {Name: "abcdefghijklmnopqrstuvwxyz1234567"},
		"bad color":          {Name: "x", Color: "red"},
		"unknown permission": {Name: "x", Permissions: []Permission{"fly"}},
	} {
		if _, err := f.svc.Create(ctx, ConsoleID, d); code(err) != "invalid_request" {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := f.svc.Create(ctx, ConsoleID, Draft{Name: "OFFICER"}); code(err) != "name_taken" {
		t.Errorf("a taken name: %v", err)
	}
	if err := f.svc.Give(ctx, ConsoleID, "nobody", f.gamemaster().ID, nil); code(err) != "not_found" {
		t.Errorf("giving to nobody: %v", err)
	}
	if _, err := f.svc.Update(ctx, ConsoleID, 999, Draft{Name: "x"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("updating nothing: %v", err)
	}
}
