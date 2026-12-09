package api

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/admin"
	"github.com/wet-hands/libretroopers-server/internal/config"
)

// consoleToken returns a session for the server console account, as
// `admin link` makes.
func (ts *testServer) consoleToken(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	if err := admin.New(ts.store).EnsureConsole(ctx); err != nil {
		t.Fatal(err)
	}
	sess, err := ts.auth.IssueGMSession(ctx, admin.ConsoleID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return sess.Token
}

// register registers p and returns the account ID, and the session
// token when the galaxy let them straight in.
func (ts *testServer) register(t *testing.T, p player, name, invite string) (string, string) {
	t.Helper()
	s := p.signed(t, ts)
	req := RegisterRequest{Nonce: s.Nonce, Timestamp: s.Timestamp, Signature: s.Signature, Name: name}
	if invite != "" {
		req.InviteCode = &invite
	}
	var out struct {
		Token    string `json:"token"`
		Player   Profile
		PlayerID string `json:"player_id"`
		Error    string `json:"error"`
	}
	resp := ts.call(t, "POST", "/api/v1/auth/register", "", req, &out)
	switch resp.StatusCode {
	case http.StatusOK:
		return out.Player.Id, out.Token
	case http.StatusAccepted:
		return out.PlayerID, ""
	}
	t.Fatalf("register %s: %d %s", name, resp.StatusCode, out.Error)
	return "", ""
}

// login logs p in and returns the session token.
func (ts *testServer) login(t *testing.T, p player) string {
	t.Helper()
	var sess Session
	if resp := ts.call(t, "POST", "/api/v1/auth/verify", "", p.signed(t, ts), &sess); resp.StatusCode != http.StatusOK {
		t.Fatalf("login: %d", resp.StatusCode)
	}
	return sess.Token
}

func TestAdminNeedsGM(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	_, token := ts.register(t, newPlayer(t), "Vale", "")

	var e Error
	if resp := ts.call(t, "GET", "/api/v1/admin/overview", "", nil, &e); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("no token: %d %+v", resp.StatusCode, e)
	}
	for _, path := range []string{"/api/v1/admin/overview", "/api/v1/admin/players", "/api/v1/admin/galaxy", "/api/v1/admin/settings", "/api/v1/admin/audit"} {
		if resp := ts.call(t, "GET", path, token, nil, &e); resp.StatusCode != http.StatusForbidden || e.Error != "forbidden" {
			t.Errorf("player %s: %d %+v", path, resp.StatusCode, e)
		}
	}
	if resp := ts.call(t, "PUT", "/api/v1/admin/war/paused", token, PauseRequest{Paused: true}, &e); resp.StatusCode != http.StatusForbidden {
		t.Errorf("player pause: %d", resp.StatusCode)
	}
}

func TestAdminOverview(t *testing.T) {
	ts := newTestServer(t, config.RegistrationApproval)
	gm := ts.consoleToken(t)
	ts.register(t, newPlayerKey(t), "Waiting", "")

	var o AdminOverview
	if resp := ts.call(t, "GET", "/api/v1/admin/overview", gm, nil, &o); resp.StatusCode != http.StatusOK {
		t.Fatalf("overview: %d", resp.StatusCode)
	}
	if o.GalaxyName != "Test Galaxy" || o.Registration != "approval" || o.Players.Pending != 1 || o.Players.Gms != 0 ||
		o.Me.Id != admin.ConsoleID || o.War.Planets != 10 || o.Ruleset.Version != "0.1.0" || o.Ruleset.Edited ||
		!o.Ruleset.Editable || len(o.Warnings) != 1 || o.OverriddenSettings == nil {
		t.Errorf("overview = %+v", o)
	}
}

