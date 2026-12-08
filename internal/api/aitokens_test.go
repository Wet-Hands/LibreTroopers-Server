package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wet-hands/libretroopers-server/internal/config"
	"github.com/wet-hands/libretroopers-server/internal/ruleset"
)

// gmToken registers a player, gives them the Gamemaster role, and
// returns their ID and session token.
func (ts *testServer) gmToken(t *testing.T, name string) (string, string) {
	t.Helper()
	return ts.withRole(t, newPlayer(t), name, "Gamemaster")
}

// withRole registers p and gives them the named role.
func (ts *testServer) withRole(t *testing.T, p player, name, role string) (string, string) {
	t.Helper()
	id, token := ts.register(t, p, name, "")
	console := ts.consoleToken(t)
	rid := strconv.FormatInt(ts.roleID(t, console, role), 10)
	if resp := ts.call(t, "PUT", "/api/v1/admin/players/"+id+"/roles/"+rid, console, GiveRoleRequest{}, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("give %s: %d", role, resp.StatusCode)
	}
	return id, token
}

// allowAI adds permissions to a role through the role editor, as the
// console.
func (ts *testServer) allowAI(t *testing.T, role string, perms ...string) {
	t.Helper()
	console := ts.consoleToken(t)
	var list RoleList
	ts.call(t, "GET", "/api/v1/admin/roles", console, nil, &list)
	for _, r := range list.Roles {
		if r.Name != role {
			continue
		}
		d := RoleDraft{Name: r.Name, Permissions: append(r.Permissions, perms...)}
		if resp := ts.call(t, "PUT", "/api/v1/admin/roles/"+strconv.FormatInt(r.Id, 10), console, d, nil); resp.StatusCode != http.StatusOK {
			t.Fatalf("allow %v to %s: %d", perms, role, resp.StatusCode)
		}
		return
	}
	t.Fatalf("no role called %s", role)
}

// gmAI lets Gamemaster's assistants read everything there are tools for.
func (ts *testServer) gmAI(t *testing.T) {
	t.Helper()
	ts.allowAI(t, "Gamemaster", "ai_read_galaxy", "ai_read_news", "ai_read_audit")
}

// aiToken makes an AI token with a session token.
func (ts *testServer) aiToken(t *testing.T, session string) string {
	t.Helper()
	var created AITokenCreated
	if resp := ts.call(t, "POST", "/api/v1/me/ai-tokens", session, AITokenRequest{Name: "Claude"}, &created); resp.StatusCode != http.StatusCreated {
		t.Fatalf("create AI token: %d", resp.StatusCode)
	}
	return created.Secret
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

func TestMyAITokensAPI(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	playerID, player := ts.register(t, newPlayerKey(t), "Bram", "")
	_, gm := ts.gmToken(t, "Ada")

	var e Error
	if resp := ts.call(t, "POST", "/api/v1/me/ai-tokens", ts.consoleToken(t), AITokenRequest{Name: "console"}, &e); resp.StatusCode != http.StatusForbidden || e.Error != "own_account_required" {
		t.Fatalf("console made a token: %d %s", resp.StatusCode, e.Error)
	}
	if resp := ts.call(t, "GET", "/api/v1/me/ai-tokens", "", nil, &e); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("listed without signing in: %d", resp.StatusCode)
	}

	// A player without roles makes, lists and revokes their own.
	var created AITokenCreated
	if resp := ts.call(t, "POST", "/api/v1/me/ai-tokens", player, AITokenRequest{Name: "Claude"}, &created); resp.StatusCode != http.StatusCreated {
		t.Fatalf("create: %d", resp.StatusCode)
	}
	if created.Secret == "" || created.Token.PlayerId != playerID || created.Token.ExpiresAt == nil || !slices.Equal(created.Token.Scopes, []string{"war_map:read", "account:read"}) || created.Token.SignedIn != nil {
		t.Fatalf("created = %+v", created)
	}
	never := 0
	var forever AITokenCreated
	if resp := ts.call(t, "POST", "/api/v1/me/ai-tokens", player, AITokenRequest{Name: "Forever", ExpiresInDays: &never}, &forever); resp.StatusCode != http.StatusCreated || forever.Token.ExpiresAt != nil {
		t.Fatalf("create forever: %d %+v", resp.StatusCode, forever.Token)
	}
	gmSecret := ts.aiToken(t, gm)

	var list AITokenList
	if resp := ts.call(t, "GET", "/api/v1/me/ai-tokens", player, nil, &list); resp.StatusCode != http.StatusOK || len(list.Tokens) != 2 {
		t.Fatalf("list: %d %+v", resp.StatusCode, list)
	}
	raw, _ := json.Marshal(list)
	if strings.Contains(string(raw), created.Secret) {
		t.Fatal("list shows a secret")
	}

	// An AI token works only on /mcp.
	if resp := ts.call(t, "GET", "/api/v1/me", created.Secret, nil, &e); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("AI token on the API: %d", resp.StatusCode)
	}
	if _, err := ts.mcpSession(t, created.Secret); err != nil {
		t.Fatalf("player's token didn't connect: %v", err)
	}

	// Someone else's token reads as unknown.
	var gmList AITokenList
	ts.call(t, "GET", "/api/v1/me/ai-tokens", gm, nil, &gmList)
	if resp := ts.call(t, "DELETE", "/api/v1/me/ai-tokens/"+gmList.Tokens[0].Id, player, nil, &e); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("revoked a GM's token: %d", resp.StatusCode)
	}
	if _, err := ts.mcpSession(t, gmSecret); err != nil {
		t.Fatal(err)
	}

	if resp := ts.call(t, "DELETE", "/api/v1/me/ai-tokens/"+created.Token.Id, player, nil, nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke: %d", resp.StatusCode)
	}
	if resp := ts.call(t, "DELETE", "/api/v1/me/ai-tokens/"+created.Token.Id, player, nil, &e); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("revoke again: %d", resp.StatusCode)
	}
	if _, err := ts.mcpSession(t, created.Secret); err == nil {
		t.Fatal("revoked token connected")
	}
}

