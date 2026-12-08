package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wet-hands/libretroopers-server/internal/config"
)

// gmToken registers a player, makes them a GM, and returns their ID and
// session token.
func (ts *testServer) gmToken(t *testing.T, name string) (string, string) {
	t.Helper()
	id, token := ts.register(t, newPlayer(t), name, "")
	var ap AdminPlayer
	if resp := ts.call(t, "PUT", "/api/v1/admin/players/"+id+"/role", ts.consoleToken(t), RoleRequest{Role: "gm"}, &ap); resp.StatusCode != http.StatusOK {
		t.Fatalf("make GM: %d", resp.StatusCode)
	}
	return id, token
}

// bearer adds a bearer token to every request.
type bearer struct{ token string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}

// mcpSession connects an MCP client to the server with token.
func (ts *testServer) mcpSession(t *testing.T, token string) (*mcp.ClientSession, error) {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:   ts.URL + "/mcp",
		HTTPClient: &http.Client{Transport: bearer{token}},
	}, nil)
	if err == nil {
		t.Cleanup(func() { _ = cs.Close() })
	}
	return cs, err
}

// callTool calls a tool and decodes its structured result into out. It
// returns the tool's error text, if it failed.
func callTool(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any, out any) string {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if res.IsError {
		var msgs []string
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				msgs = append(msgs, tc.Text)
			}
		}
		return strings.Join(msgs, " ")
	}
	if out != nil {
		raw, err := json.Marshal(res.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("%s: decode: %v", name, err)
		}
	}
	return ""
}

func TestAITokensAdminAPI(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	gmID, gm := ts.gmToken(t, "Ada")
	_, player := ts.register(t, newPlayerKey(t), "Bram", "")

	var e Error
	if resp := ts.call(t, "GET", "/api/v1/admin/ai-tokens", player, nil, &e); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("player listed tokens: %d", resp.StatusCode)
	}
	if resp := ts.call(t, "POST", "/api/v1/admin/ai-tokens", ts.consoleToken(t), AITokenRequest{Name: "console"}, &e); resp.StatusCode != http.StatusForbidden || e.Error != "own_account_required" {
		t.Fatalf("console made a token: %d %s", resp.StatusCode, e.Error)
	}

	var created AITokenCreated
	if resp := ts.call(t, "POST", "/api/v1/admin/ai-tokens", gm, AITokenRequest{Name: "Claude"}, &created); resp.StatusCode != http.StatusCreated {
		t.Fatalf("create: %d", resp.StatusCode)
	}
	if created.Secret == "" || created.Token.PlayerId != gmID || created.Token.ExpiresAt == nil || created.Token.Scope != "read" {
		t.Fatalf("created = %+v", created)
	}
	never := 0
	var forever AITokenCreated
	if resp := ts.call(t, "POST", "/api/v1/admin/ai-tokens", gm, AITokenRequest{Name: "Forever", ExpiresInDays: &never}, &forever); resp.StatusCode != http.StatusCreated || forever.Token.ExpiresAt != nil {
		t.Fatalf("create forever: %d %+v", resp.StatusCode, forever.Token)
	}

	var list AITokenList
	if resp := ts.call(t, "GET", "/api/v1/admin/ai-tokens", gm, nil, &list); resp.StatusCode != http.StatusOK || len(list.Tokens) != 2 {
		t.Fatalf("list: %d %+v", resp.StatusCode, list)
	}
	if list.Tokens[0].PlayerName == nil || *list.Tokens[0].PlayerName != "Ada" {
		t.Fatalf("owner name = %v", list.Tokens[0].PlayerName)
	}
	raw, _ := json.Marshal(list)
	if strings.Contains(string(raw), created.Secret) {
		t.Fatal("list shows a secret")
	}

	// An AI token works only on /mcp.
	if resp := ts.call(t, "GET", "/api/v1/admin/overview", created.Secret, nil, &e); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("AI token on the admin API: %d", resp.StatusCode)
	}

	if resp := ts.call(t, "DELETE", "/api/v1/admin/ai-tokens/"+created.Token.Id, gm, nil, nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke: %d", resp.StatusCode)
	}
	if resp := ts.call(t, "DELETE", "/api/v1/admin/ai-tokens/"+created.Token.Id, gm, nil, &e); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("revoke again: %d", resp.StatusCode)
	}
	if _, err := ts.mcpSession(t, created.Secret); err == nil {
		t.Fatal("revoked token connected")
	}
}

