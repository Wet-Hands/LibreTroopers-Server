package war

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/ruleset"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

// War statuses.
const (
	StatusPreparing = "preparing"
	StatusRunning   = "running"
	StatusEnded     = "ended"
)

// War outcomes.
const (
	OutcomeVictory = "victory"
	OutcomeDefeat  = "defeat"
	OutcomeEnded   = "ended"
)

// Kinds of war event.
const (
	EventWarStarted      = "war_started"
	EventWarPaused       = "war_paused"
	EventWarResumed      = "war_resumed"
	EventWarEnded        = "war_ended"
	EventPlanetCaptured  = "planet_captured" // the players took it
	EventPlanetLost      = "planet_lost"     // an enemy took it from the players
	EventAttackStarted   = "attack_started"
	EventAttackHeld      = "attack_held"
	EventAttackCancelled = "attack_cancelled"
)

// Attack statuses.
const (
	AttackActive    = "active"
	AttackHeld      = "held"
	AttackLost      = "lost"
	AttackCancelled = "cancelled"
)

// activeWindow is how far back a player's contribution makes them count
// as active, for the liberation formula's N_t.
const activeWindow = 24 * time.Hour

// Attackable returns the enemy planets the players can attack now:
// with ScopeAny all of them, with ScopeFrontLine those with a supply line
// to a planet the players hold.
func Attackable(scope, player string, planets []db.Planet, lines []db.SupplyLine) map[string]bool {
	owner := make(map[string]string, len(planets))
	for _, p := range planets {
		owner[p.ID] = p.OwnerFaction
	}
	out := map[string]bool{}
	if scope == ScopeAny {
		for _, p := range planets {
			if p.OwnerFaction != player {
				out[p.ID] = true
			}
		}
		return out
	}
	for _, l := range lines {
		a, aok := owner[l.PlanetA]
		b, bok := owner[l.PlanetB]
		if !aok || !bok {
			continue
		}
		if a == player && b != player {
			out[l.PlanetB] = true
		}
		if b == player && a != player {
			out[l.PlanetA] = true
		}
	}
	return out
}

// turn is one turn's work and what it changed.
type turn struct {
	ctx   context.Context
	q     *db.Queries
	s     *Service
	rs    *ruleset.Ruleset
	rules Rules
	now   time.Time
	tick  int64 // the turn being entered
	state db.WarState

	planets []db.Planet
	byID    map[string]*db.Planet
	changed map[string]bool
	lines   []db.SupplyLine
	attacks []db.DefenseEvent
	events  []db.InsertWarEventParams
}

func (t *turn) event(kind, planet, faction string, details map[string]any) {
	raw := []byte("{}")
	if len(details) > 0 {
		raw, _ = json.Marshal(details)
	}
	t.events = append(t.events, db.InsertWarEventParams{
		Tick: t.tick, At: t.now, Kind: kind,
		PlanetID: nullString(planet), Faction: nullString(faction), Details: string(raw),
	})
}

// TurnResult summarizes a turn, for logs and the GM.
type TurnResult struct {
	Tick          int64
	Contributions int
	ActivePlayers int
	Captured      []string
	Lost          []string
	AttacksHeld   int
	AttacksLost   int
	AttacksBegun  int
	Ended         bool
	Outcome       string
}

