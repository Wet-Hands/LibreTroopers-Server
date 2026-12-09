package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/admin"
	"github.com/wet-hands/libretroopers-server/internal/auth"
	"github.com/wet-hands/libretroopers-server/internal/config"
	"github.com/wet-hands/libretroopers-server/internal/players"
	"github.com/wet-hands/libretroopers-server/internal/roles"
	"github.com/wet-hands/libretroopers-server/internal/ruleset"
	"github.com/wet-hands/libretroopers-server/internal/settings"
	"github.com/wet-hands/libretroopers-server/internal/war"
)

// The admin panel's API. Every handler starts with require, naming the
// permissions that allow it.

// require authenticates the request and checks the caller has at least
// one of perms, or, with none given, can use the admin panel at all. On
// failure it has already answered.
func (s *Server) require(w http.ResponseWriter, r *http.Request, perms ...roles.Permission) (auth.Principal, roles.Access, bool) {
	p, err := s.deps.Auth.Authenticate(r.Context(), bearerToken(r))
	if err != nil {
		s.fail(w, r, err)
		return auth.Principal{}, roles.Access{}, false
	}
	access, err := s.deps.Roles.Access(r.Context(), p.PlayerID)
	if err != nil {
		s.fail(w, r, err)
		return auth.Principal{}, roles.Access{}, false
	}
	allowed := len(perms) == 0 && access.Staff()
	for _, perm := range perms {
		allowed = allowed || access.Has(perm)
	}
	if !allowed {
		msg := "you don't have permission to do that"
		if !access.Staff() {
			msg = "your roles don't let you use the admin panel"
		}
		writeError(w, http.StatusForbidden, "forbidden", msg)
		return auth.Principal{}, roles.Access{}, false
	}
	return p, access, true
}

// failAdmin answers errors from admin actions. It reports false for
// errors it doesn't know.
func failAdmin(w http.ResponseWriter, err error) bool {
	var (
		adminErr   *admin.Error
		invalid    *war.InvalidEditError
		inUse      *ruleset.InUseError
		badSetting *settings.InvalidError
	)
	switch {
	case errors.As(err, &adminErr):
		writeError(w, adminErr.Status, adminErr.Code, adminErr.Message)
	case errors.As(err, &invalid):
		problems := strings.Split(invalid.Error(), "\n")
		writeJSON(w, http.StatusUnprocessableEntity, Error{
			Error:   "invalid_ruleset",
			Message: "the change would leave the ruleset broken: " + strings.Join(problems, "; "),
			Details: &map[string]any{"problems": problems},
		})
	case errors.As(err, &inUse):
		writeError(w, http.StatusConflict, "in_use", inUse.Error())
	case errors.Is(err, ruleset.ErrNotFound), errors.Is(err, war.ErrUnknownPlanet):
		writeError(w, http.StatusNotFound, "not_found", "no such entry in the ruleset")
	case errors.Is(err, war.ErrNotEditable):
		writeError(w, http.StatusConflict, "not_editable", err.Error())
	case errors.Is(err, settings.ErrUnknownKey):
		writeError(w, http.StatusNotFound, "not_found", "no such setting")
	case errors.As(err, &badSetting):
		writeError(w, http.StatusBadRequest, "invalid_value", badSetting.Error())
	case errors.Is(err, players.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "no such player")
	default:
		return false
	}
	return true
}