func TestAdminPlayers(t *testing.T) {
	ts := newTestServer(t, config.RegistrationApproval)
	console := ts.consoleToken(t)

	alice, bob, carol := newPlayerKey(t), newPlayerKey(t), newPlayerKey(t)
	aliceFP, _ := ts.register(t, alice, "Alice", "")
	bobFP, _ := ts.register(t, bob, "Bob", "")
	carolFP, _ := ts.register(t, carol, "Carol", "")

	var list AdminPlayerList
	if resp := ts.call(t, "GET", "/api/v1/admin/players?status=pending", console, nil, &list); resp.StatusCode != http.StatusOK || len(list.Players) != 3 {
		t.Fatalf("pending: %d %+v", resp.StatusCode, list)
	}
	for _, p := range list.Players {
		if p.Id == admin.ConsoleID {
			t.Error("the console account is listed")
		}
	}

	// Approve Alice; she can log in.
	var ap AdminPlayer
	if resp := ts.call(t, "POST", "/api/v1/admin/players/"+aliceFP+"/approve", console, nil, &ap); resp.StatusCode != http.StatusOK || ap.Status != "active" || ap.Name != "Alice" {
		t.Fatalf("approve: %d %+v", resp.StatusCode, ap)
	}
	var e Error
	if resp := ts.call(t, "POST", "/api/v1/admin/players/"+aliceFP+"/approve", console, nil, &e); resp.StatusCode != http.StatusConflict || e.Error != "not_pending" {
		t.Errorf("approve twice: %d %+v", resp.StatusCode, e)
	}
	aliceToken := ts.login(t, alice)

	// Reject Bob: his account is gone and he can register again.
	if resp := ts.call(t, "POST", "/api/v1/admin/players/"+bobFP+"/reject", console, nil, nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("reject: %d", resp.StatusCode)
	}
	if resp := ts.call(t, "POST", "/api/v1/admin/players/"+bobFP+"/approve", console, nil, &e); resp.StatusCode != http.StatusNotFound {
		t.Errorf("approve rejected: %d %+v", resp.StatusCode, e)
	}
	if resp := ts.call(t, "POST", "/api/v1/admin/players/"+aliceFP+"/reject", console, nil, &e); resp.StatusCode != http.StatusConflict {
		t.Errorf("reject active: %d %+v", resp.StatusCode, e)
	}

	// Give Alice the Gamemaster role. Her session gains the panel at once.
	if resp := ts.call(t, "GET", "/api/v1/admin/overview", aliceToken, nil, &e); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("alice before GM: %d", resp.StatusCode)
	}
	gmRole := itoa(ts.roleID(t, console, "Gamemaster"))
	if resp := ts.call(t, "PUT", "/api/v1/admin/players/"+aliceFP+"/roles/"+gmRole, console, GiveRoleRequest{}, &ap); resp.StatusCode != http.StatusOK || len(ap.Roles) != 1 || ap.Roles[0].Name != "Gamemaster" {
		t.Fatalf("make GM: %d %+v", resp.StatusCode, ap)
	}
	if resp := ts.call(t, "GET", "/api/v1/admin/overview", aliceToken, nil, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("alice as GM: %d", resp.StatusCode)
	}
	// Gamemaster has Administrator, so it can't be given until a date.
	soon := time.Now().Add(time.Hour)
	if resp := ts.call(t, "PUT", "/api/v1/admin/players/"+carolFP+"/roles/"+gmRole, aliceToken, GiveRoleRequest{ExpiresAt: &soon}, &e); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("Gamemaster with an end date: %d %+v", resp.StatusCode, e)
	}
	if resp := ts.call(t, "PUT", "/api/v1/admin/players/"+carolFP+"/roles/"+gmRole, aliceToken, GiveRoleRequest{}, &ap); resp.StatusCode != http.StatusOK || len(ap.Roles) != 1 {
		t.Fatalf("make carol GM: %d %+v", resp.StatusCode, ap)
	}
	if resp := ts.call(t, "DELETE", "/api/v1/admin/players/"+carolFP+"/roles/"+gmRole, aliceToken, nil, &ap); resp.StatusCode != http.StatusOK || len(ap.Roles) != 0 {
		t.Fatalf("take carol's GM: %d %+v", resp.StatusCode, ap)
	}

	// Nobody can take Administrator from themselves, and the last
	// administrator stays.
	if resp := ts.call(t, "DELETE", "/api/v1/admin/players/"+aliceFP+"/roles/"+gmRole, aliceToken, nil, &e); resp.StatusCode != http.StatusConflict || e.Error != "last_administrator" && e.Error != "own_account" {
		t.Errorf("demote self: %d %+v", resp.StatusCode, e)
	}
	if resp := ts.call(t, "DELETE", "/api/v1/admin/players/"+aliceFP+"/roles/"+gmRole, console, nil, &e); resp.StatusCode != http.StatusConflict || e.Error != "last_administrator" {
		t.Errorf("demote last GM: %d %+v", resp.StatusCode, e)
	}

	// A GM by fingerprint, before their first login.
	newFP := strings.Repeat("ab", 32)
	if resp := ts.call(t, "POST", "/api/v1/admin/gms", aliceToken, KeyRequest{Fingerprint: newFP}, &ap); resp.StatusCode != http.StatusOK || ap.LoggedIn || len(ap.Roles) != 1 || ap.Roles[0].Name != "Gamemaster" ||
		len(ap.Keys) != 1 || ap.Keys[0].Fingerprint != newFP || ap.Keys[0].Claimed {
		t.Errorf("GM by fingerprint: %d %+v", resp.StatusCode, ap)
	}
	if resp := ts.call(t, "POST", "/api/v1/admin/gms", aliceToken, KeyRequest{Fingerprint: "not-a-fingerprint"}, &e); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("GM by bad fingerprint: %d %+v", resp.StatusCode, e)
	}
	if resp := ts.call(t, "PUT", "/api/v1/admin/players/"+strings.Repeat("cd", 32)+"/roles/"+gmRole, aliceToken, GiveRoleRequest{}, &e); resp.StatusCode != http.StatusNotFound {
		t.Errorf("role for an unknown account: %d %+v", resp.StatusCode, e)
	}

	// Ban Carol: her session ends and she can't log in. Giving her a role
	// didn't approve her: approving does.
	if resp := ts.call(t, "POST", "/api/v1/admin/players/"+carolFP+"/approve", aliceToken, nil, &ap); resp.StatusCode != http.StatusOK {
		t.Fatalf("approve carol: %d", resp.StatusCode)
	}
	carolToken := ts.login(t, carol)
	reason := "aimbot"
	if resp := ts.call(t, "PUT", "/api/v1/admin/players/"+carolFP+"/ban", aliceToken, BanRequest{Category: "cheating", Reason: &reason}, &ap); resp.StatusCode != http.StatusOK || ap.Ban == nil || ap.Ban.Reason != "aimbot" {
		t.Fatalf("ban: %d %+v", resp.StatusCode, ap)
	}
	if resp := ts.call(t, "GET", "/api/v1/me", carolToken, nil, nil); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("banned session: %d", resp.StatusCode)
	}
	if resp := ts.call(t, "POST", "/api/v1/auth/verify", "", carol.signed(t, ts), &e); resp.StatusCode != http.StatusForbidden {
		t.Errorf("banned login: %d %+v", resp.StatusCode, e)
	}
	if resp := ts.call(t, "PUT", "/api/v1/admin/players/"+aliceFP+"/ban", aliceToken, BanRequest{Category: "other"}, &e); resp.StatusCode != http.StatusConflict {
		t.Errorf("ban self: %d %+v", resp.StatusCode, e)
	}
	if resp := ts.call(t, "PUT", "/api/v1/admin/players/"+carolFP+"/ban", aliceToken, BanRequest{Category: "rude"}, &e); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("bad category: %d %+v", resp.StatusCode, e)
	}
	var o AdminOverview
	ts.call(t, "GET", "/api/v1/admin/overview", aliceToken, nil, &o)
	if o.Players.Banned != 1 || o.Players.Gms != 2 {
		t.Errorf("counts = %+v", o.Players)
	}
	if resp := ts.call(t, "DELETE", "/api/v1/admin/players/"+carolFP+"/ban", aliceToken, nil, nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("unban: %d", resp.StatusCode)
	}
	ts.login(t, carol)
	if resp := ts.call(t, "DELETE", "/api/v1/admin/players/"+carolFP+"/ban", aliceToken, nil, &e); resp.StatusCode != http.StatusNotFound {
		t.Errorf("unban twice: %d %+v", resp.StatusCode, e)
	}

	// Everything is in the audit log, with names.
	var page AuditPage
	if resp := ts.call(t, "GET", "/api/v1/admin/audit?limit=3", aliceToken, nil, &page); resp.StatusCode != http.StatusOK || len(page.Entries) != 3 || page.NextBefore == nil {
		t.Fatalf("audit: %d %+v", resp.StatusCode, page)
	}
	if page.Entries[0].Action != "ban.delete" && page.Entries[0].Action != "player.unban" {
		t.Errorf("newest audit entry = %+v", page.Entries[0])
	}
	if page.Entries[0].ActorName == nil || *page.Entries[0].ActorName != "Alice" {
		t.Errorf("actor name = %v", page.Entries[0].ActorName)
	}
	var older AuditPage
	ts.call(t, "GET", "/api/v1/admin/audit?limit=500&before="+strconv.FormatInt(*page.NextBefore, 10), aliceToken, nil, &older)
	if len(older.Entries) == 0 || older.Entries[0].Id >= page.Entries[2].Id || older.NextBefore != nil {
		t.Errorf("older page: %+v", older)
	}
}

