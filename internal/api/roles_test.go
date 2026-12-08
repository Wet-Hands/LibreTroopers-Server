package api

import (
	"net/http"
	"slices"
	"testing"

	"github.com/wet-hands/libretroopers-server/internal/config"
)

func TestRolesAndPermissions(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	console := ts.consoleToken(t)
	editorID, editor := ts.register(t, newPlayerKey(t), "Editor", "")
	modID, mod := ts.register(t, newPlayerKey(t), "Moderator", "")
	plainID, plain := ts.register(t, newPlayerKey(t), "Plain", "")
	yes := true

	// A plain player can't open the admin panel.
	var e Error
	if resp := ts.call(t, "GET", "/api/v1/admin/overview", plain, nil, &e); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("plain overview: %d", resp.StatusCode)
	}
	var me Profile
	ts.call(t, "GET", "/api/v1/me", plain, nil, &me)
	if me.AdminPanel || me.Role != "player" || len(me.Roles) != 0 || !slices.Contains(me.Permissions, "found_clans") {
		t.Errorf("plain profile = %+v", me)
	}

	// The console makes two roles.
	var list RoleList
	if resp := ts.call(t, "POST", "/api/v1/admin/roles", console, RoleDraft{Name: "Press Officer", Permissions: []string{"write_posts"}}, &list); resp.StatusCode != http.StatusCreated {
		t.Fatalf("create role: %d", resp.StatusCode)
	}
	if resp := ts.call(t, "POST", "/api/v1/admin/roles", console, RoleDraft{Name: "Warden", Permissions: []string{"ban_players", "manage_roles"}, Public: &yes}, &list); resp.StatusCode != http.StatusCreated {
		t.Fatalf("create role: %d", resp.StatusCode)
	}
	if len(list.Roles) != 4 || list.Roles[3].Builtin != "everyone" || len(list.Permissions) < 10 {
		t.Fatalf("roles = %+v", list.Roles)
	}
	press, warden := itoa(ts.roleID(t, console, "Press Officer")), itoa(ts.roleID(t, console, "Warden"))
	// Rank the Warden above the Press Officer.
	var order []int64
	for _, r := range list.Roles {
		if r.Builtin != "everyone" {
			order = append(order, r.Id)
		}
	}
	order[1], order[2] = ts.roleID(t, console, "Warden"), ts.roleID(t, console, "Press Officer")
	if resp := ts.call(t, "PUT", "/api/v1/admin/roles/order", console, RoleOrder{Ids: order}, &list); resp.StatusCode != http.StatusOK || list.Roles[1].Name != "Warden" {
		t.Fatalf("order: %d %+v", resp.StatusCode, list.Roles)
	}
	ts.call(t, "PUT", "/api/v1/admin/players/"+editorID+"/roles/"+press, console, GiveRoleRequest{}, nil)
	ts.call(t, "PUT", "/api/v1/admin/players/"+modID+"/roles/"+warden, console, GiveRoleRequest{}, nil)

	// The press officer sees only what writing posts needs.
	var o AdminOverview
	if resp := ts.call(t, "GET", "/api/v1/admin/overview", editor, nil, &o); resp.StatusCode != http.StatusOK || !slices.Equal(o.Permissions, []string{"write_posts", "found_clans", "ai_read_war_map", "ai_read_account"}) {
		t.Fatalf("editor overview: %d %v", resp.StatusCode, o.Permissions)
	}
	ts.call(t, "GET", "/api/v1/me", editor, nil, &me)
	if !me.AdminPanel || len(me.Roles) != 1 || me.Roles[0].Name != "Press Officer" {
		t.Errorf("editor profile = %+v", me)
	}
	for _, path := range []string{"/api/v1/admin/settings", "/api/v1/admin/players", "/api/v1/admin/audit", "/api/v1/admin/galaxy"} {
		if resp := ts.call(t, "GET", path, editor, nil, nil); resp.StatusCode != http.StatusForbidden {
			t.Errorf("editor GET %s: %d", path, resp.StatusCode)
		}
	}
	// They write drafts, but can't publish.
	var draft AdminPost
	if resp := ts.call(t, "POST", "/api/v1/admin/posts", editor, PostDraft{Title: "Draft", Body: "x", Status: "draft"}, &draft); resp.StatusCode != http.StatusCreated {
		t.Fatalf("editor drafts: %d", resp.StatusCode)
	}
	if resp := ts.call(t, "PUT", "/api/v1/admin/posts/"+itoa(draft.Id), editor, PostDraft{Title: "Draft 2", Body: "y", Status: "draft"}, nil); resp.StatusCode != http.StatusOK {
		t.Errorf("editor edits own draft: %d", resp.StatusCode)
	}
	if resp := ts.call(t, "PUT", "/api/v1/admin/posts/"+itoa(draft.Id), editor, PostDraft{Title: "Draft", Body: "x", Status: "published"}, nil); resp.StatusCode != http.StatusForbidden {
		t.Errorf("editor publishes: %d", resp.StatusCode)
	}
	if resp := ts.call(t, "POST", "/api/v1/admin/posts", editor, PostDraft{Title: "Now", Body: "x", Status: "published"}, nil); resp.StatusCode != http.StatusForbidden {
		t.Errorf("editor publishes a new post: %d", resp.StatusCode)
	}
	// A GM publishes it; then it's no longer the editor's to change.
	if resp := ts.call(t, "PUT", "/api/v1/admin/posts/"+itoa(draft.Id), console, PostDraft{Title: "Out", Body: "x", Status: "published"}, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("GM publishes: %d", resp.StatusCode)
	}
	if resp := ts.call(t, "DELETE", "/api/v1/admin/posts/"+itoa(draft.Id), editor, nil, nil); resp.StatusCode != http.StatusForbidden {
		t.Errorf("editor deletes a published post: %d", resp.StatusCode)
	}

	// The warden bans players ranked below them, but not GMs. The press
	// officer role is ranked below theirs, but they can't give it: it has
	// a permission they lack.
	if resp := ts.call(t, "PUT", "/api/v1/admin/players/"+plainID+"/roles/"+press, mod, GiveRoleRequest{}, &e); resp.StatusCode != http.StatusForbidden {
		t.Errorf("warden gives a role with permissions they lack: %d %+v", resp.StatusCode, e)
	}
	if resp := ts.call(t, "PUT", "/api/v1/admin/players/"+plainID+"/ban", mod, BanRequest{Category: "other"}, nil); resp.StatusCode != http.StatusOK {
		t.Errorf("warden bans a player: %d", resp.StatusCode)
	}
	gmRole := itoa(ts.roleID(t, console, "Gamemaster"))
	ts.call(t, "PUT", "/api/v1/admin/players/"+editorID+"/roles/"+gmRole, console, GiveRoleRequest{}, nil)
	if resp := ts.call(t, "PUT", "/api/v1/admin/players/"+editorID+"/ban", mod, BanRequest{Category: "other"}, &e); resp.StatusCode != http.StatusConflict || e.Error != "is_administrator" {
		t.Errorf("warden bans a GM: %d %+v", resp.StatusCode, e)
	}
	if resp := ts.call(t, "GET", "/api/v1/admin/settings", mod, nil, nil); resp.StatusCode != http.StatusForbidden {
		t.Errorf("warden opens settings: %d", resp.StatusCode)
	}

	// The roles list marks what the caller may manage.
	ts.call(t, "GET", "/api/v1/admin/roles", mod, nil, &list)
	can := map[string]bool{}
	for _, r := range list.Roles {
		can[r.Name] = r.CanManage
	}
	if can["Gamemaster"] || can["Warden"] || !can["Press Officer"] {
		t.Errorf("warden can manage %v", can)
	}

	// Settings split: sign-in settings need Change sign-in or Change settings.
	var created RoleList
	ts.call(t, "POST", "/api/v1/admin/roles", console, RoleDraft{Name: "Doorkeeper", Permissions: []string{"manage_signin"}}, &created)
	door := itoa(ts.roleID(t, console, "Doorkeeper"))
	_, keeper := ts.register(t, newPlayerKey(t), "Keeper", "")
	var keeperProfile Profile
	ts.call(t, "GET", "/api/v1/me", keeper, nil, &keeperProfile)
	ts.call(t, "PUT", "/api/v1/admin/players/"+keeperProfile.Id+"/roles/"+door, console, GiveRoleRequest{}, nil)
	if resp := ts.call(t, "PUT", "/api/v1/admin/settings/auth.passkeys", keeper, map[string]any{"value": false}, nil); resp.StatusCode != http.StatusOK {
		t.Errorf("doorkeeper turns off passkeys: %d", resp.StatusCode)
	}
	if resp := ts.call(t, "PUT", "/api/v1/admin/settings/galaxy.name", keeper, map[string]any{"value": "Mine"}, nil); resp.StatusCode != http.StatusForbidden {
		t.Errorf("doorkeeper renames the galaxy: %d", resp.StatusCode)
	}
}