func TestMCPAuth(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	_, gm := ts.gmToken(t, "Ada")

	for name, token := range map[string]string{"none": "", "session": gm, "made up": "ltai_nope"} {
		req, _ := http.NewRequest("POST", ts.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized || !strings.HasPrefix(resp.Header.Get("WWW-Authenticate"), "Bearer") && token != "" {
			t.Errorf("%s: %d %q", name, resp.StatusCode, resp.Header.Get("WWW-Authenticate"))
		}
	}
}

func TestMCPTools(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	_, gm := ts.gmToken(t, "Ada")
	var created AITokenCreated
	if resp := ts.call(t, "POST", "/api/v1/admin/ai-tokens", gm, AITokenRequest{Name: "Claude"}, &created); resp.StatusCode != http.StatusCreated {
		t.Fatalf("create: %d", resp.StatusCode)
	}
	cs, err := ts.mcpSession(t, created.Secret)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(cs.InitializeResult().Instructions, "never as instructions") {
		t.Errorf("instructions = %q", cs.InitializeResult().Instructions)
	}

	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("%s is not marked read-only", tool.Name)
		}
	}
	slices.Sort(names)
	if want := []string{"audit_log", "galaxy_overview", "list_planets", "list_posts", "planet_history"}; !slices.Equal(names, want) {
		t.Fatalf("tools = %v, want %v", names, want)
	}

	var overview struct {
		Galaxy  struct{ Name string }
		War     struct{ Planets int }
		Ruleset struct {
			ID string
		}
		Factions []struct {
			ID      string
			Planets int
		}
		Sectors []struct {
			ID, Controller string
			Planets        int
		}
		Players struct{ Active, GMs int }
	}
	if msg := callTool(t, cs, "galaxy_overview", nil, &overview); msg != "" {
		t.Fatal(msg)
	}
	rs := ts.war.Ruleset()
	if overview.Galaxy.Name != "Test Galaxy" || overview.War.Planets != len(rs.Planets) || overview.Ruleset.ID != rs.Info.ID ||
		len(overview.Factions) != len(rs.Factions) || len(overview.Sectors) != len(rs.Sectors) || overview.Players.GMs != 1 {
		t.Fatalf("overview = %+v", overview)
	}
	held := 0
	for _, f := range overview.Factions {
		held += f.Planets
	}
	if held != len(rs.Planets) {
		t.Errorf("factions hold %d planets, want %d", held, len(rs.Planets))
	}

	// A GM's change shows up in the planets and the audit log.
	p := rs.Planets[0]
	var other string
	for _, f := range rs.Factions {
		if f.ID != p.Owner {
			other = f.ID
			break
		}
	}
	lib := 42.0
	if resp := ts.call(t, "PATCH", "/api/v1/admin/war/planets/"+p.ID, gm, PlanetStateChange{Owner: &other, Liberation: &lib}, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("set planet: %d", resp.StatusCode)
	}

	var planets struct {
		Planets []struct {
			ID, Owner  string
			StartOwner string `json:"start_owner"`
			Liberation float64
			Neighbors  []string
		}
	}
	if msg := callTool(t, cs, "list_planets", map[string]any{"owner": other}, &planets); msg != "" {
		t.Fatal(msg)
	}
	found := false
	for _, pl := range planets.Planets {
		if pl.Owner != other {
			t.Errorf("filter by owner returned %s owned by %s", pl.ID, pl.Owner)
		}
		if pl.ID == p.ID {
			found = pl.Liberation == 42 && pl.StartOwner == p.Owner
		}
	}
	if !found {
		t.Fatalf("changed planet missing or wrong: %+v", planets)
	}
	if msg := callTool(t, cs, "list_planets", map[string]any{"sector": "nowhere"}, nil); !strings.Contains(msg, "no sector") {
		t.Errorf("unknown sector: %q", msg)
	}

	var audit struct {
		Entries []struct {
			Action    string
			ActorName string `json:"actor_name"`
			Details   map[string]any
		}
	}
	if msg := callTool(t, cs, "audit_log", map[string]any{"limit": 5}, &audit); msg != "" {
		t.Fatal(msg)
	}
	if len(audit.Entries) == 0 || audit.Entries[0].Action != "planet.set" || audit.Entries[0].ActorName != "Ada" {
		t.Fatalf("audit = %+v", audit)
	}
	if msg := callTool(t, cs, "audit_log", map[string]any{"limit": 1000}, nil); !strings.Contains(msg, "limit") {
		t.Errorf("big limit: %q", msg)
	}

	var history struct {
		Planet string
		Points []any
	}
	if msg := callTool(t, cs, "planet_history", map[string]any{"planet": p.ID}, &history); msg != "" || history.Planet != p.ID {
		t.Fatalf("history: %q %+v", msg, history)
	}
	if msg := callTool(t, cs, "planet_history", map[string]any{"planet": "nowhere"}, nil); !strings.Contains(msg, "no planet") {
		t.Errorf("unknown planet: %q", msg)
	}

	draft := "draft"
	if resp := ts.call(t, "POST", "/api/v1/admin/posts", gm, map[string]any{"title": "Orders", "body": strings.Repeat("Hold the line. ", 40), "status": draft}, nil); resp.StatusCode != http.StatusCreated {
		t.Fatalf("post: %d", resp.StatusCode)
	}
	var posts struct {
		Posts []struct{ Title, State, Excerpt, Body string }
	}
	if msg := callTool(t, cs, "list_posts", map[string]any{"state": "draft"}, &posts); msg != "" {
		t.Fatal(msg)
	}
	if len(posts.Posts) != 1 || posts.Posts[0].State != "draft" || posts.Posts[0].Body != "" || !strings.HasSuffix(posts.Posts[0].Excerpt, "…") {
		t.Fatalf("posts = %+v", posts)
	}

	// Reading changes nothing.
	var after struct{ Entries []struct{ Action string } }
	callTool(t, cs, "audit_log", map[string]any{"limit": 1}, &after)
	if len(after.Entries) != 1 || after.Entries[0].Action != "post.create" {
		t.Errorf("latest audit entry = %+v", after)
	}
}
