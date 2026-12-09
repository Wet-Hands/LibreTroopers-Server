package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wet-hands/libretroopers-server/internal/news"
	"github.com/wet-hands/libretroopers-server/internal/players"
	"github.com/wet-hands/libretroopers-server/internal/roles"
	"github.com/wet-hands/libretroopers-server/internal/ruleset"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
	"github.com/wet-hands/libretroopers-server/internal/war"
)

// Tool limits.
const (
	DefaultHistoryHours = 72
	MaxHistoryHours     = 90 * 24
	DefaultHistoryPts   = 100
	MaxHistoryPts       = 500
	DefaultAuditEntries = 50
	MaxAuditEntries     = 200
	DefaultPosts        = 20
	MaxPosts            = 100
	ExcerptRunes        = 280
)

func (s *server) addTools(m *mcp.Server) {
	mcp.AddTool(m, &mcp.Tool{
		Name:        "galaxy_overview",
		Title:       "Galaxy overview",
		Description: "The galaxy at a glance: war status (preparing, running or ended; turn, paused, next turn, which planets players can attack, turn length in hours, war speed), the ruleset, every faction with the planets it holds, every sector with who controls it, biomes, mission types, active defense events and major orders, and player counts. Call this first.",
		Annotations: readOnly,
	}, s.galaxyOverview)
	mcp.AddTool(m, &mcp.Tool{
		Name:        "list_planets",
		Title:       "List planets",
		Description: "Planets with their current owner and liberation, sector, biome, resistance, starting owner, supply-line neighbors and whether they're hidden from players. Filter by sector or owner faction ID.",
		Annotations: readOnly,
	}, s.listPlanets)
	mcp.AddTool(m, &mcp.Tool{
		Name:        "planet_history",
		Title:       "Planet history",
		Description: "How a planet's liberation and owner changed over the last hours, recorded each war tick, thinned out evenly to at most max_points, plus every change of owner in the period.",
		Annotations: readOnly,
	}, s.planetHistory)
	mcp.AddTool(m, &mcp.Tool{
		Name:        "audit_log",
		Title:       "Audit log",
		Description: "What GMs, the command line and the server changed, newest first: planet edits, galaxy edits, pauses, settings, players, invites, posts. Page back with before.",
		Annotations: readOnly,
	}, s.auditLog)
	mcp.AddTool(m, &mcp.Tool{
		Name:        "list_posts",
		Title:       "List news posts",
		Description: "News posts GMs wrote, newest first, including drafts, scheduled and archived posts. Bodies are Markdown; by default only an excerpt is returned.",
		Annotations: readOnly,
	}, s.listPosts)
	s.addAccountTools(m)
}

// galaxy_overview

type overviewIn struct{}

type overviewOut struct {
	Galaxy        galaxyInfo     `json:"galaxy"`
	War           warStatus      `json:"war"`
	Ruleset       rulesetInfo    `json:"ruleset"`
	Factions      []factionOut   `json:"factions"`
	Sectors       []sectorOut    `json:"sectors"`
	Biomes        []namedOut     `json:"biomes"`
	MissionTypes  []namedOut     `json:"mission_types"`
	DefenseEvents []defenseOut   `json:"defense_events" jsonschema:"active defense events: an enemy attacking a planet the players hold"`
	MajorOrders   []majorOrdeOut `json:"major_orders" jsonschema:"active major orders: galaxy-wide goals for the players"`
	Players       playerCounts   `json:"players"`
}

type galaxyInfo struct {
	Name          string `json:"name"`
	ServerVersion string `json:"server_version"`
}