func TestAdminInvites(t *testing.T) {
	ts := newTestServer(t, config.RegistrationInvite)
	gm := ts.consoleToken(t)

	uses, hours := 2, 24
	var inv Invite
	if resp := ts.call(t, "POST", "/api/v1/admin/invites", gm, InviteRequest{Uses: &uses, ExpiresInHours: &hours}, &inv); resp.StatusCode != http.StatusCreated || inv.UsesLeft != 2 || inv.ExpiresAt == nil || len(inv.Code) != 9 {
		t.Fatalf("create: %d %+v", resp.StatusCode, inv)
	}
	ts.register(t, newPlayerKey(t), "Invited", inv.Code)

	var list InviteList
	ts.call(t, "GET", "/api/v1/admin/invites", gm, nil, &list)
	if len(list.Invites) != 1 || list.Invites[0].UsesLeft != 1 {
		t.Errorf("list: %+v", list)
	}
	if resp := ts.call(t, "DELETE", "/api/v1/admin/invites/"+inv.Code, gm, nil, nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete: %d", resp.StatusCode)
	}
	var e Error
	if resp := ts.call(t, "DELETE", "/api/v1/admin/invites/"+inv.Code, gm, nil, &e); resp.StatusCode != http.StatusNotFound {
		t.Errorf("delete twice: %d %+v", resp.StatusCode, e)
	}
	zero := 0
	if resp := ts.call(t, "POST", "/api/v1/admin/invites", gm, InviteRequest{Uses: &zero}, &e); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("zero uses: %d %+v", resp.StatusCode, e)
	}
}