// playTurn advances the war by one turn, in q's transaction: apply the
// contributions queued since the last turn and resistance, give planets
// that reached 100% to the players, settle attacks, start new enemy
// attacks, check the end conditions, write history and the events.
// lastTickAt is what the turn records as its time.
func (s *Service) playTurn(ctx context.Context, q *db.Queries, state db.WarState, now, lastTickAt time.Time) (TurnResult, error) {
	rules, err := readRules(ctx, q)
	if err != nil {
		return TurnResult{}, err
	}
	t := &turn{ctx: ctx, q: q, s: s, rs: s.Ruleset(), rules: rules.Rules, now: now, tick: state.Tick + 1, state: state, changed: map[string]bool{}}
	res := TurnResult{Tick: t.tick}
	if t.planets, err = q.ListPlanets(ctx); err != nil {
		return res, err
	}
	t.byID = make(map[string]*db.Planet, len(t.planets))
	for i := range t.planets {
		t.byID[t.planets[i].ID] = &t.planets[i]
	}
	if t.lines, err = q.ListSupplyLines(ctx); err != nil {
		return res, err
	}
	if t.attacks, err = q.ListActiveDefenseEvents(ctx); err != nil {
		return res, err
	}
	contribs, err := q.ListPendingContributions(ctx)
	if err != nil {
		return res, err
	}
	active, err := q.CountActivePlayers(ctx, now.Add(-activeWindow))
	if err != nil {
		return res, err
	}
	res.Contributions, res.ActivePlayers = len(contribs), int(active)

	cfg := s.config()
	tickHours := cfg.TurnHours
	player := t.rs.PlayerFaction().ID
	sums := map[string][]float64{}
	for _, c := range contribs {
		sums[c.PlanetID] = append(sums[c.PlanetID], c.Amount)
	}
	attackOn := map[string]*db.DefenseEvent{}
	for i := range t.attacks {
		attackOn[t.attacks[i].PlanetID] = &t.attacks[i]
	}

	// Liberation and defense.
	attackable := Attackable(t.rules.AttackScope, player, t.planets, t.lines)
	in := LiberationInput{ActivePlayers: int(active), MinPlayers: cfg.MinPlayers, WarSpeed: cfg.WarSpeed, TickHours: tickHours}
	for i := range t.planets {
		p := &t.planets[i]
		switch {
		case p.OwnerFaction != player && attackable[p.ID]:
			in.Current, in.Contributions, in.Resistance = p.Liberation, sums[p.ID], p.Resistance
			next := NextLiberation(in)
			if next >= 100 {
				from := p.OwnerFaction
				p.OwnerFaction, next = player, 100
				t.event(EventPlanetCaptured, p.ID, from, nil)
				res.Captured = append(res.Captured, p.ID)
			}
			if next != p.Liberation || p.OwnerFaction == player {
				p.Liberation = next
				t.changed[p.ID] = true
			}
		case p.OwnerFaction == player && attackOn[p.ID] != nil:
			a := attackOn[p.ID]
			in.Current, in.Contributions, in.Resistance = 0, sums[p.ID], a.DecayPerHour
			gain := NextLiberationDelta(in)
			a.Progress = math.Min(a.TargetProgress, math.Max(0, a.Progress+gain))
		}
		// Contributions anywhere else are spent without effect: the
		// planet can't be attacked or isn't under attack.
	}

	// Settle attacks.
	for i := range t.attacks {
		a := &t.attacks[i]
		p, ok := t.byID[a.PlanetID]
		switch {
		case !ok || p.OwnerFaction != player:
			// The planet changed hands some other way (a GM edit), or was
			// retired: the attack is over.
			a.Status = AttackCancelled
			t.event(EventAttackCancelled, a.PlanetID, a.Attacker, map[string]any{"attack": a.ID})
		case a.Progress >= a.TargetProgress:
			a.Status = AttackHeld
			res.AttacksHeld++
			t.event(EventAttackHeld, a.PlanetID, a.Attacker, map[string]any{"attack": a.ID})
		case !now.Before(a.Deadline):
			a.Status = AttackLost
			res.AttacksLost++
			p.OwnerFaction, p.Liberation = a.Attacker, a.LossLiberation
			t.changed[p.ID] = true
			res.Lost = append(res.Lost, p.ID)
			t.event(EventPlanetLost, p.ID, a.Attacker, map[string]any{"attack": a.ID})
		}
		if a.Status != AttackActive {
			a.ResolvedAt = sql.NullTime{Time: now, Valid: true}
			a.ResolvedTick = sql.NullInt64{Int64: t.tick, Valid: true}
		}
		if err := q.UpdateDefenseEvent(ctx, updateAttackParams(a)); err != nil {
			return res, err
		}
	}
	t.attacks = slices.DeleteFunc(t.attacks, func(a db.DefenseEvent) bool { return a.Status != AttackActive })

	// New enemy attacks.
	begun, err := t.enemyAttacks(tickHours)
	if err != nil {
		return res, err
	}
	res.AttacksBegun = begun

	// The end of the war.
	newState := state
	newState.Tick = t.tick
	newState.LastTickAt = sql.NullTime{Time: lastTickAt, Valid: true}
	if outcome, reason := t.endCondition(); outcome != "" {
		res.Ended, res.Outcome = true, outcome
		if err := t.endWar(&newState, outcome, reason); err != nil {
			return res, err
		}
	}

	// Write it all.
	for _, p := range t.planets {
		if t.changed[p.ID] {
			if err := q.SetPlanetState(ctx, db.SetPlanetStateParams{OwnerFaction: p.OwnerFaction, Liberation: p.Liberation, ID: p.ID}); err != nil {
				return res, err
			}
		}
	}
	if len(contribs) > 0 {
		if err := q.MarkContributionsApplied(ctx, db.MarkContributionsAppliedParams{Tick: sql.NullInt64{Int64: t.tick, Valid: true}, LastID: contribs[len(contribs)-1].ID}); err != nil {
			return res, err
		}
	}
	if err := writeHistory(ctx, q, t.tick, now, t.planets); err != nil {
		return res, err
	}
	for _, e := range t.events {
		if err := q.InsertWarEvent(ctx, e); err != nil {
			return res, err
		}
	}
	return res, q.UpdateWarState(ctx, stateParams(newState))
}

