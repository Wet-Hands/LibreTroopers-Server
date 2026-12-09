package api

import (
	"encoding/json"
	"net/http"

	"github.com/wet-hands/libretroopers-server/internal/auth"
	"github.com/wet-hands/libretroopers-server/internal/players"
	"github.com/wet-hands/libretroopers-server/internal/ruleset"
	"github.com/wet-hands/libretroopers-server/internal/war"
)

// profile builds a Profile response.
func (s *Server) profile(r *http.Request, id string) (Profile, error) {
	p, err := players.GetProfile(r.Context(), s.deps.Store, id)
	if err != nil {
		return Profile{}, err
	}
	access, err := s.deps.Roles.Access(r.Context(), id)
	if err != nil {
		return Profile{}, err
	}
	role := ProfileRolePlayer
	if access.Admin() {
		role = ProfileRoleGm
	}
	var clan *ProfileClan
	if c, m, ok, err := s.deps.Clans.Of(r.Context(), id); err != nil {
		return Profile{}, err
	} else if ok {
		clan = &ProfileClan{Id: c.ID, Name: c.Name, Tag: c.Tag, LogoUrl: logoURL(c.ID, c.LogoHash), Rank: c.RankOf(m).Name}
	}
	return Profile{
		Clan:              clan,
		Id:                p.ID,
		Name:              p.Name,
		Role:              role,
		Roles:             heldRoles(access.Roles, s.deps.Roles.Now(), false),
		Permissions:       permissionNames(access.Permissions()),
		AdminPanel:        access.Staff(),
		TrustLevel:        int(p.TrustLevel),
		Probation:         p.OnProbation() && !access.Admin(),
		MissionsCompleted: int(p.MissionsCompleted),
		CreatedAt:         p.CreatedAt.UTC(),
		Progress: Progress{
			Xp:       p.XP,
			Level:    p.Level,
			Currency: p.Currency,
			Unlocks:  p.Unlocks,
		},
	}, nil
}

func (s *Server) writeSession(w http.ResponseWriter, r *http.Request, status int, sess auth.Session) {
	prof, err := s.profile(r, sess.PlayerID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, status, Session{Token: sess.Token, ExpiresAt: sess.ExpiresAt, Player: prof})
}