type warStatus struct {
	Status          string  `json:"status" jsonschema:"preparing (not started yet), running or ended; turns run only while running"`
	Outcome         string  `json:"outcome,omitempty" jsonschema:"once ended: victory, defeat or ended"`
	Tick            int64   `json:"tick" jsonschema:"the current turn's number"`
	Paused          bool    `json:"paused"`
	LastTickAt      string  `json:"last_tick_at,omitempty"`
	NextTickAt      string  `json:"next_tick_at,omitempty" jsonschema:"when the next turn is due, while the war runs"`
	AttackScope     string  `json:"attack_scope" jsonschema:"front_line: players can attack enemy planets with a supply line to a planet they hold; any: every enemy planet"`
	TurnHours       float64 `json:"turn_hours" jsonschema:"how long a turn lasts"`
	WarSpeed        float64 `json:"war_speed" jsonschema:"multiplier on how fast liberation moves"`
	ExpectedPlayers int     `json:"expected_players" jsonschema:"how many players the GM expects; scales the war's pace"`
	Planets         int     `json:"planets"`
}

type rulesetInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
	Edited  bool   `json:"edited" jsonschema:"true when GMs edited the galaxy in the admin panel"`
}

type factionOut struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Kind        string  `json:"kind" jsonschema:"player (the side players fight for) or enemy"`
	Aggression  float64 `json:"aggression,omitempty" jsonschema:"for enemies: how hard they attack"`
	Description string  `json:"description,omitempty"`
	Planets     int     `json:"planets" jsonschema:"planets it holds now"`
}

type sectorOut struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Planets     int            `json:"planets"`
	Owners      map[string]int `json:"owners" jsonschema:"planets held, by faction ID"`
	Controller  string         `json:"controller,omitempty" jsonschema:"the faction holding the most planets; empty while two or more tie"`
}

type namedOut struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type defenseOut struct {
	ID             int64   `json:"id"`
	Planet         string  `json:"planet"`
	Attacker       string  `json:"attacker"`
	Progress       float64 `json:"progress"`
	TargetProgress float64 `json:"target_progress"`
	Deadline       string  `json:"deadline"`
}

type majorOrdeOut struct {
	ID       int64          `json:"id"`
	Kind     string         `json:"kind"`
	Params   map[string]any `json:"params,omitempty"`
	Reward   int64          `json:"reward"`
	Deadline string         `json:"deadline"`
}

type playerCounts struct {
	Active  int `json:"active"`
	Pending int `json:"pending" jsonschema:"waiting for a GM to approve them"`
	GMs     int `json:"gms" jsonschema:"players with Administrator"`
}

