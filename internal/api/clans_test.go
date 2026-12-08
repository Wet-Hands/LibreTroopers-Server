package api

import (
	"bytes"
	"image"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/wet-hands/libretroopers-server/internal/config"
)

func TestClans(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	console := ts.consoleToken(t)
	_, ana := ts.register(t, newPlayerKey(t), "Ana", "")
	_, bo := ts.register(t, newPlayerKey(t), "Bo", "")
	_, cy := ts.register(t, newPlayerKey(t), "Cy", "")

	// Ana founds a clan that takes requests.
	desc := "We hold the line."
	var c ClanDetail
	if resp := ts.call(t, "POST", "/api/v1/clans", ana, ClanDraft{Name: "Orion Rangers", Tag: "orn", Description: &desc, JoinMode: "request"}, &c); resp.StatusCode != http.StatusCreated {
		t.Fatalf("found: %d", resp.StatusCode)
	}
	if c.Tag != "ORN" || c.Faction != "coalition" || c.FactionName == "coalition" || len(c.Members) != 1 || len(c.Ranks) != 3 ||
		c.Viewer == nil || !c.Viewer.Leader || len(c.Viewer.Permissions) != 4 {
		t.Fatalf("clan = %+v", c)
	}
	id := itoa(c.Id)
	if resp := ts.call(t, "POST", "/api/v1/clans", "", ClanDraft{Name: "Nope", Tag: "NO", JoinMode: "open"}, nil); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("found signed out: %d", resp.StatusCode)
	}

	// Visitors see the clan, without a viewer; the list counts members.
	var public ClanDetail
	ts.call(t, "GET", "/api/v1/clans/"+id, "", nil, &public)
	if public.Viewer != nil || public.Name != "Orion Rangers" || public.Members[0].Name != "Ana" {
		t.Errorf("public clan = %+v", public)
	}
	var list ClanList
	ts.call(t, "GET", "/api/v1/clans", "", nil, &list)
	if len(list.Clans) != 1 || list.Clans[0].Members != 1 || list.MaxMembers != 50 {
		t.Errorf("list = %+v", list)
	}

	// Bo asks to join; Ana accepts.
	msg := "Count me in"
	var jr ClanJoinResult
	if resp := ts.call(t, "POST", "/api/v1/clans/"+id+"/join", bo, ClanJoinRequest{Message: &msg}, &jr); resp.StatusCode != http.StatusOK || jr.Joined || !jr.Clan.Viewer.Requested {
		t.Fatalf("ask: %d %+v", resp.StatusCode, jr)
	}
	var reqs ClanRequestList
	if resp := ts.call(t, "GET", "/api/v1/clans/"+id+"/requests", bo, nil, nil); resp.StatusCode != http.StatusForbidden {
		t.Errorf("outsider reads requests: %d", resp.StatusCode)
	}
	ts.call(t, "GET", "/api/v1/clans/"+id+"/requests", ana, nil, &reqs)
	if len(reqs.Requests) != 1 || reqs.Requests[0].Message != "Count me in" {
		t.Fatalf("requests = %+v", reqs)
	}
	if resp := ts.call(t, "POST", "/api/v1/clans/"+id+"/requests/"+itoa(reqs.Requests[0].Id)+"/accept", ana, nil, &c); resp.StatusCode != http.StatusOK || len(c.Members) != 2 {
		t.Fatalf("accept: %d %+v", resp.StatusCode, c.Members)
	}

	// Cy joins with a code, though the clan takes requests.
	var inv ClanInvite
	if resp := ts.call(t, "POST", "/api/v1/clans/"+id+"/invites", ana, ClanInviteDraft{}, &inv); resp.StatusCode != http.StatusCreated || !strings.HasPrefix(inv.Code, "C-") || inv.CreatedByName != "Ana" {
		t.Fatalf("invite: %d %+v", resp.StatusCode, inv)
	}
	if resp := ts.call(t, "POST", "/api/v1/clans/join", cy, ClanCodeRequest{Code: strings.ToLower(inv.Code)}, &c); resp.StatusCode != http.StatusOK || len(c.Members) != 3 {
		t.Fatalf("join with code: %d", resp.StatusCode)
	}

	// The profile shows the clan.
	var me Profile
	ts.call(t, "GET", "/api/v1/me", cy, nil, &me)
	if me.Clan == nil || me.Clan.Tag != "ORN" || me.Clan.Rank != "Member" {
		t.Errorf("cy's profile clan = %+v", me.Clan)
	}

	// A logo: set, served with the right type, and refused when it's not an image.
	var buf bytes.Buffer
	_ = png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 32, 32)))
	req, _ := http.NewRequest("PUT", ts.URL+"/api/v1/clans/"+id+"/logo", bytes.NewReader(buf.Bytes()))
	req.Header.Set("Authorization", "Bearer "+ana)
	req.Header.Set("Content-Type", "image/png")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("set logo: %d", resp.StatusCode)
	}
	ts.call(t, "GET", "/api/v1/clans/"+id, "", nil, &public)
	if public.LogoUrl == nil {
		t.Fatal("no logo URL")
	}
	logo, err := http.Get(ts.URL + *public.LogoUrl)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(logo.Body)
	_ = logo.Body.Close()
	if logo.StatusCode != http.StatusOK || logo.Header.Get("Content-Type") != "image/png" || !bytes.Equal(body, buf.Bytes()) ||
		!strings.Contains(logo.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("logo: %d %q", logo.StatusCode, logo.Header.Get("Content-Type"))
	}
	big := bytes.Repeat([]byte{0}, 300<<10)
	req, _ = http.NewRequest("PUT", ts.URL+"/api/v1/clans/"+id+"/logo", bytes.NewReader(big))
	req.Header.Set("Authorization", "Bearer "+ana)
	req.Header.Set("Content-Type", "image/png")
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("huge logo: %v %v", resp, err)
	} else {
		_ = resp.Body.Close()
	}

	// A member can't edit the clan; a moderator role can rename it.
	if resp := ts.call(t, "PUT", "/api/v1/clans/"+id, cy, ClanDraft{Name: "Mine Now", Tag: "MINE", JoinMode: "open"}, nil); resp.StatusCode != http.StatusForbidden {
		t.Errorf("member edits: %d", resp.StatusCode)
	}
	ts.call(t, "POST", "/api/v1/admin/roles", console, RoleDraft{Name: "Clan Warden", Permissions: []string{"moderate_clans"}}, nil)
	_, mod := ts.register(t, newPlayerKey(t), "Mod", "")
	var modProfile Profile
	ts.call(t, "GET", "/api/v1/me", mod, nil, &modProfile)
	ts.call(t, "PUT", "/api/v1/admin/players/"+modProfile.Id+"/roles/"+itoa(ts.roleID(t, console, "Clan Warden")), console, GiveRoleRequest{}, nil)
	if resp := ts.call(t, "PUT", "/api/v1/clans/"+id, mod, ClanDraft{Name: "Orion Rangers Renamed", Tag: "ORN", JoinMode: "request"}, &c); resp.StatusCode != http.StatusOK || c.Name != "Orion Rangers Renamed" || !c.Viewer.Moderator {
		t.Errorf("moderator renames: %d %+v", resp.StatusCode, c)
	}

	// A GM removes Found a clan from Everyone: nobody new can found one.
	var roles RoleList
	ts.call(t, "GET", "/api/v1/admin/roles", console, nil, &roles)
	everyone := roles.Roles[len(roles.Roles)-1]
	ts.call(t, "PUT", "/api/v1/admin/roles/"+itoa(everyone.Id), console, RoleDraft{Name: "Everyone", Permissions: []string{}}, nil)
	var e Error
	if resp := ts.call(t, "POST", "/api/v1/clans", mod, ClanDraft{Name: "New Clan", Tag: "NEW", JoinMode: "open"}, &e); resp.StatusCode != http.StatusForbidden {
		t.Errorf("found without the permission: %d %+v", resp.StatusCode, e)
	}

	// Cy leaves; the leader can't until handing over.
	if resp := ts.call(t, "POST", "/api/v1/me/clan/leave", cy, nil, nil); resp.StatusCode != http.StatusNoContent {
		t.Errorf("cy leaves: %d", resp.StatusCode)
	}
	if resp := ts.call(t, "POST", "/api/v1/me/clan/leave", ana, nil, &e); resp.StatusCode != http.StatusConflict || e.Error != "leader" {
		t.Errorf("leader leaves: %d %+v", resp.StatusCode, e)
	}
}