// warState converts a war snapshot to the API shape. Display data the
// database doesn't hold (faction names and colors, mission types) comes
// from the ruleset.
func (s *Server) warState(snap war.Snapshot, enlisted int) WarState {
	rs := s.deps.War.Ruleset()
	ws := WarState{
		Enlisted:       enlisted,
		Biomes:         make([]Biome, len(rs.Biomes)),
		MissionTypes:   make([]NamedEntry, len(rs.MissionTypes)),
		Status:         WarStateStatus(snap.State.Status),
		StartedAt:      nullTime(snap.State.StartedAt),
		EndedAt:        nullTime(snap.State.EndedAt),
		NextTickAt:     snap.NextTurnAt,
		AttackScope:    WarStateAttackScope(snap.Rules.AttackScope),
		Tick:           snap.State.Tick,
		Paused:         snap.State.Paused,
		TickMinutes:    s.cfg().War.TickMinutes,
		RulesetVersion: rs.Info.Version,
		Factions:       make([]Faction, len(rs.Factions)),
		Sectors:        make([]Sector, len(snap.Sectors)),
		Planets:        make([]Planet, 0, len(snap.Planets)),
		SupplyLines:    make([][]string, 0, len(snap.SupplyLines)),
		DefenseEvents:  make([]DefenseEvent, 0, len(snap.DefenseEvents)),
		MajorOrders:    make([]MajorOrder, len(snap.MajorOrders)),
		Events:         make([]WarEvent, 0, len(snap.Events)),
	}
	if snap.State.Outcome.Valid {
		o := WarStateOutcome(snap.State.Outcome.String)
		ws.Outcome = &o
	}
	if snap.State.LastTickAt.Valid {
		t := snap.State.LastTickAt.Time.UTC()
		ws.LastTickAt = &t
	}
	for i, f := range rs.Factions {
		ws.Factions[i] = Faction{Id: f.ID, Name: f.Name, Kind: FactionKind(f.Kind), Description: optional(f.Description)}
		if f.Color != "" {
			color := f.Color
			ws.Factions[i].Color = &color
		}
	}
	sectorInfo := make(map[string]string, len(rs.Sectors))
	for _, sec := range rs.Sectors {
		sectorInfo[sec.ID] = sec.Description
	}
	for i, sec := range snap.Sectors {
		ws.Sectors[i] = Sector{Id: sec.ID, Name: sec.Name, Description: optional(sectorInfo[sec.ID])}
	}
	for i, b := range rs.Biomes {
		ws.Biomes[i] = biome(b)
	}
	hidden := map[string]bool{}
	for _, p := range rs.Planets {
		if p.Hidden {
			hidden[p.ID] = true
		}
	}
	for i, m := range rs.MissionTypes {
		ws.MissionTypes[i] = NamedEntry{Id: m.ID, Name: m.Name, Description: optional(m.Description)}
	}
	for _, p := range snap.Planets {
		if hidden[p.ID] {
			continue
		}
		missionTypes := []string{}
		var description *string
		var size *float64
		if rp, ok := rs.Planet(p.ID); ok {
			missionTypes = rp.MissionTypes
			description = optional(rp.Description)
			if rp.Size != 0 && rp.Size != 1 {
				v := rp.Size
				size = &v
			}
		}
		ws.Planets = append(ws.Planets, Planet{
			Id:           p.ID,
			Name:         p.Name,
			Sector:       p.SectorID,
			Biome:        p.Biome,
			Owner:        p.OwnerFaction,
			Liberation:   p.Liberation,
			Position:     Position{X: p.PosX, Y: p.PosY},
			MissionTypes: missionTypes,
			Description:  description,
			Size:         size,
			Attackable:   snap.Attackable[p.ID],
		})
	}
	owners := sectorOwners(ws.Planets)
	for i := range ws.Sectors {
		ws.Sectors[i].Owner = optional(owners[ws.Sectors[i].Id])
	}
	for _, l := range snap.SupplyLines {
		if !hidden[l.PlanetA] && !hidden[l.PlanetB] {
			ws.SupplyLines = append(ws.SupplyLines, []string{l.PlanetA, l.PlanetB})
		}
	}
	for _, e := range snap.DefenseEvents {
		if hidden[e.PlanetID] {
			continue
		}
		ws.DefenseEvents = append(ws.DefenseEvents, DefenseEvent{
			Id:             e.ID,
			Planet:         e.PlanetID,
			Attacker:       e.Attacker,
			Progress:       e.Progress,
			TargetProgress: e.TargetProgress,
			Deadline:       e.Deadline.UTC(),
			StartedAt:      e.StartedAt.UTC(),
		})
	}
	for _, e := range snap.Events {
		if e.PlanetID.Valid && hidden[e.PlanetID.String] {
			continue
		}
		ws.Events = append(ws.Events, warEvent(e))
	}
	for i, o := range snap.MajorOrders {
		params := map[string]any{}
		if err := json.Unmarshal([]byte(o.Params), &params); err != nil {
			s.log.Warn("major order has invalid params", "id", o.ID, "err", err)
		}
		ws.MajorOrders[i] = MajorOrder{Id: o.ID, Kind: o.Kind, Params: params, Reward: o.Reward, Deadline: o.Deadline.UTC()}
	}
	return ws
}

func biome(b ruleset.Biome) Biome {
	return Biome{Id: b.ID, Name: b.Name, Description: optional(b.Description), Color: optional(b.Color)}
}

// sectorOwners gives each sector the faction holding most of its planets.
// A sector where two or more factions hold the same number has none. The
// web map works this out the same way (GalaxyMap.svelte).
func sectorOwners(planets []Planet) map[string]string {
	counts := map[string]map[string]int{}
	for _, p := range planets {
		if counts[p.Sector] == nil {
			counts[p.Sector] = map[string]int{}
		}
		counts[p.Sector][p.Owner]++
	}
	out := map[string]string{}
	for sector, byOwner := range counts {
		best, tied := "", false
		for owner, n := range byOwner {
			switch {
			case best == "" || n > byOwner[best]:
				best, tied = owner, false
			case n == byOwner[best]:
				tied = true
			}
		}
		if !tied {
			out[sector] = best
		}
	}
	return out
}