func (s *server) galaxyOverview(ctx context.Context, req *mcp.CallToolRequest, _ overviewIn) (*mcp.CallToolResult, overviewOut, error) {
	const tool = "galaxy_overview"
	if err := needAI(req, "war_map", roles.AIRead); err != nil {
		return nil, overviewOut{}, err
	}
	rs := s.deps.War.Ruleset()
	snap, err := s.deps.War.Snapshot(ctx)
	if err != nil {
		return nil, overviewOut{}, s.internal(tool, err)
	}
	if !seesHidden(req) {
		snap.Planets = slices.DeleteFunc(snap.Planets, func(p db.Planet) bool {
			rp, ok := rs.Planet(p.ID)
			return ok && rp.Hidden
		})
		snap.DefenseEvents = slices.DeleteFunc(snap.DefenseEvents, func(e db.DefenseEvent) bool {
			rp, ok := rs.Planet(e.PlanetID)
			return ok && rp.Hidden
		})
	}
	cfg := s.deps.Settings.Config()
	out := overviewOut{
		Galaxy: galaxyInfo{Name: cfg.Galaxy.Name, ServerVersion: s.deps.Version},
		War: warStatus{
			Status: snap.State.Status, Outcome: snap.State.Outcome.String, AttackScope: snap.Rules.AttackScope,
			Tick: snap.State.Tick, Paused: snap.State.Paused,
			TurnHours: cfg.War.TurnHours, WarSpeed: cfg.War.WarSpeed, ExpectedPlayers: cfg.War.MinPlayers,
			Planets: len(snap.Planets),
		},
		Ruleset:       rulesetInfo{ID: rs.Info.ID, Name: rs.Info.Name, Version: rs.Info.Version},
		Factions:      make([]factionOut, len(rs.Factions)),
		Sectors:       make([]sectorOut, len(rs.Sectors)),
		Biomes:        make([]namedOut, len(rs.Biomes)),
		MissionTypes:  make([]namedOut, len(rs.MissionTypes)),
		DefenseEvents: make([]defenseOut, len(snap.DefenseEvents)),
		MajorOrders:   make([]majorOrdeOut, len(snap.MajorOrders)),
	}
	if snap.State.LastTickAt.Valid {
		out.War.LastTickAt = utc(snap.State.LastTickAt.Time)
	}
	if snap.NextTurnAt != nil {
		out.War.NextTickAt = utc(*snap.NextTurnAt)
	}
	if src, ok := s.deps.War.RulesetSource(); ok {
		out.Ruleset.Edited = src.Edited
	}

	held := map[string]int{}
	bySector := map[string]map[string]int{}
	for _, p := range snap.Planets {
		held[p.OwnerFaction]++
		if bySector[p.SectorID] == nil {
			bySector[p.SectorID] = map[string]int{}
		}
		bySector[p.SectorID][p.OwnerFaction]++
	}
	for i, f := range rs.Factions {
		out.Factions[i] = factionOut{ID: f.ID, Name: f.Name, Kind: f.Kind, Aggression: f.Aggression, Description: f.Description, Planets: held[f.ID]}
	}
	for i, sec := range rs.Sectors {
		owners := bySector[sec.ID]
		if owners == nil {
			owners = map[string]int{}
		}
		so := sectorOut{ID: sec.ID, Name: sec.Name, Description: sec.Description, Owners: owners, Controller: controller(owners)}
		for _, n := range owners {
			so.Planets += n
		}
		out.Sectors[i] = so
	}
	for i, b := range rs.Biomes {
		out.Biomes[i] = namedOut{ID: b.ID, Name: b.Name, Description: b.Description}
	}
	for i, mt := range rs.MissionTypes {
		out.MissionTypes[i] = namedOut{ID: mt.ID, Name: mt.Name, Description: mt.Description}
	}
	for i, e := range snap.DefenseEvents {
		out.DefenseEvents[i] = defenseOut{ID: e.ID, Planet: e.PlanetID, Attacker: e.Attacker, Progress: e.Progress, TargetProgress: e.TargetProgress, Deadline: utc(e.Deadline)}
	}
	for i, o := range snap.MajorOrders {
		mo := majorOrdeOut{ID: o.ID, Kind: o.Kind, Reward: o.Reward, Deadline: utc(o.Deadline)}
		_ = json.Unmarshal([]byte(o.Params), &mo.Params) // a bad params column just leaves them out
		out.MajorOrders[i] = mo
	}

	list, err := s.deps.Admin.ListPlayers(ctx, "")
	if err != nil {
		return nil, overviewOut{}, s.internal(tool, err)
	}
	now := time.Now()
	for _, p := range list {
		if p.Status == players.StatusPending {
			out.Players.Pending++
		} else {
			out.Players.Active++
		}
		if slices.ContainsFunc(p.Roles, func(h roles.Held) bool { return h.Active(now) && h.Has(roles.Administrator) }) {
			out.Players.GMs++
		}
	}
	return nil, out, nil
}

// controller is the faction holding the most planets, or "" on a tie.
func controller(owners map[string]int) string {
	best, bestN, tie := "", 0, false
	for f, n := range owners {
		switch {
		case n > bestN:
			best, bestN, tie = f, n, false
		case n == bestN:
			tie = true
		}
	}
	if tie {
		return ""
	}
	return best
}

// list_planets

type listPlanetsIn struct {
	Sector string `json:"sector,omitempty" jsonschema:"only planets in this sector (its ID)"`
	Owner  string `json:"owner,omitempty" jsonschema:"only planets this faction (its ID) holds now"`
}

type listPlanetsOut struct {
	Planets []planetOut `json:"planets"`
}

