package roles

import (
	"slices"
	"strings"
)

// AI permissions say what a player's AI assistant may read or write, by
// area. They are separate from what the player may do themselves, and an
// assistant needs both: an AI permission does nothing unless its owner
// also has the area's own permission (Needs), so an assistant never gets
// more than its owner. Administrator doesn't imply them: letting an
// assistant act is a choice even for administrators. A connection can
// also be narrower than its owner's roles (see the auth package's
// scopes).
//
// Some things are never open to assistants, whatever the roles say:
// roles, sign-in settings, account keys and deletion, bans, galaxy
// settings, and AI access itself. There are no AI permissions for them.

// The AI permissions.
const (
	AIReadWarMap   Permission = "ai_read_war_map"
	AIReadAccount  Permission = "ai_read_account"
	AIReadWar      Permission = "ai_read_war"
	AIWriteWar     Permission = "ai_write_war"
	AIReadGalaxy   Permission = "ai_read_galaxy"
	AIWriteGalaxy  Permission = "ai_write_galaxy"
	AIReadNews     Permission = "ai_read_news"
	AIWriteNews    Permission = "ai_write_news"
	AIPublishNews  Permission = "ai_publish_news"
	AIReadPlayers  Permission = "ai_read_players"
	AIWritePlayers Permission = "ai_write_players"
	AIReadAudit    Permission = "ai_read_audit"
)

// AIMode is reading or writing an area.
type AIMode string

// The modes. Writing an area includes reading it.
const (
	AIRead  AIMode = "read"
	AIWrite AIMode = "write"
)

// AIArea is a part of the galaxy an assistant may read or write.
type AIArea struct {
	// ID names the area in connection scopes, as "<id>:read".
	ID    string
	Label string
	// Read and Write are the AI permissions for the area; either may be
	// "" where the mode doesn't apply.
	Read, Write Permission
	ReadHelp    string
	WriteHelp   string
	// WriteLabel names writing the area where "Write <area>" reads badly.
	WriteLabel string
	// ReadNeeds and WriteNeeds are the player's own permissions the
	// assistant's owner needs one of; none means any player.
	ReadNeeds, WriteNeeds []Permission
	// ReadTools and WriteTools say whether assistants have tools for the
	// mode yet, so the role editor can say when a box does nothing so
	// far. The mcpserver package's tests keep them true to its tools.
	ReadTools, WriteTools bool
}

// AIAreas lists the areas, in the order the role editor shows them.
var AIAreas = []AIArea{
	{
		ID: "war_map", Label: "War map", Read: AIReadWarMap,
		ReadHelp:  "The public war: planets, sectors, factions and their history.",
		ReadTools: true,
	},
	{
		ID: "account", Label: "Your account", Read: AIReadAccount,
		ReadHelp:  "The player's own profile, progress, clan and roles.",
		ReadTools: true,
	},
	{
		ID: "war", Label: "War", Read: AIReadWar, Write: AIWriteWar,
		ReadHelp:   "Hidden planets, as running the war shows them.",
		WriteHelp:  "Pause and resume the war, and set planets' owner and liberation.",
		ReadNeeds:  []Permission{ManageWar},
		WriteNeeds: []Permission{ManageWar},
		ReadTools:  true,
	},
	{
		ID: "galaxy", Label: "Galaxy", Read: AIReadGalaxy, Write: AIWriteGalaxy,
		ReadHelp:   "Hidden planets, and the whole galaxy as defined.",
		WriteHelp:  "Edit planets, sectors, factions, biomes and the map.",
		ReadNeeds:  []Permission{ManageGalaxy},
		WriteNeeds: []Permission{ManageGalaxy},
		ReadTools:  true,
	},
	{
		ID: "news", Label: "News", Read: AIReadNews, Write: AIWriteNews,
		ReadHelp:   "Drafts and scheduled posts.",
		WriteHelp:  "Write and edit drafts, without publishing.",
		ReadNeeds:  []Permission{WritePosts, PublishPosts},
		WriteNeeds: []Permission{WritePosts, PublishPosts},
		ReadTools:  true,
	},
	{
		ID: "news_publishing", Label: "News publishing", Write: AIPublishNews, WriteLabel: "Publish news",
		WriteHelp:  "Publish, schedule and archive posts, for every player to see.",
		WriteNeeds: []Permission{PublishPosts},
	},
	{
		ID: "players", Label: "Players", Read: AIReadPlayers, Write: AIWritePlayers,
		ReadHelp:   "The player list, accounts waiting for approval, and bans.",
		WriteHelp:  "Approve or turn away players, and make invites.",
		ReadNeeds:  []Permission{ApprovePlayers, ManageInvites, BanPlayers, ManageAccounts, ManageRoles},
		WriteNeeds: []Permission{ApprovePlayers, ManageInvites},
	},
	{
		ID: "audit", Label: "Audit log", Read: AIReadAudit,
		ReadHelp:  "What GMs, the command line and the server changed.",
		ReadNeeds: []Permission{ViewAudit},
		ReadTools: true,
	},
}