func TestAdminGalaxy(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	gm := ts.consoleToken(t)

	var g AdminGalaxy
	if resp := ts.call(t, "GET", "/api/v1/admin/galaxy", gm, nil, &g); resp.StatusCode != http.StatusOK || len(g.Planets) != 10 || len(g.Sectors) != 3 || len(g.Biomes) != 5 || len(g.SupplyLines) != 12 {
		t.Fatalf("galaxy: %d %d planets", resp.StatusCode, len(g.Planets))
	}

	// A new sector, then a new planet in it, linked to harbor.
	if resp := ts.call(t, "PUT", "/api/v1/admin/galaxy/sectors/frontier", gm, NamedDefinition{Name: "Frontier"}, &g); resp.StatusCode != http.StatusOK || len(g.Sectors) != 4 {
		t.Fatalf("put sector: %d", resp.StatusCode)
	}
	links := []string{"harbor"}
	lib := 40.0
	def := PlanetDefinition{Name: "Outpost", Sector: "frontier", Biome: "ice", Owner: "brood", Liberation: &lib, Position: Position{X: 10, Y: -50}, Links: &links}
	if resp := ts.call(t, "PUT", "/api/v1/admin/galaxy/planets/outpost", gm, def, &g); resp.StatusCode != http.StatusOK {
		t.Fatalf("put planet: %d", resp.StatusCode)
	}
	if len(g.Planets) != 11 || len(g.SupplyLines) != 13 || !g.Ruleset.Edited || g.Ruleset.Version != "0.1.0-gm.2" || g.Ruleset.Base == nil || g.Ruleset.Base.Version != "0.1.0" {
		t.Fatalf("after put: %d planets, %d lines, ruleset %+v", len(g.Planets), len(g.SupplyLines), g.Ruleset)
	}

	// Launchers see the new version, and can download it.
	var m Manifest
	ts.call(t, "GET", "/.well-known/libretroopers.json", "", nil, &m)
	if m.Ruleset.Version != "0.1.0-gm.2" {
		t.Errorf("manifest ruleset = %+v", m.Ruleset)
	}
	resp, err := http.Get(ts.URL + m.Ruleset.Url)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("download edited ruleset: %d", resp.StatusCode)
	}
	var ws WarState
	ts.call(t, "GET", "/api/v1/war", "", nil, &ws)
	found := false
	for _, p := range ws.Planets {
		if p.Id == "outpost" {
			found = p.Owner == "brood" && p.Liberation == 40 && p.Sector == "frontier"
		}
	}
	if !found || ws.RulesetVersion != "0.1.0-gm.2" {
		t.Errorf("war after adding outpost: %+v", ws.Planets)
	}
	if _, err := os.Stat(filepath.Join(ts.dataDir, "ruleset", "galaxy.json")); err != nil {
		t.Errorf("edit not saved: %v", err)
	}

	// The live war state of a planet.
	owner := "coalition"
	var ap AdminPlanet
	if resp := ts.call(t, "PATCH", "/api/v1/admin/war/planets/outpost", gm, PlanetStateChange{Owner: &owner}, &ap); resp.StatusCode != http.StatusOK || ap.Owner != "coalition" || ap.StartOwner != "brood" {
		t.Errorf("set state: %d %+v", resp.StatusCode, ap)
	}

	var e Error
	// A broken edit is refused and changes nothing.
	bad := def
	bad.Biome = "lava"
	if resp := ts.call(t, "PUT", "/api/v1/admin/galaxy/planets/outpost", gm, bad, &e); resp.StatusCode != http.StatusUnprocessableEntity || e.Error != "invalid_ruleset" || e.Details == nil {
		t.Errorf("bad biome: %d %+v", resp.StatusCode, e)
	}
	// A sector with planets can't go.
	if resp := ts.call(t, "DELETE", "/api/v1/admin/galaxy/sectors/frontier", gm, nil, &e); resp.StatusCode != http.StatusConflict || e.Error != "in_use" {
		t.Errorf("delete used sector: %d %+v", resp.StatusCode, e)
	}
	if resp := ts.call(t, "DELETE", "/api/v1/admin/galaxy/planets/atlantis", gm, nil, &e); resp.StatusCode != http.StatusNotFound {
		t.Errorf("delete unknown planet: %d %+v", resp.StatusCode, e)
	}

	// Remove the planet and its sector.
	if resp := ts.call(t, "DELETE", "/api/v1/admin/galaxy/planets/outpost", gm, nil, &g); resp.StatusCode != http.StatusOK || len(g.Planets) != 10 || len(g.SupplyLines) != 12 {
		t.Fatalf("delete planet: %d", resp.StatusCode)
	}
	if resp := ts.call(t, "DELETE", "/api/v1/admin/galaxy/sectors/frontier", gm, nil, &g); resp.StatusCode != http.StatusOK || g.Ruleset.Version != "0.1.0-gm.4" {
		t.Fatalf("delete sector: %d %+v", resp.StatusCode, g.Ruleset)
	}
	if resp := ts.call(t, "PUT", "/api/v1/admin/galaxy/biomes/swamp", gm, NamedDefinition{Name: "Swamp"}, &g); resp.StatusCode != http.StatusOK || len(g.Biomes) != 6 {
		t.Fatalf("put biome: %d", resp.StatusCode)
	}
	if resp := ts.call(t, "DELETE", "/api/v1/admin/galaxy/biomes/ice", gm, nil, &e); resp.StatusCode != http.StatusConflict {
		t.Errorf("delete used biome: %d %+v", resp.StatusCode, e)
	}

	// Back to the configured ruleset.
	if resp := ts.call(t, "POST", "/api/v1/admin/galaxy/reset", gm, nil, &g); resp.StatusCode != http.StatusOK || g.Ruleset.Edited || g.Ruleset.Version != "0.1.0" || len(g.Biomes) != 5 {
		t.Fatalf("reset: %d %+v", resp.StatusCode, g.Ruleset)
	}
	if _, err := os.Stat(filepath.Join(ts.dataDir, "ruleset")); !os.IsNotExist(err) {
		t.Errorf("edited copy left behind: %v", err)
	}
}