type planetOut struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Sector          string   `json:"sector"`
	Biome           string   `json:"biome"`
	Owner           string   `json:"owner" jsonschema:"faction ID holding it now"`
	Liberation      float64  `json:"liberation" jsonschema:"0 to 100: how far attackers are toward taking it"`
	Resistance      float64  `json:"resistance" jsonschema:"liberation it regains per hour"`
	StartOwner      string   `json:"start_owner"`
	StartLiberation float64  `json:"start_liberation"`
	Neighbors       []string `json:"neighbors" jsonschema:"planet IDs it shares a supply line with"`
	Attackable      bool     `json:"attackable,omitempty" jsonschema:"an enemy planet the players can attack now"`
	Hidden          bool     `json:"hidden,omitempty" jsonschema:"left off the public map"`
	MissionTypes    []string `json:"mission_types"`
	Description     string   `json:"description,omitempty"`
	X               float64  `json:"x"`
	Y               float64  `json:"y"`
}

func (s *server) listPlanets(ctx context.Context, req *mcp.CallToolRequest, in listPlanetsIn) (*mcp.CallToolResult, listPlanetsOut, error) {
	if err := needAI(req, "war_map", roles.AIRead); err != nil {
		return nil, listPlanetsOut{}, err
	}
	rs := s.deps.War.Ruleset()
	hidden := seesHidden(req)
	if in.Sector != "" && !slices.ContainsFunc(rs.Sectors, func(sec ruleset.Sector) bool { return sec.ID == in.Sector }) {
		return nil, listPlanetsOut{}, fmt.Errorf("no sector %q; galaxy_overview lists them", in.Sector)
	}
	if in.Owner != "" {
		if _, ok := rs.Faction(in.Owner); !ok {
			return nil, listPlanetsOut{}, fmt.Errorf("no faction %q; galaxy_overview lists them", in.Owner)
		}
	}
	snap, err := s.deps.War.Snapshot(ctx)
	if err != nil {
		return nil, listPlanetsOut{}, s.internal("list_planets", err)
	}
	type state struct {
		owner      string
		liberation float64
	}
	current := make(map[string]state, len(snap.Planets))
	for _, p := range snap.Planets {
		current[p.ID] = state{p.OwnerFaction, p.Liberation}
	}
	neighbors := map[string][]string{}
	for _, l := range rs.SupplyLines {
		neighbors[l[0]] = append(neighbors[l[0]], l[1])
		neighbors[l[1]] = append(neighbors[l[1]], l[0])
	}

	out := listPlanetsOut{Planets: []planetOut{}}
	for i := range rs.Planets {
		rp := &rs.Planets[i]
		cur, ok := current[rp.ID]
		if !ok {
			cur = state{rp.Owner, rs.StartingLiberation(rp)}
		}
		if (in.Sector != "" && rp.Sector != in.Sector) || (in.Owner != "" && cur.owner != in.Owner) || (rp.Hidden && !hidden) {
			continue
		}
		n := []string{}
		for _, id := range neighbors[rp.ID] {
			if np, ok := rs.Planet(id); ok && (!np.Hidden || hidden) {
				n = append(n, id)
			}
		}
		sort.Strings(n)
		out.Planets = append(out.Planets, planetOut{
			ID: rp.ID, Name: rp.Name, Sector: rp.Sector, Biome: rp.Biome,
			Owner: cur.owner, Liberation: cur.liberation, Resistance: rp.Resistance,
			StartOwner: rp.Owner, StartLiberation: rs.StartingLiberation(rp),
			Neighbors: n, Attackable: snap.Attackable[rp.ID], Hidden: rp.Hidden, MissionTypes: append([]string{}, rp.MissionTypes...),
			Description: rp.Description, X: rp.Position.X, Y: rp.Position.Y,
		})
	}
	return nil, out, nil
}

// planet_history

type historyIn struct {
	Planet    string `json:"planet" jsonschema:"the planet's ID"`
	Hours     int    `json:"hours,omitempty" jsonschema:"how far back to look; default 72, at most 2160 (90 days)"`
	MaxPoints int    `json:"max_points,omitempty" jsonschema:"most points to return; default 100, at most 500"`
}

type historyOut struct {
	Planet       string           `json:"planet"`
	From         string           `json:"from"`
	To           string           `json:"to"`
	Recorded     int              `json:"recorded" jsonschema:"points recorded in the period, before thinning"`
	Points       []historyPoint   `json:"points"`
	OwnerChanges []ownerChangeOut `json:"owner_changes"`
}