// GMs with Manage AI assistants, which Administrator implies, see and
// revoke everyone's tokens; nobody else can.
func TestAdminAITokensAPI(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	console := ts.consoleToken(t)
	if resp := ts.call(t, "POST", "/api/v1/admin/roles", console, RoleDraft{Name: "Writer", Permissions: []string{"write_posts"}}, nil); resp.StatusCode != http.StatusCreated {
		t.Fatalf("create role: %d", resp.StatusCode)
	}
	_, writer := ts.withRole(t, newPlayerKey(t), "Wren", "Writer")
	_, gm := ts.gmToken(t, "Ada")
	_, player := ts.register(t, newPlayerKey(t), "Bram", "")
	ts.aiToken(t, player)

	var e Error
	for name, token := range map[string]string{"player": player, "writer": writer} {
		if resp := ts.call(t, "GET", "/api/v1/admin/ai-tokens", token, nil, &e); resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s listed everyone's tokens: %d", name, resp.StatusCode)
		}
	}
	var list AITokenList
	if resp := ts.call(t, "GET", "/api/v1/admin/ai-tokens", gm, nil, &list); resp.StatusCode != http.StatusOK || len(list.Tokens) != 1 {
		t.Fatalf("list: %d %+v", resp.StatusCode, list)
	}
	if list.Tokens[0].PlayerName == nil || *list.Tokens[0].PlayerName != "Bram" {
		t.Fatalf("owner name = %v", list.Tokens[0].PlayerName)
	}
	if resp := ts.call(t, "DELETE", "/api/v1/admin/ai-tokens/"+list.Tokens[0].Id, writer, nil, &e); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("writer revoked: %d", resp.StatusCode)
	}
	if resp := ts.call(t, "DELETE", "/api/v1/admin/ai-tokens/"+list.Tokens[0].Id, gm, nil, nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke: %d", resp.StatusCode)
	}
	if resp := ts.call(t, "GET", "/api/v1/me/ai-tokens", player, nil, &list); resp.StatusCode != http.StatusOK || len(list.Tokens) != 0 {
		t.Fatalf("player still has %+v", list)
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
		// The challenge sends assistants to sign in.
		want := `resource_metadata="http://localhost:8080/.well-known/oauth-protected-resource/mcp"`
		if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(resp.Header.Get("WWW-Authenticate"), want) {
			t.Errorf("%s: %d %q", name, resp.StatusCode, resp.Header.Get("WWW-Authenticate"))
		}
	}
}

