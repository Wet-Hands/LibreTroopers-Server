package api

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/config"
)

func TestPosts(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	gm := ts.consoleToken(t)
	_, player := ts.register(t, newPlayer(t), "Reader", "")
	yes := true

	// Only GMs write posts or see drafts.
	if resp := ts.call(t, "POST", "/api/v1/admin/posts", player, PostDraft{Title: "Hi", Body: "x", Status: "published"}, nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("a player wrote a post: %d", resp.StatusCode)
	}
	if resp := ts.call(t, "GET", "/api/v1/admin/posts", "", nil, nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anyone listed drafts: %d", resp.StatusCode)
	}

	var draft, live, later AdminPost
	if resp := ts.call(t, "POST", "/api/v1/admin/posts", gm, PostDraft{Title: "Plans", Body: "Secret.", Status: "draft"}, &draft); resp.StatusCode != http.StatusCreated {
		t.Fatalf("create draft: %d", resp.StatusCode)
	}
	if draft.State != "draft" || draft.PublishAt != nil || draft.CreatedBy == "" || draft.CreatedByName == "" {
		t.Errorf("draft = %+v", draft)
	}
	if resp := ts.call(t, "POST", "/api/v1/admin/posts", gm, PostDraft{Title: "The war begins", Body: "**Hold** the line.", Status: "published", Pinned: &yes}, &live); resp.StatusCode != http.StatusCreated {
		t.Fatalf("create live: %d", resp.StatusCode)
	}
	if live.State != "published" || live.PublishAt == nil || !live.Pinned {
		t.Errorf("live = %+v", live)
	}
	soon := time.Now().Add(time.Hour)
	if resp := ts.call(t, "POST", "/api/v1/admin/posts", gm, PostDraft{Title: "Tomorrow", Body: "Soon.", Status: "published", PublishAt: &soon}, &later); resp.StatusCode != http.StatusCreated {
		t.Fatalf("create scheduled: %d", resp.StatusCode)
	}
	if later.State != "scheduled" {
		t.Errorf("later is %s", later.State)
	}

	// The public only sees what has been published.
	var page PostPage
	if resp := ts.call(t, "GET", "/api/v1/posts", "", nil, &page); resp.StatusCode != http.StatusOK || resp.Header.Get("Cache-Control") != "no-cache" {
		t.Fatalf("list: %d, %q", resp.StatusCode, resp.Header.Get("Cache-Control"))
	}
	if page.Total != 1 || len(page.Posts) != 1 || page.Posts[0].Title != "The war begins" || !page.Posts[0].Pinned {
		t.Fatalf("public posts = %+v", page)
	}
	var one Post
	if resp := ts.call(t, "GET", "/api/v1/posts/"+itoa(live.Id), "", nil, &one); resp.StatusCode != http.StatusOK || one.Body != "**Hold** the line." {
		t.Fatalf("get live: %d %+v", resp.StatusCode, one)
	}
	for _, id := range []int64{draft.Id, later.Id, 999} {
		if resp := ts.call(t, "GET", "/api/v1/posts/"+itoa(id), "", nil, nil); resp.StatusCode != http.StatusNotFound {
			t.Errorf("post %d is public: %d", id, resp.StatusCode)
		}
	}

	// GMs see every post.
	var all AdminPostList
	ts.call(t, "GET", "/api/v1/admin/posts", gm, nil, &all)
	if len(all.Posts) != 3 {
		t.Fatalf("admin list has %d posts", len(all.Posts))
	}

	// Publishing the draft; then archiving it hides it again.
	var got AdminPost
	if resp := ts.call(t, "PUT", "/api/v1/admin/posts/"+itoa(draft.Id), gm, PostDraft{Title: "Plans", Body: "Not secret now.", Status: "published"}, &got); resp.StatusCode != http.StatusOK || got.State != "published" {
		t.Fatalf("publish draft: %d %+v", resp.StatusCode, got)
	}
	ts.call(t, "GET", "/api/v1/posts", "", nil, &page)
	if page.Total != 2 || page.Posts[0].Title != "The war begins" {
		t.Fatalf("after publishing, public posts = %+v", page)
	}
	if resp := ts.call(t, "PUT", "/api/v1/admin/posts/"+itoa(draft.Id), gm, PostDraft{Title: "Plans", Body: "x", Status: "archived"}, &got); resp.StatusCode != http.StatusOK || got.State != "archived" {
		t.Fatalf("archive: %d %+v", resp.StatusCode, got)
	}
	ts.call(t, "GET", "/api/v1/posts?limit=1", "", nil, &page)
	if page.Total != 1 || len(page.Posts) != 1 {
		t.Fatalf("after archiving, public posts = %+v", page)
	}

	// Refused changes.
	past := time.Now().Add(-time.Hour)
	bad := map[string]PostDraft{
		"no title":   {Title: "", Body: "x", Status: "draft"},
		"past time":  {Title: "t", Body: "x", Status: "published", PublishAt: &past},
		"bad status": {Title: "t", Body: "x", Status: "live"},
		"empty":      {Title: "t", Body: "", Status: "published"},
		"long title": {Title: strings.Repeat("x", 201), Body: "x", Status: "draft"},
	}
	for name, d := range bad {
		if resp := ts.call(t, "POST", "/api/v1/admin/posts", gm, d, nil); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: %d", name, resp.StatusCode)
		}
	}
	// A long post fits in a request.
	long := PostDraft{Title: "Long", Body: strings.Repeat("\"quoted\"\n", 4000), Status: "draft"}
	if resp := ts.call(t, "POST", "/api/v1/admin/posts", gm, long, nil); resp.StatusCode != http.StatusCreated {
		t.Errorf("long post: %d", resp.StatusCode)
	}

	if resp := ts.call(t, "DELETE", "/api/v1/admin/posts/"+itoa(later.Id), gm, nil, nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete: %d", resp.StatusCode)
	}
	if resp := ts.call(t, "DELETE", "/api/v1/admin/posts/"+itoa(later.Id), gm, nil, nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("delete again: %d", resp.StatusCode)
	}

	// Each change is in the audit log.
	var audit AuditPage
	ts.call(t, "GET", "/api/v1/admin/audit", gm, nil, &audit)
	counts := map[string]int{}
	for _, e := range audit.Entries {
		counts[e.Action]++
	}
	if counts["post.create"] != 4 || counts["post.update"] != 2 || counts["post.delete"] != 1 {
		t.Errorf("audit counts = %v", counts)
	}

	// The home page offers a News section and link.
	var site Site
	ts.call(t, "GET", "/api/v1/site", "", nil, &site)
	if site.Nav.News != "News" || site.Home.Sections[2] != "news" {
		t.Errorf("site nav = %+v, sections = %v", site.Nav, site.Home.Sections)
	}
}

func itoa(id int64) string { return strconv.FormatInt(id, 10) }