type historyPoint struct {
	Tick       int64   `json:"tick"`
	At         string  `json:"at"`
	Owner      string  `json:"owner"`
	Liberation float64 `json:"liberation"`
}

type ownerChangeOut struct {
	Tick int64  `json:"tick"`
	At   string `json:"at"`
	From string `json:"from"`
	To   string `json:"to"`
}

func (s *server) planetHistory(ctx context.Context, req *mcp.CallToolRequest, in historyIn) (*mcp.CallToolResult, historyOut, error) {
	if err := needAI(req, "war_map", roles.AIRead); err != nil {
		return nil, historyOut{}, err
	}
	if rp, ok := s.deps.War.Ruleset().Planet(in.Planet); ok && rp.Hidden && !seesHidden(req) {
		return nil, historyOut{}, fmt.Errorf("no planet %q; list_planets lists them", in.Planet)
	}
	hours := in.Hours
	if hours == 0 {
		hours = DefaultHistoryHours
	}
	if hours < 1 || hours > MaxHistoryHours {
		return nil, historyOut{}, fmt.Errorf("hours must be 1 to %d", MaxHistoryHours)
	}
	maxPts := in.MaxPoints
	if maxPts == 0 {
		maxPts = DefaultHistoryPts
	}
	if maxPts < 2 || maxPts > MaxHistoryPts {
		return nil, historyOut{}, fmt.Errorf("max_points must be 2 to %d", MaxHistoryPts)
	}
	to := time.Now().UTC()
	from := to.Add(-time.Duration(hours) * time.Hour)
	rows, err := s.deps.War.History(ctx, in.Planet, from, to)
	if err != nil {
		if errors.Is(err, war.ErrUnknownPlanet) {
			return nil, historyOut{}, fmt.Errorf("no planet %q; list_planets lists them", in.Planet)
		}
		return nil, historyOut{}, s.internal("planet_history", err)
	}
	out := historyOut{Planet: in.Planet, From: utc(from), To: utc(to), Recorded: len(rows), Points: []historyPoint{}, OwnerChanges: []ownerChangeOut{}}
	for i := 1; i < len(rows); i++ {
		if rows[i].OwnerFaction != rows[i-1].OwnerFaction {
			out.OwnerChanges = append(out.OwnerChanges, ownerChangeOut{Tick: rows[i].Tick, At: utc(rows[i].RecordedAt), From: rows[i-1].OwnerFaction, To: rows[i].OwnerFaction})
		}
	}
	for _, i := range thin(len(rows), maxPts) {
		r := rows[i]
		out.Points = append(out.Points, historyPoint{Tick: r.Tick, At: utc(r.RecordedAt), Owner: r.OwnerFaction, Liberation: r.Liberation})
	}
	return nil, out, nil
}

// thin picks at most max indexes out of n, evenly spread, keeping the
// first and last.
func thin(n, max int) []int {
	if n <= max {
		idx := make([]int, n)
		for i := range idx {
			idx[i] = i
		}
		return idx
	}
	idx := make([]int, max)
	for i := range idx {
		idx[i] = i * (n - 1) / (max - 1)
	}
	return idx
}

// audit_log

type auditIn struct {
	Limit  int   `json:"limit,omitempty" jsonschema:"entries to return; default 50, at most 200"`
	Before int64 `json:"before,omitempty" jsonschema:"only entries older than this entry ID, to page back"`
}

type auditOut struct {
	Entries    []auditEntry `json:"entries"`
	NextBefore int64        `json:"next_before,omitempty" jsonschema:"pass as before for the next page; absent on the last page"`
}

type auditEntry struct {
	ID        int64          `json:"id"`
	At        string         `json:"at"`
	Actor     string         `json:"actor" jsonschema:"account ID, or cli, server or console"`
	ActorName string         `json:"actor_name,omitempty"`
	Action    string         `json:"action"`
	Details   map[string]any `json:"details"`
}