func TestAdminWarAndSettings(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	gm := ts.consoleToken(t)

	if resp := ts.call(t, "PUT", "/api/v1/admin/war/paused", gm, PauseRequest{Paused: true}, nil); resp.StatusCode != http.StatusConflict {
		t.Fatalf("pause before the start: %d", resp.StatusCode)
	}
	if resp := ts.call(t, "POST", "/api/v1/admin/war/start", gm, nil, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("start: %d", resp.StatusCode)
	}
	if resp := ts.call(t, "PUT", "/api/v1/admin/war/paused", gm, PauseRequest{Paused: true}, nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("pause: %d", resp.StatusCode)
	}
	var ws WarState
	ts.call(t, "GET", "/api/v1/war", "", nil, &ws)
	if !ws.Paused {
		t.Error("war not paused")
	}

	var list AdminSettings
	if resp := ts.call(t, "GET", "/api/v1/admin/settings", gm, nil, &list); resp.StatusCode != http.StatusOK || len(list.Settings) == 0 || len(list.Config) == 0 {
		t.Fatalf("settings: %d %+v", resp.StatusCode, list)
	}
	for _, c := range list.Config {
		if strings.Contains(c.Key, "dsn") {
			t.Errorf("config shows %s", c.Key)
		}
	}

	var st AdminSetting
	if resp := ts.call(t, "PUT", "/api/v1/admin/settings/galaxy.name", gm, SettingValue{Value: "Renamed"}, &st); resp.StatusCode != http.StatusOK || st.Value != "Renamed" || !st.Overridden || st.ConfigValue != "Test Galaxy" {
		t.Fatalf("set name: %d %+v", resp.StatusCode, st)
	}
	var m Manifest
	ts.call(t, "GET", "/.well-known/libretroopers.json", "", nil, &m)
	if m.Name != "Renamed" {
		t.Errorf("manifest name = %q", m.Name)
	}
	if resp := ts.call(t, "PUT", "/api/v1/admin/settings/war.turn_hours", gm, SettingValue{Value: 1.5}, &st); resp.StatusCode != http.StatusOK {
		t.Fatalf("set turn length: %d", resp.StatusCode)
	}
	ts.call(t, "GET", "/api/v1/war", "", nil, &ws)
	if ws.TurnHours != 1.5 {
		t.Errorf("turn hours = %v", ws.TurnHours)
	}

	var e Error
	if resp := ts.call(t, "PUT", "/api/v1/admin/settings/galaxy.registration", gm, SettingValue{Value: "everyone"}, &e); resp.StatusCode != http.StatusBadRequest || e.Error != "invalid_value" {
		t.Errorf("bad enum: %d %+v", resp.StatusCode, e)
	}
	if resp := ts.call(t, "PUT", "/api/v1/admin/settings/server.listen", gm, SettingValue{Value: ":1"}, &e); resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown key: %d %+v", resp.StatusCode, e)
	}

	if resp := ts.call(t, "DELETE", "/api/v1/admin/settings/galaxy.name", gm, nil, &st); resp.StatusCode != http.StatusOK || st.Value != "Test Galaxy" || st.Overridden {
		t.Fatalf("reset name: %d %+v", resp.StatusCode, st)
	}
	var o AdminOverview
	ts.call(t, "GET", "/api/v1/admin/overview", gm, nil, &o)
	if len(o.OverriddenSettings) != 1 || o.OverriddenSettings[0] != "war.turn_hours" || !o.War.Paused || o.War.TurnHours != 1.5 {
		t.Errorf("overview = %+v", o)
	}
}

// roleID finds a role by name.
func (ts *testServer) roleID(t *testing.T, token, name string) int64 {
	t.Helper()
	var list RoleList
	if resp := ts.call(t, "GET", "/api/v1/admin/roles", token, nil, &list); resp.StatusCode != http.StatusOK {
		t.Fatalf("list roles: %d", resp.StatusCode)
	}
	for _, r := range list.Roles {
		if r.Name == name {
			return r.Id
		}
	}
	t.Fatalf("no role called %s", name)
	return 0
}