// enemyAttacks starts the attacks enemy factions make on their own.
func (t *turn) enemyAttacks(tickHours float64) (int, error) {
	if !t.state.StartedAt.Valid {
		return 0, nil
	}
	player := t.rs.PlayerFaction().ID
	underAttack := map[string]bool{}
	activeBy := map[string]int{}
	for _, a := range t.attacks {
		underAttack[a.PlanetID] = true
		activeBy[a.Attacker]++
	}
	var newest map[string]int64 // planet → event ID of its latest capture
	begun := 0
	for i := range t.rs.Factions {
		f := &t.rs.Factions[i]
		e := t.rules.Enemy(f.ID)
		if f.Kind != ruleset.KindEnemy || !e.Automatic {
			continue
		}
		if t.now.Before(t.state.StartedAt.Time.Add(hours(e.StartAfterHours))) || activeBy[f.ID] >= e.MaxActive {
			continue
		}
		last, err := t.q.LastAttackBy(t.ctx, f.ID)
		switch {
		case err == nil:
			if t.now.Before(last.StartedAt.Add(hours(e.HoursBetween))) {
				continue
			}
		case !errors.Is(err, sql.ErrNoRows):
			return begun, err
		}
		// A Poisson process at the faction's rate: how many attacks start
		// this turn. Attacks that must be spaced out start one a turn.
		limit := e.MaxActive - activeBy[f.ID]
		if e.HoursBetween > 0 {
			limit = 1
		}
		count := t.s.poisson(e.AttackRate(f)*tickHours/24, limit)
		for range count {
			target, err := t.pickTarget(f.ID, e, player, underAttack, &newest)
			if err != nil {
				return begun, err
			}
			if target == "" {
				break
			}
			a, err := t.q.InsertDefenseEvent(t.ctx, db.InsertDefenseEventParams{
				PlanetID: target, Attacker: f.ID,
				TargetProgress: e.Target, DecayPerHour: e.DecayPerHour, LossLiberation: e.LossLiberation,
				Deadline: t.now.Add(hours(e.DurationHours)), Source: "enemy",
				StartedAt: t.now, StartedTick: t.tick,
			})
			if err != nil {
				return begun, err
			}
			t.attacks = append(t.attacks, a)
			underAttack[target] = true
			activeBy[f.ID]++
			begun++
			t.event(EventAttackStarted, target, f.ID, map[string]any{"attack": a.ID, "deadline": a.Deadline})
		}
	}
	return begun, nil
}

// pickTarget chooses the planet an enemy attacks next, or "" if it can
// reach none. newest is filled in the first time it is needed.
func (t *turn) pickTarget(faction string, e EnemyRules, player string, underAttack map[string]bool, newest *map[string]int64) (string, error) {
	targets := t.targets(faction, e, player, underAttack)
	if len(targets) == 0 {
		return "", nil
	}
	switch e.Choice {
	case ChooseNewest:
		if *newest == nil {
			m, err := latestCaptures(t.ctx, t.q)
			if err != nil {
				return "", err
			}
			for _, ev := range t.events { // taken this turn: newest of all
				if ev.Kind == EventPlanetCaptured {
					m[ev.PlanetID.String] = math.MaxInt64
				}
			}
			*newest = m
		}
		return slices.MaxFunc(targets, func(a, b string) int { return cmp.Compare((*newest)[a], (*newest)[b]) }), nil
	case ChooseExposed:
		links := t.links(faction)
		best := 0
		for _, id := range targets {
			best = max(best, links[id])
		}
		targets = slices.DeleteFunc(targets, func(id string) bool { return links[id] < best })
	}
	return targets[int(t.s.random()*float64(len(targets)))%len(targets)], nil
}

// targets lists the player planets an enemy could attack now, in ID order.
func (t *turn) targets(faction string, e EnemyRules, player string, underAttack map[string]bool) []string {
	var border map[string]int
	if e.Targeting == TargetBorder {
		border = t.links(faction)
	}
	var out []string
	for _, p := range t.planets {
		if p.OwnerFaction != player || underAttack[p.ID] || slices.Contains(e.Protected, p.ID) {
			continue
		}
		if border != nil && border[p.ID] == 0 {
			continue
		}
		out = append(out, p.ID)
	}
	return out
}

// links counts, for each player planet, its supply lines to faction's
// planets.
func (t *turn) links(faction string) map[string]int {
	out := map[string]int{}
	for _, l := range t.lines {
		a, b := t.byID[l.PlanetA], t.byID[l.PlanetB]
		if a == nil || b == nil {
			continue
		}
		if b.OwnerFaction == faction && a.OwnerFaction != faction {
			out[a.ID]++
		}
		if a.OwnerFaction == faction && b.OwnerFaction != faction {
			out[b.ID]++
		}
	}
	return out
}