func TestMCPTools(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	ts.gmAI(t)
	_, gm := ts.gmToken(t, "Ada")
	cs, err := ts.mcpSession(t, ts.aiToken(t, gm))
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
	if want := []string{"audit_log", "galaxy_overview", "list_planets", "list_posts", "my_account", "planet_history"}; !slices.Equal(names, want) {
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

	var me struct {
		Name      string
		Roles     []struct{ Name string }
		Assistant []string
	}
	if msg := callTool(t, cs, "my_account", nil, &me); msg != "" {
		t.Fatal(msg)
	}
	if me.Name != "Ada" || len(me.Roles) != 1 || me.Roles[0].Name != "Gamemaster" ||
		!slices.Equal(me.Assistant, []string{"war_map:read", "account:read", "galaxy:read", "news:read", "audit:read"}) {
		t.Fatalf("my_account = %+v", me)
	}

	// Reading changes nothing.
	var after struct{ Entries []struct{ Action string } }
	callTool(t, cs, "audit_log", map[string]any{"limit": 1}, &after)
	if len(after.Entries) != 1 || after.Entries[0].Action != "post.create" {
		t.Errorf("latest audit entry = %+v", after)
	}
}

// A token can do what its owner's roles let assistants do: a writer's
// sees posts but not the audit log, and not hidden planets.
func TestMCPPermissions(t *testing.T) {
	ctx := context.Background()
	ts := newTestServer(t, config.RegistrationOpen)
	console := ts.consoleToken(t)
	if resp := ts.call(t, "POST", "/api/v1/admin/roles", console, RoleDraft{Name: "Writer", Permissions: []string{"write_posts", "ai_read_news", "ai_read_audit"}}, nil); resp.StatusCode != http.StatusCreated {
		t.Fatalf("create role: %d", resp.StatusCode)
	}
	_, writer := ts.withRole(t, newPlayerKey(t), "Wren", "Writer")
	cs, err := ts.mcpSession(t, ts.aiToken(t, writer))
	if err != nil {
		t.Fatal(err)
	}

	rs := ts.war.Ruleset()
	hidden := rs.Planets[0]
	_, _, err = ts.war.EditRuleset(ctx, "test", "galaxy.planet.put", nil, func(d *ruleset.Doc) error {
		def := ruleset.PlanetDef{Planet: hidden}
		def.Hidden = true
		_, err := d.PutPlanet(def)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	// Ai_read_audit does nothing without View audit log, so the
	// connection wasn't allowed it.
	if msg := callTool(t, cs, "audit_log", nil, nil); !strings.Contains(msg, "didn't allow this connection to read audit log") {
		t.Errorf("writer read the audit log: %q", msg)
	}
	if msg := callTool(t, cs, "list_posts", nil, nil); msg != "" {
		t.Errorf("writer can't list posts: %q", msg)
	}
	var planets struct {
		Planets []struct {
			ID        string
			Neighbors []string
		}
	}
	if msg := callTool(t, cs, "list_planets", nil, &planets); msg != "" {
		t.Fatal(msg)
	}
	if len(planets.Planets) != len(rs.Planets)-1 {
		t.Errorf("writer sees %d planets, want %d", len(planets.Planets), len(rs.Planets)-1)
	}
	for _, p := range planets.Planets {
		if p.ID == hidden.ID || slices.Contains(p.Neighbors, hidden.ID) {
			t.Errorf("writer sees hidden planet %s via %s", hidden.ID, p.ID)
		}
	}
	if msg := callTool(t, cs, "planet_history", map[string]any{"planet": hidden.ID}, nil); !strings.Contains(msg, "no planet") {
		t.Errorf("writer read a hidden planet's history: %q", msg)
	}
	var overview struct{ War struct{ Planets int } }
	callTool(t, cs, "galaxy_overview", nil, &overview)
	if overview.War.Planets != len(rs.Planets)-1 {
		t.Errorf("overview counts %d planets for the writer", overview.War.Planets)
	}

	// A player without roles sees the public war, and nothing more.
	_, player := ts.register(t, newPlayerKey(t), "Bram", "")
	pcs, err := ts.mcpSession(t, ts.aiToken(t, player))
	if err != nil {
		t.Fatal(err)
	}
	if msg := callTool(t, pcs, "list_planets", nil, &planets); msg != "" || len(planets.Planets) != len(rs.Planets)-1 {
		t.Errorf("player sees %d planets (%q)", len(planets.Planets), msg)
	}
	for _, tool := range []string{"audit_log", "list_posts"} {
		if msg := callTool(t, pcs, tool, nil, nil); !strings.Contains(msg, "didn't allow this connection") {
			t.Errorf("player used %s: %q", tool, msg)
		}
	}

	// Administrator alone lets a GM's assistant see no more than a
	// player's.
	_, gm := ts.gmToken(t, "Ada")
	gcs, err := ts.mcpSession(t, ts.aiToken(t, gm))
	if err != nil {
		t.Fatal(err)
	}
	if msg := callTool(t, gcs, "list_planets", nil, &planets); msg != "" || len(planets.Planets) != len(rs.Planets)-1 {
		t.Errorf("GM sees %d planets (%q)", len(planets.Planets), msg)
	}
	var e Error
	if resp := ts.call(t, "POST", "/api/v1/me/ai-tokens", gm, AITokenRequest{Name: "audit", Scopes: &[]string{"audit:read"}}, &e); resp.StatusCode != http.StatusForbidden {
		t.Errorf("GM made an audit token without the AI permission: %d", resp.StatusCode)
	}

	// With Read galaxy, it sees hidden planets, but only through a
	// connection allowed to read the galaxy.
	ts.allowAI(t, "Gamemaster", "ai_read_galaxy")
	if msg := callTool(t, gcs, "list_planets", nil, &planets); msg != "" || len(planets.Planets) != len(rs.Planets)-1 {
		t.Errorf("old connection sees %d planets (%q)", len(planets.Planets), msg)
	}
	gcs, err = ts.mcpSession(t, ts.aiToken(t, gm))
	if err != nil {
		t.Fatal(err)
	}
	if msg := callTool(t, gcs, "list_planets", nil, &planets); msg != "" || len(planets.Planets) != len(rs.Planets) {
		t.Errorf("GM sees %d planets (%q)", len(planets.Planets), msg)
	}

	// A connection limited to the war map can't read the account.
	var narrow AITokenCreated
	if resp := ts.call(t, "POST", "/api/v1/me/ai-tokens", player, AITokenRequest{Name: "map", Scopes: &[]string{"war_map:read"}}, &narrow); resp.StatusCode != http.StatusCreated {
		t.Fatalf("narrow token: %d", resp.StatusCode)
	}
	ncs, err := ts.mcpSession(t, narrow.Secret)
	if err != nil {
		t.Fatal(err)
	}
	if msg := callTool(t, ncs, "my_account", nil, nil); !strings.Contains(msg, "didn't allow this connection to read your account") {
		t.Errorf("narrow connection read the account: %q", msg)
	}
	if msg := callTool(t, ncs, "galaxy_overview", nil, nil); msg != "" {
		t.Errorf("narrow connection: %q", msg)
	}

	// Taking an AI permission away stops connections that had it.
	if resp := ts.call(t, "PUT", "/api/v1/admin/roles/"+strconv.FormatInt(ts.roleID(t, console, "Writer"), 10), console, RoleDraft{Name: "Writer", Permissions: []string{"write_posts"}}, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("update role: %d", resp.StatusCode)
	}
	if msg := callTool(t, cs, "list_posts", nil, nil); !strings.Contains(msg, "don't let assistants read news") {
		t.Errorf("writer listed posts after losing the AI permission: %q", msg)
	}
}

// The areas list says what a player's assistant may use.
func TestMyAIAreas(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	ts.allowAI(t, "Gamemaster", "ai_write_news")
	_, gm := ts.gmToken(t, "Ada")
	_, player := ts.register(t, newPlayerKey(t), "Bram", "")

	allowed := func(token string) []string {
		var list AIAreaList
		if resp := ts.call(t, "GET", "/api/v1/me/ai-areas", token, nil, &list); resp.StatusCode != http.StatusOK || len(list.Areas) == 0 {
			t.Fatalf("areas: %d", resp.StatusCode)
		}
		var out []string
		for _, a := range list.Areas {
			for _, m := range []*AIAreaMode{a.Read, a.Write} {
				if m != nil && m.Allowed {
					out = append(out, m.Scope)
				}
			}
		}
		return out
	}
	if got := allowed(player); !slices.Equal(got, []string{"war_map:read", "account:read"}) {
		t.Errorf("player: %v", got)
	}
	if got := allowed(gm); !slices.Equal(got, []string{"war_map:read", "account:read", "news:read", "news:write"}) {
		t.Errorf("GM: %v", got)
	}

	// The role editor's catalog marks AI permissions.
	var roles RoleList
	ts.call(t, "GET", "/api/v1/admin/roles", gm, nil, &roles)
	i := slices.IndexFunc(roles.Permissions, func(p PermissionInfo) bool { return p.Id == "ai_publish_news" })
	if i < 0 || roles.Permissions[i].AiArea == nil || *roles.Permissions[i].AiArea != "news_publishing" || *roles.Permissions[i].AiMode != "write" ||
		roles.Permissions[i].Needs == nil || !slices.Equal(*roles.Permissions[i].Needs, []string{"publish_posts"}) || *roles.Permissions[i].AiTools {
		t.Errorf("ai_publish_news = %+v", roles.Permissions[i])
	}
}
