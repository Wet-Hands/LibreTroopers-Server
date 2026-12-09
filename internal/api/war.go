package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/wet-hands/libretroopers-server/internal/roles"
	"github.com/wet-hands/libretroopers-server/internal/ruleset"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
	"github.com/wet-hands/libretroopers-server/internal/war"
)

// adminAttacks is how many attacks the admin War page lists.
const adminAttacks = 50

// failWar answers errors from the war's turns and GM actions. It
// reports false for errors it doesn't know.
func failWar(w http.ResponseWriter, err error) bool {
	var (
		wrong   *war.WrongStatusError
		bad     *war.RequestError
		invalid *war.InvalidRulesError
	)
	switch {
	case errors.As(err, &wrong):
		writeError(w, http.StatusConflict, "conflict", wrong.Error())
	case errors.As(err, &bad):
		writeError(w, http.StatusBadRequest, "invalid_request", bad.Error())
	case errors.As(err, &invalid):
		writeJSON(w, http.StatusBadRequest, Error{
			Error:   "invalid_rules",
			Message: invalid.Error(),
			Details: &map[string]any{"problems": invalid.Problems},
		})
	case errors.Is(err, war.ErrUnknownAttack):
		writeError(w, http.StatusNotFound, "not_found", "no such attack")
	default:
		return false
	}
	return true
}

// AdminGetWar implements ServerInterface.
func (s *Server) AdminGetWar(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.require(w, r, roles.ManageWar); !ok {
		return
	}
	s.writeAdminWar(w, r, http.StatusOK)
}