// aiInfos are the AI permissions' catalog entries.
func aiInfos() []Info {
	var out []Info
	for _, a := range AIAreas {
		if a.Read != "" {
			out = append(out, Info{ID: a.Read, Group: aiGroup, Label: "Read " + strings.ToLower(a.Label), Help: a.ReadHelp, AIArea: a.ID, AIMode: AIRead, Needs: a.ReadNeeds})
		}
		if a.Write != "" {
			label := a.WriteLabel
			if label == "" {
				label = "Write " + strings.ToLower(a.Label)
			}
			out = append(out, Info{ID: a.Write, Group: aiGroup, Label: label, Help: a.WriteHelp, AIArea: a.ID, AIMode: AIWrite, Needs: a.WriteNeeds})
		}
	}
	return out
}

const aiGroup = "AI assistants"

// IsAI reports whether p is an AI permission.
func IsAI(p Permission) bool { return strings.HasPrefix(string(p), "ai_") }

// FindAIArea returns the area with the ID.
func FindAIArea(id string) (AIArea, bool) {
	i := slices.IndexFunc(AIAreas, func(a AIArea) bool { return a.ID == id })
	if i < 0 {
		return AIArea{}, false
	}
	return AIAreas[i], true
}

// AI reports whether the player's roles let their assistant use an area
// in a mode: they hold the AI permission (writing includes reading), and
// have one of the permissions the area needs themselves.
func (a Access) AI(area string, mode AIMode) bool {
	ar, ok := FindAIArea(area)
	if !ok {
		return false
	}
	granted, needs := false, ar.ReadNeeds
	switch mode {
	case AIRead:
		// Areas without reading of their own, like publishing, are read
		// through another area.
		granted = ar.Read != "" && (a.perms[ar.Read] || ar.Write != "" && a.perms[ar.Write])
	case AIWrite:
		granted, needs = ar.Write != "" && a.perms[ar.Write], ar.WriteNeeds
	}
	if !granted {
		return false
	}
	return len(needs) == 0 || slices.ContainsFunc(needs, a.Has)
}

// UsesAI reports whether the player may connect an assistant at all:
// their roles let one read something.
func (a Access) UsesAI() bool {
	return len(a.AIScopes()) > 0
}

// AIScope names an area and mode in a connection's scope, such as
// "news:write".
func AIScope(area string, mode AIMode) string { return area + ":" + string(mode) }

// AllAIScopes lists every scope, in area order.
func AllAIScopes() []string {
	var out []string
	for _, a := range AIAreas {
		if a.Read != "" {
			out = append(out, AIScope(a.ID, AIRead))
		}
		if a.Write != "" {
			out = append(out, AIScope(a.ID, AIWrite))
		}
	}
	return out
}

// AIReadScopes lists every area's read scope.
func AIReadScopes() []string {
	var out []string
	for _, s := range AllAIScopes() {
		if strings.HasSuffix(s, ":"+string(AIRead)) {
			out = append(out, s)
		}
	}
	return out
}

// AIScopes lists the scopes the player's roles allow now.
func (a Access) AIScopes() []string {
	var out []string
	for _, s := range AllAIScopes() {
		area, mode, _ := strings.Cut(s, ":")
		if a.AI(area, AIMode(mode)) {
			out = append(out, s)
		}
	}
	return out
}

// ScopeAllows reports whether a connection's scopes cover an area in a
// mode; a write scope covers reading too.
func ScopeAllows(scopes []string, area string, mode AIMode) bool {
	if slices.Contains(scopes, AIScope(area, mode)) {
		return true
	}
	return mode == AIRead && slices.Contains(scopes, AIScope(area, AIWrite))
}

// NormalizeAIScopes checks a list of scopes and returns it without
// duplicates, in area order. It reports the first scope it doesn't know.
func NormalizeAIScopes(scopes []string) ([]string, string) {
	all := AllAIScopes()
	for _, s := range scopes {
		if !slices.Contains(all, s) {
			return nil, s
		}
	}
	var out []string
	for _, s := range all {
		if slices.Contains(scopes, s) {
			out = append(out, s)
		}
	}
	return out, ""
}
