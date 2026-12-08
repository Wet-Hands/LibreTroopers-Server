package mcpserver

import (
	"context"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wet-hands/libretroopers-server/internal/roles"
)

// toolScopes are the areas and modes each tool uses, hidden planets
// included.
var toolScopes = map[string][]string{
	"galaxy_overview": {"war_map:read", "galaxy:read", "war:read"},
	"list_planets":    {"war_map:read", "galaxy:read", "war:read"},
	"planet_history":  {"war_map:read", "galaxy:read", "war:read"},
	"my_account":      {"account:read"},
	"list_posts":      {"news:read"},
	"audit_log":       {"audit:read"},
}

// The role editor says which AI permissions do nothing yet, from
// roles.AIAreas: keep it true to the tools.
func TestAIAreaTools(t *testing.T) {
	ctx := context.Background()
	m := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	(&server{}).addTools(m)
	ct, st := mcp.NewInMemoryTransports()
	if _, err := m.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cs.Close() }()
	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	used := map[string]bool{}
	for _, tool := range tools.Tools {
		scopes, ok := toolScopes[tool.Name]
		if !ok {
			t.Errorf("tool %s isn't in toolScopes", tool.Name)
		}
		for _, sc := range scopes {
			used[sc] = true
		}
		writes := slices.ContainsFunc(scopes, func(s string) bool { return strings.HasSuffix(s, ":write") })
		if tool.Annotations == nil || tool.Annotations.ReadOnlyHint == writes {
			t.Errorf("%s: read-only hint doesn't match its scopes", tool.Name)
		}
	}
	if len(tools.Tools) != len(toolScopes) {
		t.Errorf("%d tools, %d in toolScopes", len(tools.Tools), len(toolScopes))
	}
	for _, a := range roles.AIAreas {
		if got := used[roles.AIScope(a.ID, roles.AIRead)]; got != a.ReadTools {
			t.Errorf("%s: ReadTools = %v, tools read it: %v", a.ID, a.ReadTools, got)
		}
		if got := used[roles.AIScope(a.ID, roles.AIWrite)]; got != a.WriteTools {
			t.Errorf("%s: WriteTools = %v, tools write it: %v", a.ID, a.WriteTools, got)
		}
	}
}

func TestThin(t *testing.T) {
	for _, tc := range []struct {
		n, max int
		want   []int
	}{
		{0, 5, []int{}},
		{3, 5, []int{0, 1, 2}},
		{10, 4, []int{0, 3, 6, 9}},
		{101, 2, []int{0, 100}},
	} {
		if got := thin(tc.n, tc.max); !slices.Equal(got, tc.want) {
			t.Errorf("thin(%d, %d) = %v, want %v", tc.n, tc.max, got, tc.want)
		}
	}
}

func TestController(t *testing.T) {
	for want, owners := range map[string]map[string]int{
		"":      {},
		"brood": {"brood": 3, "union": 1},
		"union": {"union": 2},
	} {
		if got := controller(owners); got != want {
			t.Errorf("controller(%v) = %q, want %q", owners, got, want)
		}
	}
	if got := controller(map[string]int{"brood": 2, "union": 2, "rim": 1}); got != "" {
		t.Errorf("a tie gave %q", got)
	}
}

func TestExcerpt(t *testing.T) {
	if got := excerpt("Hold\n\nthe   line."); got != "Hold the line." {
		t.Errorf("excerpt = %q", got)
	}
	long := excerpt(strings.Repeat("é", ExcerptRunes+10))
	if utf8.RuneCountInString(long) != ExcerptRunes+1 || !strings.HasSuffix(long, "…") {
		t.Errorf("long excerpt has %d runes", utf8.RuneCountInString(long))
	}
}
