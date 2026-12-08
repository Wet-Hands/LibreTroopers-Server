package clans

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"path/filepath"
	"testing"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/config"
	"github.com/wet-hands/libretroopers-server/internal/store"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

type fixture struct {
	t    *testing.T
	st   *store.Store
	svc  *Service
	max  int
	ctx  context.Context
	clan Clan
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, config.Database{Driver: config.DriverSQLite, DSN: filepath.Join(t.TempDir(), "galaxy.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, st: st, max: 50, ctx: ctx}
	f.svc = New(st, func() int { return f.max })
	return f
}

func (f *fixture) player(id string) Actor {
	f.t.Helper()
	if err := f.st.CreatePlayer(f.ctx, db.CreatePlayerParams{ID: id, Name: id, Status: "active", CreatedAt: time.Now()}); err != nil {
		f.t.Fatal(err)
	}
	return Actor{PlayerID: id}
}

func (f *fixture) reload() Clan {
	f.t.Helper()
	c, err := f.svc.Get(f.ctx, f.clan.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	f.clan = c
	return c
}

func (f *fixture) member(name string) Member {
	f.t.Helper()
	m, ok := f.reload().MemberByPlayer(name)
	if !ok {
		f.t.Fatalf("%s isn't a member", name)
	}
	return m
}

func (f *fixture) rank(name string) Rank {
	f.t.Helper()
	for _, r := range f.reload().Ranks {
		if r.Name == name {
			return r
		}
	}
	f.t.Fatalf("no rank %s", name)
	return Rank{}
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

func TestFoundAndJoin(t *testing.T) {
	f := newFixture(t)
	ana := f.player("ana")
	bo := f.player("bo")
	cy := f.player("cy")

	c, err := f.svc.Found(f.ctx, ana.PlayerID, "coalition", Draft{Name: "  Orion   Rangers ", Tag: "orn", Description: "We hold.", JoinMode: JoinRequest})
	if err != nil {
		t.Fatal(err)
	}
	f.clan = c
	if c.Name != "Orion Rangers" || c.Tag != "ORN" || c.Faction != "coalition" || len(c.Ranks) != 3 || len(c.Members) != 1 {
		t.Fatalf("clan = %+v", c)
	}
	if l, ok := c.Leader(); !ok || l.PlayerID != "ana" {
		t.Fatalf("leader = %+v", l)
	}
	// Names and tags are unique; a player founds or joins one clan.
	if _, err := f.svc.Found(f.ctx, bo.PlayerID, "coalition", Draft{Name: "orion rangers", Tag: "ORX", JoinMode: JoinOpen}); code(err) != "name_taken" {
		t.Errorf("same name: %v", err)
	}
	if _, err := f.svc.Found(f.ctx, bo.PlayerID, "coalition", Draft{Name: "Other", Tag: "Orn", JoinMode: JoinOpen}); code(err) != "tag_taken" {
		t.Errorf("same tag: %v", err)
	}
	if _, err := f.svc.Found(f.ctx, ana.PlayerID, "coalition", Draft{Name: "Second", Tag: "SEC", JoinMode: JoinOpen}); code(err) != "in_clan" {
		t.Errorf("second clan: %v", err)
	}
	for name, d := range map[string]Draft{
		"short name": {Name: "ab", Tag: "AB", JoinMode: JoinOpen},
		"bad tag":    {Name: "Good name", Tag: "A!", JoinMode: JoinOpen},
		"long tag":   {Name: "Good name", Tag: "ABCDEF", JoinMode: JoinOpen},
		"bad mode":   {Name: "Good name", Tag: "GN", JoinMode: "secret"},
	} {
		if _, err := f.svc.Found(f.ctx, bo.PlayerID, "coalition", d); code(err) != "invalid_request" {
			t.Errorf("%s: %v", name, err)
		}
	}

	// By request: Bo asks, Ana accepts.
	joined, err := f.svc.Join(f.ctx, bo.PlayerID, c.ID, "Let me in")
	if err != nil || joined {
		t.Fatalf("request: %v, %v", joined, err)
	}
	reqs, err := f.svc.Requests(f.ctx, ana, c.ID)
	if err != nil || len(reqs) != 1 || reqs[0].Name != "bo" || reqs[0].Message != "Let me in" {
		t.Fatalf("requests = %+v, %v", reqs, err)
	}
	if _, err := f.svc.Requests(f.ctx, cy, c.ID); code(err) != "forbidden" {
		t.Errorf("outsider reads requests: %v", err)
	}
	if err := f.svc.Accept(f.ctx, ana, c.ID, reqs[0].ID); err != nil {
		t.Fatal(err)
	}
	if m := f.member("bo"); f.clan.RankOf(m).Kind != KindMember {
		t.Errorf("bo's rank = %+v", f.clan.RankOf(m))
	}
	if reqs, _ := f.svc.Requests(f.ctx, ana, c.ID); len(reqs) != 0 {
		t.Errorf("request stayed: %+v", reqs)
	}

	// Invite only: joining needs a code, which works whatever the mode.
	if _, err := f.svc.Update(f.ctx, ana, c.ID, Draft{Name: c.Name, Tag: c.Tag, JoinMode: JoinInvite}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Join(f.ctx, cy.PlayerID, c.ID, ""); code(err) != "invite_only" {
		t.Errorf("join invite-only: %v", err)
	}
	inv, err := f.svc.CreateInvite(f.ctx, ana, c.ID, 1, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.JoinWithCode(f.ctx, cy.PlayerID, " "+inv.Code+" "); err != nil {
		t.Fatalf("join with code: %v", err)
	}
	dee := f.player("dee")
	if _, err := f.svc.JoinWithCode(f.ctx, dee.PlayerID, inv.Code); code(err) != "invite_invalid" {
		t.Errorf("used-up code: %v", err)
	}
	// Open, but full.
	if _, err := f.svc.Update(f.ctx, ana, c.ID, Draft{Name: c.Name, Tag: c.Tag, JoinMode: JoinOpen}); err != nil {
		t.Fatal(err)
	}
	f.max = 3
	if _, err := f.svc.Join(f.ctx, dee.PlayerID, c.ID, ""); code(err) != "clan_full" {
		t.Errorf("join a full clan: %v", err)
	}
	f.max = 50
	if joined, err := f.svc.Join(f.ctx, dee.PlayerID, c.ID, ""); err != nil || !joined {
		t.Errorf("join open clan: %v %v", joined, err)
	}
	if len(f.reload().Members) != 4 {
		t.Errorf("members = %+v", f.clan.Members)
	}
}

func TestRanksAndLeaders(t *testing.T) {
	f := newFixture(t)
	ana, bo, cy, dee := f.player("ana"), f.player("bo"), f.player("cy"), f.player("dee")
	c, err := f.svc.Found(f.ctx, ana.PlayerID, "coalition", Draft{Name: "Orion Rangers", Tag: "ORN", JoinMode: JoinOpen})
	if err != nil {
		t.Fatal(err)
	}
	f.clan = c
	for _, p := range []Actor{bo, cy, dee} {
		if _, err := f.svc.Join(f.ctx, p.PlayerID, c.ID, ""); err != nil {
			t.Fatal(err)
		}
	}
	officer := f.rank("Officer")
	if err := f.svc.SetMemberRank(f.ctx, ana, c.ID, f.member("bo").ID, officer.ID); err != nil {
		t.Fatal(err)
	}

	// The officer removes members below them, but can't promote or touch
	// the leader, and can't manage ranks.
	if err := f.svc.RemoveMember(f.ctx, bo, c.ID, f.member("dee").ID); err != nil {
		t.Errorf("officer removes a member: %v", err)
	}
	if err := f.svc.RemoveMember(f.ctx, bo, c.ID, f.member("ana").ID); code(err) != "outranked" {
		t.Errorf("officer removes the leader: %v", err)
	}
	if err := f.svc.SetMemberRank(f.ctx, bo, c.ID, f.member("cy").ID, officer.ID); code(err) != "forbidden" {
		t.Errorf("officer promotes: %v", err)
	}
	if err := f.svc.CreateRank(f.ctx, bo, c.ID, RankDraft{Name: "Recruiter"}); code(err) != "forbidden" {
		t.Errorf("officer creates a rank: %v", err)
	}

	// The leader makes a Captain rank, above Officer, with Manage ranks.
	if err := f.svc.CreateRank(f.ctx, ana, c.ID, RankDraft{Name: "Captain", Color: "#AA3300", Permissions: []Permission{ManageRanks, Recruit}}); err != nil {
		t.Fatal(err)
	}
	captain := f.rank("Captain")
	if err := f.svc.ReorderRanks(f.ctx, ana, c.ID, []int64{captain.ID, officer.ID}); err != nil {
		t.Fatal(err)
	}
	if f.rank("Captain").Position <= f.rank("Officer").Position || f.rank("Leader").Position <= f.rank("Captain").Position {
		t.Fatalf("ranks = %+v", f.clan.Ranks)
	}
	if err := f.svc.SetMemberRank(f.ctx, ana, c.ID, f.member("cy").ID, captain.ID); err != nil {
		t.Fatal(err)
	}
	// The captain manages ranks below theirs, granting only what they have.
	if err := f.svc.SetMemberRank(f.ctx, cy, c.ID, f.member("bo").ID, f.rank("Member").ID); err != nil {
		t.Errorf("captain demotes the officer: %v", err)
	}
	if err := f.svc.UpdateRank(f.ctx, cy, c.ID, officer.ID, RankDraft{Name: "Officer", Permissions: []Permission{Recruit, Remove, EditClan}}); code(err) != "forbidden" {
		t.Errorf("captain grants Edit the clan: %v", err)
	}
	if err := f.svc.UpdateRank(f.ctx, cy, c.ID, officer.ID, RankDraft{Name: "Officer"}); code(err) != "forbidden" {
		t.Errorf("captain takes away Remove members, which they lack: %v", err)
	}
	if err := f.svc.UpdateRank(f.ctx, cy, c.ID, captain.ID, RankDraft{Name: "Big Captain", Permissions: captain.Perms}); code(err) != "outranked" {
		t.Errorf("captain changes their own rank: %v", err)
	}
	if err := f.svc.ReorderRanks(f.ctx, cy, c.ID, []int64{officer.ID, captain.ID}); code(err) != "outranked" {
		t.Errorf("captain moves below the officer... and moves their own rank: %v", err)
	}

	// Deleting a rank moves its members to Member.
	if err := f.svc.SetMemberRank(f.ctx, ana, c.ID, f.member("bo").ID, officer.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.DeleteRank(f.ctx, ana, c.ID, officer.ID); err != nil {
		t.Fatal(err)
	}
	if r := f.reload().RankOf(f.member("bo")); r.Kind != KindMember {
		t.Errorf("bo's rank after deleting Officer = %+v", r)
	}
	if err := f.svc.DeleteRank(f.ctx, ana, c.ID, f.rank("Member").ID); code(err) != "builtin" {
		t.Errorf("deleting the member rank: %v", err)
	}

	// The leader can't leave without handing over; then they can.
	if err := f.svc.Leave(f.ctx, ana.PlayerID); code(err) != "leader" {
		t.Errorf("leader leaves: %v", err)
	}
	if err := f.svc.HandOver(f.ctx, bo, c.ID, f.member("cy").ID); code(err) != "forbidden" {
		t.Errorf("non-leader hands over: %v", err)
	}
	if err := f.svc.HandOver(f.ctx, ana, c.ID, f.member("cy").ID); err != nil {
		t.Fatal(err)
	}
	if l, _ := f.reload().Leader(); l.PlayerID != "cy" || f.clan.RankOf(f.member("ana")).Name != "Captain" {
		t.Fatalf("after handing over: leader %s, ana is %s", l.PlayerID, f.clan.RankOf(f.member("ana")).Name)
	}
	if err := f.svc.Leave(f.ctx, ana.PlayerID); err != nil {
		t.Errorf("ana leaves: %v", err)
	}

	// The leader's account is deleted: the next in rank leads.
	if err := f.st.InTx(f.ctx, func(q *db.Queries) error { return AccountDeleted(f.ctx, q, "cy") }); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.DeletePlayer(f.ctx, "cy"); err != nil {
		t.Fatal(err)
	}
	if l, ok := f.reload().Leader(); !ok || l.PlayerID != "bo" {
		t.Errorf("leader after cy's account went = %+v", l)
	}
	// The last member leaving disbands the clan.
	if err := f.svc.Leave(f.ctx, bo.PlayerID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Get(f.ctx, c.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("clan still there: %v", err)
	}
}

func TestModeratorsAndLogos(t *testing.T) {
	f := newFixture(t)
	ana, bo := f.player("ana"), f.player("bo")
	mod := f.player("mod")
	mod.Moderator = true
	c, err := f.svc.Found(f.ctx, ana.PlayerID, "coalition", Draft{Name: "Rude Name", Tag: "RUDE", JoinMode: JoinOpen})
	if err != nil {
		t.Fatal(err)
	}
	f.clan = c
	if _, err := f.svc.Join(f.ctx, bo.PlayerID, c.ID, ""); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 64, 64))); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetLogo(f.ctx, bo, c.ID, buf.Bytes()); code(err) != "forbidden" {
		t.Errorf("member sets the logo: %v", err)
	}
	if err := f.svc.SetLogo(f.ctx, ana, c.ID, buf.Bytes()); err != nil {
		t.Fatal(err)
	}
	if f.reload().LogoHash == "" {
		t.Error("no logo hash")
	}
	if l, err := f.svc.Logo(f.ctx, c.ID); err != nil || l.ContentType != "image/png" {
		t.Errorf("logo = %v, %v", l.ContentType, err)
	}
	if err := f.svc.SetLogo(f.ctx, ana, c.ID, []byte("<svg/>")); code(err) != "wrong_type" {
		t.Errorf("SVG logo: %v", err)
	}
	var huge bytes.Buffer
	_ = png.Encode(&huge, image.NewRGBA(image.Rect(0, 0, 2000, 10)))
	if err := f.svc.SetLogo(f.ctx, ana, c.ID, huge.Bytes()); code(err) != "invalid_image" {
		t.Errorf("huge logo: %v", err)
	}

	// A moderator renames the clan and removes its logo, but can't set one.
	if _, err := f.svc.Update(f.ctx, mod, c.ID, Draft{Name: "Renamed Clan", Tag: "RNMD", JoinMode: JoinOpen}); err != nil {
		t.Errorf("moderator renames: %v", err)
	}
	if err := f.svc.RemoveLogo(f.ctx, mod, c.ID); err != nil {
		t.Errorf("moderator removes the logo: %v", err)
	}
	if err := f.svc.SetLogo(f.ctx, mod, c.ID, buf.Bytes()); code(err) != "forbidden" {
		t.Errorf("moderator sets a logo: %v", err)
	}
	// Removing the leader passes the clan on.
	if err := f.svc.RemoveMember(f.ctx, mod, c.ID, f.member("ana").ID); err != nil {
		t.Fatal(err)
	}
	if l, _ := f.reload().Leader(); l.PlayerID != "bo" {
		t.Errorf("leader after the moderator removed ana = %s", l.PlayerID)
	}
	// A member can't disband; a moderator can.
	if err := f.svc.Disband(f.ctx, ana, c.ID); code(err) != "forbidden" {
		t.Errorf("former member disbands: %v", err)
	}
	if err := f.svc.Disband(f.ctx, mod, c.ID); err != nil {
		t.Fatal(err)
	}
	entries, err := f.st.ListAudit(f.ctx, 20)
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, e := range entries {
		actions = append(actions, e.Action)
	}
	want := []string{"clan.disband", "clan.moderate.remove", "clan.moderate.logo", "clan.moderate.update", "clan.create"}
	if len(actions) != len(want) {
		t.Fatalf("audit = %v", actions)
	}
	for i := range want {
		if actions[i] != want[i] {
			t.Fatalf("audit = %v, want %v", actions, want)
		}
	}
}
