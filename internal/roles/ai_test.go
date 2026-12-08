package roles

import (
	"context"
	"slices"
	"testing"
)

func TestAIPermissions(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	// Any player's assistant reads the war map and their account, through
	// Everyone, and nothing else.
	p := f.access(f.player("p"))
	if got := p.AIScopes(); !slices.Equal(got, []string{"war_map:read", "account:read"}) || !p.UsesAI() {
		t.Errorf("a player's assistant scopes = %v", got)
	}

	// Administrator implies no AI permission, and neither does the
	// console.
	gmRole := f.gamemaster()
	if gmRole.Has(AIReadAudit) || !gmRole.Has(ViewAudit) {
		t.Errorf("Gamemaster role: %v", gmRole.Perms)
	}
	if err := f.give(ConsoleID, f.player("gm"), gmRole); err != nil {
		t.Fatal(err)
	}
	gm := f.access("gm")
	if gm.Has(AIReadAudit) || gm.AI("audit", AIRead) || !slices.Equal(gm.AIScopes(), p.AIScopes()) {
		t.Errorf("a GM's assistant scopes = %v", gm.AIScopes())
	}
	if c := ConsoleAccess(); c.UsesAI() || c.Has(AIReadWarMap) {
		t.Error("the console has AI permissions")
	}

	// A role that gives them, to a GM.
	if _, err := f.svc.Update(ctx, ConsoleID, gmRole.ID, Draft{Name: "Gamemaster", Permissions: []Permission{Administrator, AIReadAudit, AIWriteNews, AIPublishNews}, Public: true}); err != nil {
		t.Fatal(err)
	}
	gm = f.access("gm")
	want := []string{"war_map:read", "account:read", "news:read", "news:write", "news_publishing:write", "audit:read"}
	if got := gm.AIScopes(); !slices.Equal(got, want) {
		t.Errorf("GM scopes = %v, want %v", got, want)
	}
	// Writing includes reading.
	if !gm.AI("news", AIRead) || gm.AI("galaxy", AIRead) || gm.AI("nope", AIRead) {
		t.Error("AI checks")
	}

	// An AI permission does nothing without the area's own permission.
	helper := f.role("Helper", AIReadAudit, AIWriteNews)
	if err := f.give(ConsoleID, f.player("h"), helper); err != nil {
		t.Fatal(err)
	}
	if h := f.access("h"); h.AI("audit", AIRead) || h.AI("news", AIWrite) || !h.Has(AIReadAudit) {
		t.Errorf("helper scopes = %v", h.AIScopes())
	}
	if _, err := f.svc.Update(ctx, ConsoleID, helper.ID, Draft{Name: "Helper", Permissions: []Permission{AIReadAudit, AIWriteNews, WritePosts}, Public: true}); err != nil {
		t.Fatal(err)
	}
	if h := f.access("h"); h.AI("audit", AIRead) || !h.AI("news", AIWrite) {
		t.Errorf("helper scopes = %v", h.AIScopes())
	}
	// Publishing needs Publish posts, not just Write posts.
	writer := f.role("Writer", AIPublishNews, WritePosts)
	if err := f.give(ConsoleID, f.player("w"), writer); err != nil {
		t.Fatal(err)
	}
	if f.access("w").AI("news_publishing", AIWrite) {
		t.Error("publishing without Publish posts")
	}
}

func TestAIScopes(t *testing.T) {
	all := AllAIScopes()
	if slices.Contains(all, "news_publishing:read") || !slices.Contains(all, "news_publishing:write") || slices.Contains(all, "audit:write") {
		t.Errorf("all scopes = %v", all)
	}
	for _, s := range AIReadScopes() {
		if !slices.Contains(all, s) {
			t.Errorf("read scope %q isn't a scope", s)
		}
	}
	if !ScopeAllows([]string{"news:write"}, "news", AIRead) || ScopeAllows([]string{"news:read"}, "news", AIWrite) || ScopeAllows(nil, "war_map", AIRead) {
		t.Error("ScopeAllows")
	}
	got, bad := NormalizeAIScopes([]string{"audit:read", "war_map:read", "audit:read"})
	if bad != "" || !slices.Equal(got, []string{"war_map:read", "audit:read"}) {
		t.Errorf("normalized = %v, %q", got, bad)
	}
	if _, bad := NormalizeAIScopes([]string{"war_map:read", "bans:write"}); bad != "bans:write" {
		t.Errorf("bad = %q", bad)
	}
}

func TestAICatalog(t *testing.T) {
	seen := map[Permission]bool{}
	ai := 0
	for _, info := range Catalog {
		if seen[info.ID] {
			t.Errorf("%s listed twice", info.ID)
		}
		seen[info.ID] = true
		if IsAI(info.ID) != (info.AIArea != "") {
			t.Errorf("%s: area %q", info.ID, info.AIArea)
		}
		if info.AIArea == "" {
			continue
		}
		ai++
		a, ok := FindAIArea(info.AIArea)
		if !ok || info.Staff || (info.AIMode == AIRead) != (a.Read == info.ID) || (info.AIMode == AIWrite) != (a.Write == info.ID) {
			t.Errorf("%s: %+v", info.ID, info)
		}
		for _, n := range info.Needs {
			if !Known(n) || IsAI(n) {
				t.Errorf("%s needs %s", info.ID, n)
			}
		}
	}
	if ai != len(AllAIScopes()) {
		t.Errorf("%d AI permissions, %d scopes", ai, len(AllAIScopes()))
	}
	// Some things are never open to assistants.
	for _, area := range []string{"bans", "settings", "roles", "ai"} {
		if _, ok := FindAIArea(area); ok {
			t.Errorf("area %q exists", area)
		}
	}
}