func (s *Server) writeAdminWar(w http.ResponseWriter, r *http.Request, status int) {
	ctx := r.Context()
	rs := s.deps.War.Ruleset()
	snap, err := s.deps.War.Snapshot(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	info, err := s.deps.War.Rules(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	active, pending, err := s.deps.War.Activity(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	attacks, err := s.deps.War.RecentAttacks(ctx, adminAttacks)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	cfg := s.cfg().War
	names := s.nameLookup(ctx)
	st := snap.State
	out := AdminWar{
		Status:               AdminWarStatus(st.Status),
		Tick:                 st.Tick,
		StartedTick:          st.StartedTick,
		Paused:               st.Paused,
		StartedAt:            nullTime(st.StartedAt),
		EndedAt:              nullTime(st.EndedAt),
		LastTickAt:           nullTime(st.LastTickAt),
		NextTickAt:           snap.NextTurnAt,
		TickMinutes:          cfg.TickMinutes,
		WarSpeed:             cfg.WarSpeed,
		ExpectedPlayers:      cfg.MinPlayers,
		ActivePlayers:        active,
		PendingContributions: pending,
		Factions:             make([]WarFaction, len(rs.Factions)),
		Planets:              make([]WarPlanet, len(snap.Planets)),
		Attacks:              make([]AdminAttack, len(attacks)),
	}
	if st.Outcome.Valid {
		o := AdminWarOutcome(st.Outcome.String)
		out.Outcome = &o
	}
	if err := convertJSON(info.Rules.For(rs), &out.Rules); err != nil {
		s.fail(w, r, err)
		return
	}
	if !info.UpdatedAt.IsZero() {
		t := info.UpdatedAt.UTC()
		out.RulesUpdatedAt = &t
		out.RulesUpdatedBy = optional(actorName(names, info.UpdatedBy))
	}
	for i, f := range rs.Factions {
		wf := WarFaction{Id: f.ID, Name: f.Name, Kind: WarFactionKind(f.Kind), Color: optional(f.Color)}
		if f.Kind == ruleset.KindEnemy {
			aggression, rate := f.Aggression, info.Rules.Enemy(f.ID).AttackRate(&rs.Factions[i])
			wf.Aggression, wf.AttacksPerDay = &aggression, &rate
		}
		out.Factions[i] = wf
	}
	underAttack := map[string]bool{}
	for _, a := range snap.DefenseEvents {
		underAttack[a.PlanetID] = true
	}
	for i, p := range snap.Planets {
		rp, _ := rs.Planet(p.ID)
		out.Planets[i] = WarPlanet{
			Id: p.ID, Name: p.Name, Owner: p.OwnerFaction, Liberation: p.Liberation, Resistance: p.Resistance,
			Hidden: rp != nil && rp.Hidden, Attackable: snap.Attackable[p.ID], UnderAttack: underAttack[p.ID],
		}
	}
	for i, a := range attacks {
		out.Attacks[i] = adminAttack(a, names)
	}
	writeJSON(w, status, out)
}

// actorName is a GM's name for display: the server console and command
// line have no account.
func actorName(names func(string) string, id string) string {
	if n := names(id); n != "" {
		return n
	}
	return id
}

func adminAttack(a db.DefenseEvent, names func(string) string) AdminAttack {
	out := AdminAttack{
		Id: a.ID, Planet: a.PlanetID, Attacker: a.Attacker, Progress: a.Progress, TargetProgress: a.TargetProgress,
		DecayPerHour: a.DecayPerHour, LossLiberation: a.LossLiberation, Deadline: a.Deadline.UTC(),
		Status: AdminAttackStatus(a.Status), Source: AdminAttackSource(a.Source),
		StartedAt: a.StartedAt.UTC(), StartedTick: a.StartedTick, ResolvedAt: nullTime(a.ResolvedAt),
	}
	if a.StartedBy != "" {
		out.StartedBy = optional(actorName(names, a.StartedBy))
	}
	if a.ResolvedTick.Valid {
		t := a.ResolvedTick.Int64
		out.ResolvedTick = &t
	}
	return out
}

// AdminSetWarRules implements ServerInterface.
func (s *Server) AdminSetWarRules(w http.ResponseWriter, r *http.Request) {
	p, _, ok := s.require(w, r, roles.ManageWar)
	if !ok {
		return
	}
	// Decoding into war.Rules fills in the defaults for anything left out.
	var rules war.Rules
	if !s.decode(w, r, &rules) {
		return
	}
	if err := s.deps.War.SetRules(r.Context(), p.PlayerID, rules); err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeAdminWar(w, r, http.StatusOK)
}

// AdminStartWar implements ServerInterface.
func (s *Server) AdminStartWar(w http.ResponseWriter, r *http.Request) {
	p, _, ok := s.require(w, r, roles.ManageWar)
	if !ok {
		return
	}
	if err := s.deps.War.Start(r.Context(), p.PlayerID); err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeAdminWar(w, r, http.StatusOK)
}

// AdminEndWar implements ServerInterface.
func (s *Server) AdminEndWar(w http.ResponseWriter, r *http.Request) {
	p, _, ok := s.require(w, r, roles.ManageWar)
	if !ok {
		return
	}
	var req WarEndRequest
	if !s.decode(w, r, &req) {
		return
	}
	if err := s.deps.War.End(r.Context(), p.PlayerID, string(req.Outcome)); err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeAdminWar(w, r, http.StatusOK)
}

// AdminPrepareWar implements ServerInterface.
func (s *Server) AdminPrepareWar(w http.ResponseWriter, r *http.Request) {
	p, _, ok := s.require(w, r, roles.ManageWar)
	if !ok {
		return
	}
	var req WarPrepareRequest
	if !s.decode(w, r, &req) {
		return
	}
	if err := s.deps.War.Prepare(r.Context(), p.PlayerID, req.ResetPlanets); err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeAdminWar(w, r, http.StatusOK)
}

// AdminRunTurn implements ServerInterface.
func (s *Server) AdminRunTurn(w http.ResponseWriter, r *http.Request) {
	p, _, ok := s.require(w, r, roles.ManageWar)
	if !ok {
		return
	}
	res, err := s.deps.War.RunTurn(r.Context(), p.PlayerID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := WarTurnResult{
		Tick: res.Tick, Contributions: res.Contributions, ActivePlayers: res.ActivePlayers,
		Captured: orEmpty(res.Captured), Lost: orEmpty(res.Lost),
		AttacksHeld: res.AttacksHeld, AttacksLost: res.AttacksLost, AttacksBegun: res.AttacksBegun, Ended: res.Ended,
	}
	if res.Outcome != "" {
		o := WarTurnResultOutcome(res.Outcome)
		out.Outcome = &o
	}
	writeJSON(w, http.StatusOK, out)
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// AdminStartAttack implements ServerInterface.
func (s *Server) AdminStartAttack(w http.ResponseWriter, r *http.Request) {
	p, _, ok := s.require(w, r, roles.ManageWar)
	if !ok {
		return
	}
	var req AttackDraft
	if !s.decode(w, r, &req) {
		return
	}
	a, err := s.deps.War.StartAttack(r.Context(), p.PlayerID, war.AttackRequest{
		Planet: req.Planet, Attacker: req.Attacker, DurationHours: req.DurationHours,
		Target: req.Target, DecayPerHour: req.DecayPerHour, LossLiberation: req.LossLiberation,
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, adminAttack(a, s.nameLookup(r.Context())))
}

// AdminUpdateAttack implements ServerInterface.
func (s *Server) AdminUpdateAttack(w http.ResponseWriter, r *http.Request, id int64) {
	p, _, ok := s.require(w, r, roles.ManageWar)
	if !ok {
		return
	}
	var req AttackChange
	if !s.decode(w, r, &req) {
		return
	}
	if req.Deadline == nil && req.Progress == nil && req.TargetProgress == nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "nothing to change: give deadline, progress or target_progress")
		return
	}
	a, err := s.deps.War.UpdateAttack(r.Context(), p.PlayerID, id, war.AttackChange{
		Deadline: req.Deadline, Progress: req.Progress, Target: req.TargetProgress,
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, adminAttack(a, s.nameLookup(r.Context())))
}

// AdminCancelAttack implements ServerInterface.
func (s *Server) AdminCancelAttack(w http.ResponseWriter, r *http.Request, id int64) {
	p, _, ok := s.require(w, r, roles.ManageWar)
	if !ok {
		return
	}
	if err := s.deps.War.CancelAttack(r.Context(), p.PlayerID, id); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// warEvent is a war event in the public API's shape. Who did something
// (a GM's account) stays private.
func warEvent(e db.WarEvent) WarEvent {
	out := WarEvent{Id: e.ID, Tick: e.Tick, At: e.At.UTC(), Kind: WarEventKind(e.Kind)}
	if e.PlanetID.Valid {
		out.Planet = &e.PlanetID.String
	}
	if e.Faction.Valid {
		out.Faction = &e.Faction.String
	}
	var details struct {
		Attack  *int64  `json:"attack"`
		Outcome *string `json:"outcome"`
		Reason  *string `json:"reason"`
	}
	if json.Unmarshal([]byte(e.Details), &details) == nil {
		out.Attack, out.Reason = details.Attack, details.Reason
		if details.Outcome != nil {
			o := WarEventOutcome(*details.Outcome)
			out.Outcome = &o
		}
	}
	return out
}