// AdminOverview implements ServerInterface.
func (s *Server) AdminOverview(w http.ResponseWriter, r *http.Request) {
	p, access, ok := s.require(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	me, err := s.adminMe(r, p)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	list, err := s.deps.Admin.ListPlayers(ctx, "")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var counts PlayerCounts
	now := s.deps.Roles.Now()
	for _, pl := range list {
		if pl.Status == players.StatusPending {
			counts.Pending++
		} else {
			counts.Active++
		}
		if slices.ContainsFunc(pl.Roles, func(h roles.Held) bool { return h.Active(now) && h.Has(roles.Administrator) }) {
			counts.Gms++
		}
		if pl.Ban != nil {
			counts.Banned++
		}
	}
	snap, err := s.deps.War.Snapshot(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	cfg := s.cfg()
	status := WarStatus{
		Status: WarStatusStatus(snap.State.Status), Tick: snap.State.Tick, Paused: snap.State.Paused,
		TickMinutes: cfg.War.TickMinutes, Planets: len(snap.Planets), NextTickAt: snap.NextTurnAt,
	}
	if snap.State.LastTickAt.Valid {
		t := snap.State.LastTickAt.Time.UTC()
		status.LastTickAt = &t
	}
	warnings := append([]string{}, s.deps.Warnings...)
	writeJSON(w, http.StatusOK, AdminOverview{
		GalaxyName:         cfg.Galaxy.Name,
		ServerVersion:      s.deps.Version,
		Registration:       AdminOverviewRegistration(cfg.Galaxy.Registration),
		Me:                 me,
		Permissions:        permissionNames(access.Permissions()),
		Players:            counts,
		War:                status,
		Ruleset:            s.rulesetInfo(),
		OverriddenSettings: s.deps.Settings.Overridden(),
		Warnings:           warnings,
	})
}

// adminMe describes the GM making the request.
func (s *Server) adminMe(r *http.Request, p auth.Principal) (AdminPlayer, error) {
	if p.PlayerID == admin.ConsoleID {
		return AdminPlayer{Id: p.PlayerID, Name: "Server console", Roles: []HeldRole{}, Status: AdminPlayerStatusActive, LoggedIn: true, Keys: []AdminKey{}, Identities: []AdminIdentity{}}, nil
	}
	pl, err := s.deps.Admin.GetPlayer(r.Context(), p.PlayerID)
	if err != nil {
		return AdminPlayer{}, err
	}
	return s.adminPlayer(r, pl)
}

// AdminListPlayers implements ServerInterface.
func (s *Server) AdminListPlayers(w http.ResponseWriter, r *http.Request, params AdminListPlayersParams) {
	if _, _, ok := s.require(w, r, roles.ApprovePlayers, roles.BanPlayers, roles.ManageAccounts, roles.ManageRoles); !ok {
		return
	}
	status := ""
	if params.Status != nil {
		status = string(*params.Status)
	}
	list, err := s.deps.Admin.ListPlayers(r.Context(), status)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	names, err := s.providerNames(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := AdminPlayerList{Players: make([]AdminPlayer, len(list))}
	for i, pl := range list {
		out.Players[i] = adminPlayerWith(pl, names)
	}
	writeJSON(w, http.StatusOK, out)
}

// AdminApprovePlayer implements ServerInterface.
func (s *Server) AdminApprovePlayer(w http.ResponseWriter, r *http.Request, player PlayerID) {
	p, _, ok := s.require(w, r, roles.ApprovePlayers)
	if !ok {
		return
	}
	pl, err := s.deps.Admin.Approve(r.Context(), p.PlayerID, player)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeAdminPlayer(w, r, pl)
}

// AdminRejectPlayer implements ServerInterface.
func (s *Server) AdminRejectPlayer(w http.ResponseWriter, r *http.Request, player PlayerID) {
	p, _, ok := s.require(w, r, roles.ApprovePlayers)
	if !ok {
		return
	}
	if err := s.deps.Admin.Reject(r.Context(), p.PlayerID, player); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// AdminBanPlayer implements ServerInterface.
func (s *Server) AdminBanPlayer(w http.ResponseWriter, r *http.Request, player PlayerID) {
	p, _, ok := s.require(w, r, roles.BanPlayers)
	if !ok {
		return
	}
	var req BanRequest
	if !s.decode(w, r, &req) {
		return
	}
	in := admin.BanInput{Category: string(req.Category)}
	if req.Reason != nil {
		in.Reason = *req.Reason
	}
	if req.ExpiresAt != nil {
		in.ExpiresAt = *req.ExpiresAt
	}
	pl, err := s.deps.Admin.Ban(r.Context(), p.PlayerID, player, in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeAdminPlayer(w, r, pl)
}

// AdminUnbanPlayer implements ServerInterface.
func (s *Server) AdminUnbanPlayer(w http.ResponseWriter, r *http.Request, player PlayerID) {
	p, _, ok := s.require(w, r, roles.BanPlayers)
	if !ok {
		return
	}
	if err := s.deps.Admin.Unban(r.Context(), p.PlayerID, player); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// AdminListInvites implements ServerInterface.
func (s *Server) AdminListInvites(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.require(w, r, roles.ManageInvites); !ok {
		return
	}
	list, err := s.deps.Admin.ListInvites(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := InviteList{Invites: make([]Invite, len(list))}
	names := s.nameLookup(r.Context())
	for i, inv := range list {
		out.Invites[i] = Invite{Code: inv.Code, CreatedBy: inv.CreatedBy, CreatedByName: names(inv.CreatedBy), UsesLeft: inv.UsesLeft, CreatedAt: inv.CreatedAt.UTC()}
		if inv.ExpiresAt.Valid {
			t := inv.ExpiresAt.Time.UTC()
			out.Invites[i].ExpiresAt = &t
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// AdminCreateInvite implements ServerInterface.
func (s *Server) AdminCreateInvite(w http.ResponseWriter, r *http.Request) {
	p, _, ok := s.require(w, r, roles.ManageInvites)
	if !ok {
		return
	}
	var req InviteRequest
	if !s.decode(w, r, &req) {
		return
	}
	uses, hours := 1, 7*24
	if req.Uses != nil {
		uses = *req.Uses
	}
	if req.ExpiresInHours != nil {
		hours = *req.ExpiresInHours
	}
	inv, err := s.deps.Admin.CreateInvite(r.Context(), p.PlayerID, uses, time.Duration(hours)*time.Hour)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := Invite{Code: inv.Code, CreatedBy: inv.CreatedBy, CreatedByName: s.nameLookup(r.Context())(inv.CreatedBy), UsesLeft: inv.UsesLeft, CreatedAt: inv.CreatedAt.UTC()}
	if inv.ExpiresAt.Valid {
		t := inv.ExpiresAt.Time.UTC()
		out.ExpiresAt = &t
	}
	writeJSON(w, http.StatusCreated, out)
}

// AdminDeleteInvite implements ServerInterface.
func (s *Server) AdminDeleteInvite(w http.ResponseWriter, r *http.Request, code string) {
	p, _, ok := s.require(w, r, roles.ManageInvites)
	if !ok {
		return
	}
	if err := s.deps.Admin.DeleteInvite(r.Context(), p.PlayerID, code); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// AdminGetGalaxy implements ServerInterface.
func (s *Server) AdminGetGalaxy(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.require(w, r, roles.ManageGalaxy, roles.ManageWar); !ok {
		return
	}
	s.writeGalaxy(w, r)
}

// AdminResetGalaxy implements ServerInterface.
func (s *Server) AdminResetGalaxy(w http.ResponseWriter, r *http.Request) {
	p, _, ok := s.require(w, r, roles.ManageGalaxy)
	if !ok {
		return
	}
	if _, _, err := s.deps.War.ResetRuleset(r.Context(), p.PlayerID); err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeGalaxy(w, r)
}

// AdminPutPlanet implements ServerInterface.
func (s *Server) AdminPutPlanet(w http.ResponseWriter, r *http.Request, id RulesetID) {
	p, _, ok := s.require(w, r, roles.ManageGalaxy)
	if !ok {
		return
	}
	var req PlanetDefinition
	if !s.decode(w, r, &req) {
		return
	}
	def := ruleset.PlanetDef{Planet: ruleset.Planet{
		ID:           id,
		Name:         strings.TrimSpace(req.Name),
		Sector:       req.Sector,
		Biome:        req.Biome,
		Position:     ruleset.Position{X: req.Position.X, Y: req.Position.Y},
		Owner:        req.Owner,
		Liberation:   req.Liberation,
		MissionTypes: []string{},
	}}
	if req.Resistance != nil {
		def.Resistance = *req.Resistance
	}
	if req.MissionTypes != nil {
		def.MissionTypes = *req.MissionTypes
	}
	if req.Description != nil {
		def.Description = strings.TrimSpace(*req.Description)
	}
	if req.Links != nil {
		def.Links = append([]string{}, *req.Links...)
	}
	if req.Size != nil {
		def.Size = *req.Size
	}
	if req.Hidden != nil {
		def.Hidden = *req.Hidden
	}
	details := map[string]any{"planet": id}
	s.editGalaxy(w, r, p, "ruleset.planet.put", details, func(d *ruleset.Doc) error {
		created, err := d.PutPlanet(def)
		details["created"] = created
		return err
	})
}

// AdminDeletePlanet implements ServerInterface.
func (s *Server) AdminDeletePlanet(w http.ResponseWriter, r *http.Request, id RulesetID) {
	p, _, ok := s.require(w, r, roles.ManageGalaxy)
	if !ok {
		return
	}
	s.editGalaxy(w, r, p, "ruleset.planet.delete", map[string]any{"planet": id}, func(d *ruleset.Doc) error {
		return d.DeletePlanet(id)
	})
}

// AdminPutSector implements ServerInterface.
func (s *Server) AdminPutSector(w http.ResponseWriter, r *http.Request, id RulesetID) {
	p, _, ok := s.require(w, r, roles.ManageGalaxy)
	if !ok {
		return
	}
	var req SectorDefinition
	if !s.decode(w, r, &req) {
		return
	}
	sec := ruleset.Sector{ID: id, Name: strings.TrimSpace(req.Name), Description: strings.TrimSpace(deref(req.Description))}
	if req.LabelPosition != nil {
		sec.LabelPosition = &ruleset.Position{X: req.LabelPosition.X, Y: req.LabelPosition.Y}
	}
	if req.Border != nil {
		for _, p := range *req.Border {
			sec.Border = append(sec.Border, ruleset.Position{X: p.X, Y: p.Y})
		}
	}
	details := map[string]any{"sector": id}
	s.editGalaxy(w, r, p, "ruleset.sector.put", details, func(d *ruleset.Doc) error {
		details["created"] = d.PutSector(sec)
		return nil
	})
}

// AdminDeleteSector implements ServerInterface.
func (s *Server) AdminDeleteSector(w http.ResponseWriter, r *http.Request, id RulesetID) {
	p, _, ok := s.require(w, r, roles.ManageGalaxy)
	if !ok {
		return
	}
	s.editGalaxy(w, r, p, "ruleset.sector.delete", map[string]any{"sector": id}, func(d *ruleset.Doc) error {
		return d.DeleteSector(id)
	})
}

// AdminPutBiome implements ServerInterface.
func (s *Server) AdminPutBiome(w http.ResponseWriter, r *http.Request, id RulesetID) {
	p, _, ok := s.require(w, r, roles.ManageGalaxy)
	if !ok {
		return
	}
	var req BiomeDefinition
	if !s.decode(w, r, &req) {
		return
	}
	b := ruleset.Biome{ID: id, Name: strings.TrimSpace(req.Name), Description: strings.TrimSpace(deref(req.Description)), Color: deref(req.Color)}
	details := map[string]any{"biome": id}
	s.editGalaxy(w, r, p, "ruleset.biome.put", details, func(d *ruleset.Doc) error {
		details["created"] = d.PutBiome(b)
		return nil
	})
}

// AdminDeleteBiome implements ServerInterface.
func (s *Server) AdminDeleteBiome(w http.ResponseWriter, r *http.Request, id RulesetID) {
	p, _, ok := s.require(w, r, roles.ManageGalaxy)
	if !ok {
		return
	}
	s.editGalaxy(w, r, p, "ruleset.biome.delete", map[string]any{"biome": id}, func(d *ruleset.Doc) error {
		return d.DeleteBiome(id)
	})
}

func (s *Server) editGalaxy(w http.ResponseWriter, r *http.Request, p auth.Principal, action string, details map[string]any, edit func(*ruleset.Doc) error) {
	rs, res, err := s.deps.War.EditRuleset(r.Context(), p.PlayerID, action, details, edit)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.log.Info("ruleset edited", "action", action, "by", p.PlayerID, "version", rs.Info.Version, "retired_planets", res.Retired)
	s.writeGalaxy(w, r)
}

func (s *Server) writeGalaxy(w http.ResponseWriter, r *http.Request) {
	rs := s.deps.War.Ruleset()
	snap, err := s.deps.War.Snapshot(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	current := make(map[string]int, len(snap.Planets))
	for i, p := range snap.Planets {
		current[p.ID] = i
	}
	g := AdminGalaxy{
		Ruleset:      s.rulesetInfo(),
		Map:          mapSettings(rs.Map),
		Factions:     make([]AdminFaction, len(rs.Factions)),
		Biomes:       make([]Biome, len(rs.Biomes)),
		Sectors:      make([]AdminSector, len(rs.Sectors)),
		MissionTypes: make([]NamedEntry, len(rs.MissionTypes)),
		Planets:      make([]AdminPlanet, 0, len(rs.Planets)),
		SupplyLines:  make([][]string, len(rs.SupplyLines)),
	}
	for i, f := range rs.Factions {
		g.Factions[i] = AdminFaction{Id: f.ID, Name: f.Name, Kind: AdminFactionKind(f.Kind), Color: optional(f.Color), Description: optional(f.Description)}
		if f.Aggression != 0 {
			a := f.Aggression
			g.Factions[i].Aggression = &a
		}
	}
	for i, b := range rs.Biomes {
		g.Biomes[i] = biome(b)
	}
	for i, sec := range rs.Sectors {
		g.Sectors[i] = AdminSector{Id: sec.ID, Name: sec.Name, Description: optional(sec.Description)}
		if sec.LabelPosition != nil {
			g.Sectors[i].LabelPosition = &Position{X: sec.LabelPosition.X, Y: sec.LabelPosition.Y}
		}
		if len(sec.Border) > 0 {
			border := make([]Position, len(sec.Border))
			for j, p := range sec.Border {
				border[j] = Position{X: p.X, Y: p.Y}
			}
			g.Sectors[i].Border = &border
		}
	}
	for i, m := range rs.MissionTypes {
		g.MissionTypes[i] = NamedEntry{Id: m.ID, Name: m.Name, Description: optional(m.Description)}
	}
	for i := range rs.Planets {
		rp := &rs.Planets[i]
		ap := adminPlanet(rs, rp)
		if j, ok := current[rp.ID]; ok {
			ap.Owner, ap.Liberation = snap.Planets[j].OwnerFaction, snap.Planets[j].Liberation
		}
		g.Planets = append(g.Planets, ap)
	}
	for i, l := range rs.SupplyLines {
		g.SupplyLines[i] = []string{l[0], l[1]}
	}
	writeJSON(w, http.StatusOK, g)
}

func adminPlanet(rs *ruleset.Ruleset, rp *ruleset.Planet) AdminPlanet {
	ap := AdminPlanet{
		Id:              rp.ID,
		Name:            rp.Name,
		Sector:          rp.Sector,
		Biome:           rp.Biome,
		Position:        Position{X: rp.Position.X, Y: rp.Position.Y},
		MissionTypes:    append([]string{}, rp.MissionTypes...),
		Description:     optional(rp.Description),
		Resistance:      rp.Resistance,
		StartOwner:      rp.Owner,
		StartLiberation: rp.Liberation,
		Owner:           rp.Owner,
		Liberation:      rs.StartingLiberation(rp),
	}
	if rp.Size != 0 && rp.Size != 1 {
		size := rp.Size
		ap.Size = &size
	}
	if rp.Hidden {
		hidden := true
		ap.Hidden = &hidden
	}
	return ap
}

// rulesetInfo describes the active ruleset and where it comes from.
func (s *Server) rulesetInfo() AdminRulesetInfo {
	rs := s.deps.War.Ruleset()
	info := AdminRulesetInfo{
		Id:         rs.Info.ID,
		Name:       rs.Info.Name,
		Version:    rs.Info.Version,
		Sha256:     rs.SHA256,
		Configured: RulesetRef{Id: rs.Info.ID, Version: rs.Info.Version, Sha256: rs.SHA256},
	}
	src, ok := s.deps.War.RulesetSource()
	if !ok {
		path := s.cfg().Ruleset.Path
		info.Configured.Path = &path
		return info
	}
	info.Editable = true
	info.Edited = src.Edited
	path := src.ConfiguredPath
	info.Configured = RulesetRef{Id: src.ConfiguredID, Version: src.ConfiguredVersion, Sha256: src.ConfiguredSHA256, Path: &path}
	if src.Edited && src.Base.SHA256 != "" {
		info.Base = &RulesetRef{Id: src.Base.ID, Version: src.Base.Version, Sha256: src.Base.SHA256}
		changed := src.Base.SHA256 != src.ConfiguredSHA256
		info.ConfiguredChanged = &changed
	}
	return info
}

// AdminSetPlanetState implements ServerInterface.
func (s *Server) AdminSetPlanetState(w http.ResponseWriter, r *http.Request, id RulesetID) {
	p, _, ok := s.require(w, r, roles.ManageWar)
	if !ok {
		return
	}
	var req PlanetStateChange
	if !s.decode(w, r, &req) {
		return
	}
	rs := s.deps.War.Ruleset()
	if req.Owner == nil && req.Liberation == nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "nothing to change: give owner and/or liberation")
		return
	}
	if req.Owner != nil {
		if _, ok := rs.Faction(*req.Owner); !ok {
			writeError(w, http.StatusBadRequest, "invalid_request", "unknown faction "+*req.Owner)
			return
		}
	}
	if req.Liberation != nil && (*req.Liberation < 0 || *req.Liberation > 100) {
		writeError(w, http.StatusBadRequest, "invalid_request", "liberation must be 0 to 100")
		return
	}
	updated, err := s.deps.War.SetPlanet(r.Context(), p.PlayerID, id, war.PlanetChange{Owner: req.Owner, Liberation: req.Liberation})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	rp, ok := rs.Planet(id)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "no planet "+id)
		return
	}
	ap := adminPlanet(rs, rp)
	ap.Owner, ap.Liberation = updated.OwnerFaction, updated.Liberation
	writeJSON(w, http.StatusOK, ap)
}

// AdminSetWarPaused implements ServerInterface.
func (s *Server) AdminSetWarPaused(w http.ResponseWriter, r *http.Request) {
	p, _, ok := s.require(w, r, roles.ManageWar)
	if !ok {
		return
	}
	var req PauseRequest
	if !s.decode(w, r, &req) {
		return
	}
	if err := s.deps.War.SetPaused(r.Context(), p.PlayerID, req.Paused); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// AdminListSettings implements ServerInterface.
func (s *Server) AdminListSettings(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.require(w, r, roles.ManageSettings, roles.ManageSignIn); !ok {
		return
	}
	list := s.deps.Settings.List()
	out := AdminSettings{Settings: make([]AdminSetting, len(list)), Config: fixedConfig(s.cfg())}
	names := s.nameLookup(r.Context())
	for i, st := range list {
		out.Settings[i] = adminSetting(st, names)
	}
	writeJSON(w, http.StatusOK, out)
}

// AdminSetSetting implements ServerInterface.
func (s *Server) AdminSetSetting(w http.ResponseWriter, r *http.Request, key SettingKey) {
	p, access, ok := s.require(w, r, roles.ManageSettings, roles.ManageSignIn)
	if !ok || !canChangeSetting(w, access, key) {
		return
	}
	var req struct {
		Value json.RawMessage `json:"value"`
	}
	if !s.decode(w, r, &req) {
		return
	}
	if len(req.Value) == 0 {
		writeError(w, http.StatusBadRequest, "invalid_request", "value is required")
		return
	}
	if err := s.deps.Settings.Set(r.Context(), p.PlayerID, key, []byte(req.Value)); err != nil {
		s.fail(w, r, err)
		return
	}
	s.pruneAssets()
	s.writeSetting(w, r, key)
}

// AdminResetSetting implements ServerInterface.
func (s *Server) AdminResetSetting(w http.ResponseWriter, r *http.Request, key SettingKey) {
	p, access, ok := s.require(w, r, roles.ManageSettings, roles.ManageSignIn)
	if !ok || !canChangeSetting(w, access, key) {
		return
	}
	if err := s.deps.Settings.Reset(r.Context(), p.PlayerID, key); err != nil {
		s.fail(w, r, err)
		return
	}
	s.pruneAssets()
	s.writeSetting(w, r, key)
}

func (s *Server) writeSetting(w http.ResponseWriter, r *http.Request, key string) {
	for _, st := range s.deps.Settings.List() {
		if st.Key == key {
			writeJSON(w, http.StatusOK, adminSetting(st, s.nameLookup(r.Context())))
			return
		}
	}
	s.fail(w, r, settings.ErrUnknownKey)
}

func adminSetting(st settings.Setting, name func(string) string) AdminSetting {
	out := AdminSetting{
		Key:         st.Key,
		Group:       st.Group,
		Site:        st.Site(),
		Label:       st.Label,
		Help:        st.Help,
		Kind:        AdminSettingKind(st.Kind),
		Value:       st.Value,
		ConfigValue: st.ConfigValue,
		Overridden:  st.Overridden,
	}
	if len(st.Options) > 0 {
		opts := append([]string{}, st.Options...)
		out.Options = &opts
	}
	if st.Kind != settings.KindEnum {
		lo, hi := st.Min, st.Max
		out.Min, out.Max = &lo, &hi
	}
	if st.Optional {
		yes := true
		out.Optional = &yes
	}
	if st.Overridden {
		by, at, byName := st.UpdatedBy, st.UpdatedAt.UTC(), name(st.UpdatedBy)
		out.UpdatedBy, out.UpdatedAt, out.UpdatedByName = &by, &at, &byName
	}
	return out
}

// fixedConfig lists config GMs can see but only change in config.toml or
// the environment. Database connection strings are left out: other
// databases' DSNs can hold passwords.
func fixedConfig(cfg config.Config) []ConfigEntry {
	yesNo := map[bool]string{true: "yes", false: "no"}
	return []ConfigEntry{
		{Key: "galaxy.public_url", Value: cfg.Galaxy.PublicURL},
		{Key: "server.listen", Value: cfg.Server.Listen},
		{Key: "server.data_dir", Value: cfg.Server.DataDir},
		{Key: "server.trust_proxy", Value: yesNo[cfg.Server.TrustProxy]},
		{Key: "database.driver", Value: cfg.Database.Driver},
		{Key: "ruleset.path", Value: cfg.Ruleset.Path},
		{Key: "turn.urls", Value: strings.Join(cfg.TURN.URLs, ", ")},
	}
}

// AdminAuditLog implements ServerInterface.
func (s *Server) AdminAuditLog(w http.ResponseWriter, r *http.Request, params AdminAuditLogParams) {
	if _, _, ok := s.require(w, r, roles.ViewAudit); !ok {
		return
	}
	limit, before := 100, int64(0)
	if params.Limit != nil {
		limit = *params.Limit
	}
	if params.Before != nil {
		before = *params.Before
	}
	limit = min(max(limit, 1), admin.MaxAuditPage)
	entries, err := s.deps.Admin.AuditLog(r.Context(), before, limit)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	names, err := s.playerNames(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := AuditPage{Entries: make([]AuditEntry, len(entries))}
	for i, e := range entries {
		details := map[string]any{}
		if err := json.Unmarshal([]byte(e.Details), &details); err != nil {
			details = map[string]any{"raw": e.Details}
		}
		out.Entries[i] = AuditEntry{Id: e.ID, At: e.At.UTC(), Actor: e.Actor, Action: e.Action, Details: details}
		if name := names[e.Actor]; name != "" {
			out.Entries[i].ActorName = &name
		}
	}
	if len(entries) == limit {
		next := entries[len(entries)-1].ID
		out.NextBefore = &next
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) playerNames(r *http.Request) (map[string]string, error) {
	list, err := s.deps.Store.ListPlayers(r.Context())
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(list))
	for _, p := range list {
		names[p.ID] = p.Name
	}
	return names, nil
}

func (s *Server) writeAdminPlayer(w http.ResponseWriter, r *http.Request, pl admin.Player) {
	out, err := s.adminPlayer(r, pl)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// adminPlayer converts a player for the admin API.
func (s *Server) adminPlayer(r *http.Request, p admin.Player) (AdminPlayer, error) {
	names, err := s.providerNames(r)
	if err != nil {
		return AdminPlayer{}, err
	}
	return adminPlayerWith(p, names), nil
}

// providerNames maps sign-in provider IDs to their names.
func (s *Server) providerNames(r *http.Request) (map[string]string, error) {
	provs, err := s.deps.Auth.ListProviders(r.Context())
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(provs))
	for _, p := range provs {
		names[p.ID] = p.Name
	}
	return names, nil
}

func adminPlayerWith(p admin.Player, providerNames map[string]string) AdminPlayer {
	out := AdminPlayer{
		Id:                p.ID,
		Name:              p.Name,
		Roles:             heldRoles(p.Roles, time.Time{}, true),
		Status:            AdminPlayerStatus(p.Status),
		TrustLevel:        p.TrustLevel,
		MissionsCompleted: p.MissionsCompleted,
		CreatedAt:         p.CreatedAt.UTC(),
		LoggedIn:          p.LoggedIn(),
		Keys:              make([]AdminKey, len(p.Credentials.Keys)),
		Identities:        make([]AdminIdentity, len(p.Credentials.Identities)),
		Passkeys:          len(p.Credentials.Passkeys),
	}
	for i, k := range p.Credentials.Keys {
		out.Keys[i] = AdminKey{Fingerprint: k.Fingerprint, Claimed: k.PublicKey != nil, AddedAt: k.AddedAt.UTC(), LastUsedAt: nullTime(k.LastUsedAt)}
	}
	for i, id := range p.Credentials.Identities {
		out.Identities[i] = AdminIdentity{Provider: id.Provider, ProviderName: providerName(providerNames, id.Provider), Display: id.Display}
	}
	if p.Ban != nil {
		out.Ban = &Ban{Category: BanCategory(p.Ban.Category), Reason: p.Ban.Reason, CreatedAt: p.Ban.CreatedAt.UTC()}
		if p.Ban.ExpiresAt.Valid {
			t := p.Ban.ExpiresAt.Time.UTC()
			out.Ban.ExpiresAt = &t
		}
	}
	return out
}

func providerName(names map[string]string, id string) string {
	if n, ok := names[id]; ok {
		return n
	}
	return id
}

func nullTime(t sql.NullTime) *time.Time {
	if !t.Valid {
		return nil
	}
	u := t.Time.UTC()
	return &u
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// canChangeSetting checks the permission a setting needs: Change sign-in
// covers the sign-in settings, and Change settings covers every setting.
func canChangeSetting(w http.ResponseWriter, access roles.Access, key string) bool {
	if access.Has(roles.ManageSettings) || (strings.HasPrefix(key, "auth.") && access.Has(roles.ManageSignIn)) {
		return true
	}
	writeError(w, http.StatusForbidden, "forbidden", "you don't have permission to change that setting")
	return false
}

// failRoles answers for the roles service's errors.
func failRoles(w http.ResponseWriter, err error) bool {
	var refused *roles.Error
	switch {
	case errors.As(err, &refused):
		writeError(w, refused.Status, refused.Code, refused.Message)
	case errors.Is(err, roles.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "no such role")
	default:
		return false
	}
	return true
}
