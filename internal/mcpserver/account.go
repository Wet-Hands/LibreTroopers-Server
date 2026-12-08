package mcpserver

import (
	"context"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wet-hands/libretroopers-server/internal/players"
	"github.com/wet-hands/libretroopers-server/internal/roles"
)

// my_account

type accountIn struct{}

type accountOut struct {
	ID                string      `json:"id"`
	Name              string      `json:"name"`
	CreatedAt         string      `json:"created_at"`
	TrustLevel        int64       `json:"trust_level"`
	Probation         bool        `json:"probation" jsonschema:"on probation a player can't host missions and contributes at a reduced rate"`
	MissionsCompleted int64       `json:"missions_completed"`
	Progress          progressOut `json:"progress"`
	Clan              *clanOut    `json:"clan,omitempty"`
	Roles             []roleOut   `json:"roles" jsonschema:"the roles the player holds, highest first, besides Everyone"`
	Assistant         []string    `json:"assistant" jsonschema:"the areas and modes you may use now, such as news:read: those the player allowed this connection that their roles still let assistants use"`
}

type progressOut struct {
	XP       int64    `json:"xp"`
	Level    int64    `json:"level"`
	Currency int64    `json:"currency"`
	Unlocks  []string `json:"unlocks"`
}

type clanOut struct {
	Name string `json:"name"`
	Tag  string `json:"tag"`
	Rank string `json:"rank"`
}

type roleOut struct {
	Name      string `json:"name"`
	ExpiresAt string `json:"expires_at,omitempty"`
}

func (s *server) addAccountTools(m *mcp.Server) {
	mcp.AddTool(m, &mcp.Tool{
		Name:        "my_account",
		Title:       "My account",
		Description: "The player you act for: their name, progress (XP, level, currency, unlocks), clan, roles, and the areas you may read or write for them.",
		Annotations: readOnly,
	}, s.myAccount)
}

func (s *server) myAccount(ctx context.Context, req *mcp.CallToolRequest, _ accountIn) (*mcp.CallToolResult, accountOut, error) {
	const tool = "my_account"
	if err := needAI(req, "account", roles.AIRead); err != nil {
		return nil, accountOut{}, err
	}
	a := access(req)
	p, err := players.GetProfile(ctx, s.deps.Store, req.Extra.TokenInfo.UserID)
	if err != nil {
		return nil, accountOut{}, s.internal(tool, err)
	}
	out := accountOut{
		ID: p.ID, Name: p.Name, CreatedAt: utc(p.CreatedAt),
		TrustLevel: p.TrustLevel, Probation: p.OnProbation() && !a.Admin(), MissionsCompleted: p.MissionsCompleted,
		Progress:  progressOut{XP: p.XP, Level: p.Level, Currency: p.Currency, Unlocks: append([]string{}, p.Unlocks...)},
		Roles:     []roleOut{},
		Assistant: []string{},
	}
	if s.deps.Clans != nil {
		c, m, ok, err := s.deps.Clans.Of(ctx, p.ID)
		if err != nil {
			return nil, accountOut{}, s.internal(tool, err)
		}
		if ok {
			out.Clan = &clanOut{Name: c.Name, Tag: c.Tag, Rank: c.RankOf(m).Name}
		}
	}
	for _, h := range a.Roles {
		r := roleOut{Name: h.Name}
		if h.ExpiresAt.Valid {
			r.ExpiresAt = utc(h.ExpiresAt.Time)
		}
		out.Roles = append(out.Roles, r)
	}
	for _, sc := range a.AIScopes() {
		area, mode, _ := strings.Cut(sc, ":")
		if roles.ScopeAllows(scopes(req), area, roles.AIMode(mode)) {
			out.Assistant = append(out.Assistant, sc)
		}
	}
	return nil, out, nil
}