func (s *server) auditLog(ctx context.Context, req *mcp.CallToolRequest, in auditIn) (*mcp.CallToolResult, auditOut, error) {
	const tool = "audit_log"
	if err := needAI(req, "audit", roles.AIRead); err != nil {
		return nil, auditOut{}, err
	}
	limit := in.Limit
	if limit == 0 {
		limit = DefaultAuditEntries
	}
	if limit < 1 || limit > MaxAuditEntries {
		return nil, auditOut{}, fmt.Errorf("limit must be 1 to %d", MaxAuditEntries)
	}
	entries, err := s.deps.Admin.AuditLog(ctx, in.Before, limit)
	if err != nil {
		return nil, auditOut{}, s.internal(tool, err)
	}
	list, err := s.deps.Store.ListPlayers(ctx)
	if err != nil {
		return nil, auditOut{}, s.internal(tool, err)
	}
	names := make(map[string]string, len(list))
	for _, p := range list {
		names[p.ID] = p.Name
	}
	out := auditOut{Entries: make([]auditEntry, len(entries))}
	for i, e := range entries {
		details := map[string]any{}
		if err := json.Unmarshal([]byte(e.Details), &details); err != nil {
			details = map[string]any{"raw": e.Details}
		}
		out.Entries[i] = auditEntry{ID: e.ID, At: utc(e.At), Actor: e.Actor, ActorName: names[e.Actor], Action: e.Action, Details: details}
	}
	if len(entries) == limit {
		out.NextBefore = entries[len(entries)-1].ID
	}
	return nil, out, nil
}

// list_posts

type postsIn struct {
	State       string `json:"state,omitempty" jsonschema:"only posts in this state: draft, published, scheduled or archived"`
	IncludeBody bool   `json:"include_body,omitempty" jsonschema:"return whole bodies, not excerpts"`
	Limit       int    `json:"limit,omitempty" jsonschema:"posts to return; default 20, at most 100"`
}

type postsOut struct {
	Posts []postOut `json:"posts"`
}

type postOut struct {
	ID        int64  `json:"id"`
	Title     string `json:"title"`
	State     string `json:"state"`
	Pinned    bool   `json:"pinned,omitempty"`
	PublishAt string `json:"publish_at,omitempty"`
	UpdatedAt string `json:"updated_at"`
	Body      string `json:"body,omitempty"`
	Excerpt   string `json:"excerpt,omitempty"`
}

func (s *server) listPosts(ctx context.Context, req *mcp.CallToolRequest, in postsIn) (*mcp.CallToolResult, postsOut, error) {
	if err := needAI(req, "news", roles.AIRead); err != nil {
		return nil, postsOut{}, err
	}
	switch in.State {
	case "", news.StatusDraft, news.StatusPublished, news.StateScheduled, news.StatusArchived:
	default:
		return nil, postsOut{}, fmt.Errorf("state must be draft, published, scheduled or archived")
	}
	limit := in.Limit
	if limit == 0 {
		limit = DefaultPosts
	}
	if limit < 1 || limit > MaxPosts {
		return nil, postsOut{}, fmt.Errorf("limit must be 1 to %d", MaxPosts)
	}
	all, err := s.deps.News.List(ctx)
	if err != nil {
		return nil, postsOut{}, s.internal("list_posts", err)
	}
	now := s.deps.News.Now()
	out := postsOut{Posts: []postOut{}}
	for _, p := range all {
		state := news.State(p, now)
		if in.State != "" && state != in.State {
			continue
		}
		po := postOut{ID: p.ID, Title: p.Title, State: state, Pinned: p.Pinned != 0, UpdatedAt: utc(p.UpdatedAt)}
		if p.PublishAt.Valid {
			po.PublishAt = utc(p.PublishAt.Time)
		}
		if in.IncludeBody {
			po.Body = p.Body
		} else {
			po.Excerpt = excerpt(p.Body)
		}
		out.Posts = append(out.Posts, po)
		if len(out.Posts) == limit {
			break
		}
	}
	return nil, out, nil
}

// excerpt is the start of a post's body, on one line.
func excerpt(body string) string {
	body = strings.Join(strings.Fields(body), " ")
	if utf8.RuneCountInString(body) <= ExcerptRunes {
		return body
	}
	r := []rune(body)
	return string(r[:ExcerptRunes]) + "…"
}