// latestCaptures gives each planet the ID of the last event in which the
// players took it.
func latestCaptures(ctx context.Context, q *db.Queries) (map[string]int64, error) {
	rows, err := q.LatestCaptures(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(rows))
	for _, r := range rows {
		if r.PlanetID.Valid {
			out[r.PlanetID.String] = r.EventID
		}
	}
	return out, nil
}

// endCondition reports whether the rules end the war now, and how.
func (t *turn) endCondition() (outcome, reason string) {
	player := t.rs.PlayerFaction().ID
	end := t.rules.End
	held, total := 0, 0
	for _, p := range t.planets {
		total++
		if p.OwnerFaction == player {
			held++
		}
	}
	// known keeps the listed planets the galaxy still has, so a list
	// that only names removed planets never ends the war.
	known := func(ids []string) []*db.Planet {
		var out []*db.Planet
		for _, id := range ids {
			if p, ok := t.byID[id]; ok {
				out = append(out, p)
			}
		}
		return out
	}
	for _, p := range known(end.DefeatPlanets) {
		if p.OwnerFaction != player {
			return OutcomeDefeat, "defeat_planets"
		}
	}
	if end.NoPlanetsLeft && held == 0 {
		return OutcomeDefeat, "no_planets_left"
	}
	if end.CaptureAll && total > 0 && held == total {
		return OutcomeVictory, "capture_all"
	}
	if vp := known(end.VictoryPlanets); len(vp) > 0 && !slices.ContainsFunc(vp, func(p *db.Planet) bool { return p.OwnerFaction != player }) {
		return OutcomeVictory, "victory_planets"
	}
	if end.MaxTurns > 0 && t.tick-t.state.StartedTick >= int64(end.MaxTurns) {
		return OutcomeEnded, "max_turns"
	}
	if end.EndAt != nil && !t.now.Before(*end.EndAt) {
		return OutcomeEnded, "end_at"
	}
	return "", ""
}

// endWar ends the war in state: its attacks are cancelled.
func (t *turn) endWar(state *db.WarState, outcome, reason string) error {
	state.Status = StatusEnded
	state.Outcome = nullString(outcome)
	state.EndedAt = sql.NullTime{Time: t.now, Valid: true}
	state.Paused, state.PausedAt = false, sql.NullTime{}
	for i := range t.attacks {
		a := &t.attacks[i]
		a.Status = AttackCancelled
		a.ResolvedAt = sql.NullTime{Time: t.now, Valid: true}
		a.ResolvedTick = sql.NullInt64{Int64: t.tick, Valid: true}
		if err := t.q.UpdateDefenseEvent(t.ctx, updateAttackParams(a)); err != nil {
			return err
		}
		t.event(EventAttackCancelled, a.PlanetID, a.Attacker, map[string]any{"attack": a.ID})
	}
	t.attacks = nil
	t.event(EventWarEnded, "", "", map[string]any{"outcome": outcome, "reason": reason})
	return nil
}

func writeHistory(ctx context.Context, q *db.Queries, tick int64, now time.Time, planets []db.Planet) error {
	for _, p := range planets {
		err := q.InsertWarHistory(ctx, db.InsertWarHistoryParams{Tick: tick, PlanetID: p.ID, Liberation: p.Liberation, OwnerFaction: p.OwnerFaction, RecordedAt: now})
		if err != nil {
			return fmt.Errorf("history of %s: %w", p.ID, err)
		}
	}
	return nil
}

func updateAttackParams(a *db.DefenseEvent) db.UpdateDefenseEventParams {
	return db.UpdateDefenseEventParams{
		Progress: a.Progress, TargetProgress: a.TargetProgress, Deadline: a.Deadline,
		Status: a.Status, ResolvedAt: a.ResolvedAt, ResolvedTick: a.ResolvedTick, ID: a.ID,
	}
}

func stateParams(s db.WarState) db.UpdateWarStateParams {
	return db.UpdateWarStateParams{
		Tick: s.Tick, Paused: s.Paused, PausedAt: s.PausedAt, LastTickAt: s.LastTickAt,
		Status: s.Status, Outcome: s.Outcome, StartedAt: s.StartedAt, StartedTick: s.StartedTick, EndedAt: s.EndedAt,
	}
}

func hours(h float64) time.Duration { return time.Duration(h * float64(time.Hour)) }

func nullString(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }

func nullTime(t time.Time) sql.NullTime { return sql.NullTime{Time: t, Valid: !t.IsZero()} }
