package war

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/ruleset"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

// ErrUnknownAttack means no attack has the given ID.
var ErrUnknownAttack = errors.New("unknown attack")

// AttackRequest is a GM starting an attack by hand. Nil fields take the
// attacker's rules.
type AttackRequest struct {
	Planet         string
	Attacker       string
	DurationHours  *float64
	Target         *float64
	DecayPerHour   *float64
	LossLiberation *float64
}

// StartAttack starts an enemy attack on a planet the players hold, as a
// GM running the war by hand would. The war must be running.
func (s *Service) StartAttack(ctx context.Context, actor string, req AttackRequest) (db.DefenseEvent, error) {
	rs := s.Ruleset()
	f, ok := rs.Faction(req.Attacker)
	if !ok || f.Kind != ruleset.KindEnemy {
		return db.DefenseEvent{}, badRequest("%q is not an enemy faction", req.Attacker)
	}
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	var a db.DefenseEvent
	err := s.store.InTx(ctx, func(q *db.Queries) error {
		state, err := q.GetWarState(ctx)
		if err != nil {
			return err
		}
		if state.Status != StatusRunning {
			return wrongStatus("the war is %s: attacks start only while it is running", state.Status)
		}
		p, err := q.GetPlanet(ctx, req.Planet)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrUnknownPlanet
		}
		if err != nil {
			return err
		}
		if p.OwnerFaction != rs.PlayerFaction().ID {
			return badRequest("the players don't hold %s", p.Name)
		}
		active, err := q.ListActiveDefenseEvents(ctx)
		if err != nil {
			return err
		}
		for _, e := range active {
			if e.PlanetID == p.ID {
				return wrongStatus("%s is already under attack", p.Name)
			}
		}
		rules, err := readRules(ctx, q)
		if err != nil {
			return err
		}
		e := rules.Rules.Enemy(f.ID)
		pick := func(v *float64, def float64) float64 {
			if v != nil {
				return *v
			}
			return def
		}
		duration := pick(req.DurationHours, e.DurationHours)
		target := pick(req.Target, e.Target)
		decay := pick(req.DecayPerHour, e.DecayPerHour)
		loss := pick(req.LossLiberation, e.LossLiberation)
		if err := checkAttackNumbers(duration, target, decay, loss); err != nil {
			return err
		}
		now := s.now()
		a, err = q.InsertDefenseEvent(ctx, db.InsertDefenseEventParams{
			PlanetID: p.ID, Attacker: f.ID, TargetProgress: target, DecayPerHour: decay, LossLiberation: loss,
			Deadline: now.Add(hours(duration)), Source: "gm", StartedBy: actor, StartedAt: now, StartedTick: state.Tick,
		})
		if err != nil {
			return err
		}
		if err := insertEvent(ctx, q, state.Tick, now, EventAttackStarted, p.ID, f.ID, map[string]any{"attack": a.ID, "deadline": a.Deadline}); err != nil {
			return err
		}
		return audit(ctx, q, actor, "war.attack.start", map[string]any{
			"attack": a.ID, "planet": p.ID, "attacker": f.ID, "duration_hours": duration, "target": target,
			"decay_per_hour": decay, "loss_liberation": loss,
		})
	})
	return a, err
}

func checkAttackNumbers(duration, target, decay, loss float64) error {
	switch {
	case math.IsNaN(duration) || duration < 0.05 || duration > 24*365:
		return badRequest("duration must be 0.05 to 8,760 hours")
	case math.IsNaN(target) || target < 0.01 || target > 1e6:
		return badRequest("target must be 0.01 to 1,000,000")
	case math.IsNaN(decay) || decay < 0 || decay > 1e6:
		return badRequest("decay must be 0 to 1,000,000 an hour")
	case math.IsNaN(loss) || loss < 0 || loss > 99:
		return badRequest("liberation after a loss must be 0 to 99")
	}
	return nil
}

// AttackChange is a GM's change to an active attack. Nil fields are
// left as they are.
type AttackChange struct {
	Deadline *time.Time
	Progress *float64
	Target   *float64
}

// UpdateAttack changes an active attack: extend or shorten it, or set
// the players' defense or the defense they need. The change takes
// effect at the next turn, which settles the attack if it is won or
// past its deadline.
func (s *Service) UpdateAttack(ctx context.Context, actor string, id int64, change AttackChange) (db.DefenseEvent, error) {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	var a db.DefenseEvent
	err := s.store.InTx(ctx, func(q *db.Queries) error {
		var err error
		if a, err = activeAttack(ctx, q, id); err != nil {
			return err
		}
		before := map[string]any{"deadline": a.Deadline, "progress": a.Progress, "target": a.TargetProgress}
		if change.Target != nil {
			if err := checkAttackNumbers(1, *change.Target, 0, 0); err != nil {
				return err
			}
			a.TargetProgress = *change.Target
		}
		if change.Progress != nil {
			if math.IsNaN(*change.Progress) || *change.Progress < 0 {
				return badRequest("progress can't be negative")
			}
			a.Progress = math.Min(*change.Progress, a.TargetProgress)
		}
		if change.Deadline != nil {
			if change.Deadline.Before(a.StartedAt) {
				return badRequest("the deadline can't be before the attack started")
			}
			a.Deadline = change.Deadline.UTC()
		}
		if err := q.UpdateDefenseEvent(ctx, updateAttackParams(&a)); err != nil {
			return err
		}
		return audit(ctx, q, actor, "war.attack.update", map[string]any{
			"attack": a.ID, "planet": a.PlanetID, "before": before,
			"after": map[string]any{"deadline": a.Deadline, "progress": a.Progress, "target": a.TargetProgress},
		})
	})
	return a, err
}

// CancelAttack calls off an active attack: the planet stays the players'.
func (s *Service) CancelAttack(ctx context.Context, actor string, id int64) error {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	return s.store.InTx(ctx, func(q *db.Queries) error {
		a, err := activeAttack(ctx, q, id)
		if err != nil {
			return err
		}
		state, err := q.GetWarState(ctx)
		if err != nil {
			return err
		}
		now := s.now()
		a.Status = AttackCancelled
		a.ResolvedAt = nullTime(now)
		a.ResolvedTick = sql.NullInt64{Int64: state.Tick, Valid: true}
		if err := q.UpdateDefenseEvent(ctx, updateAttackParams(&a)); err != nil {
			return err
		}
		if err := insertEvent(ctx, q, state.Tick, now, EventAttackCancelled, a.PlanetID, a.Attacker, map[string]any{"attack": a.ID, "by": actor}); err != nil {
			return err
		}
		return audit(ctx, q, actor, "war.attack.cancel", map[string]any{"attack": a.ID, "planet": a.PlanetID})
	})
}

func activeAttack(ctx context.Context, q *db.Queries, id int64) (db.DefenseEvent, error) {
	a, err := q.GetDefenseEvent(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrUnknownAttack
	}
	if err != nil {
		return a, err
	}
	if a.Status != AttackActive {
		return a, wrongStatus("attack %d is over (%s)", id, a.Status)
	}
	return a, nil
}

// RecentAttacks returns the latest attacks, active or over, newest first.
func (s *Service) RecentAttacks(ctx context.Context, limit int) ([]db.DefenseEvent, error) {
	return s.store.ListRecentDefenseEvents(ctx, int64(limit))
}

// Contribution sources.
const (
	SourceMission   = "mission"
	SourceSimulator = "simulator"
)

// Contribution is what one mission adds to its planet, before the war
// speed and player count scale it: the mission type's base contribution ×
// the difficulty's multiplier × the share of objectives completed (0–1).
func Contribution(rs *ruleset.Ruleset, missionType string, difficulty int, objectives float64) (float64, error) {
	mt, ok := rs.MissionType(missionType)
	if !ok {
		return 0, badRequest("no mission type %q", missionType)
	}
	var mult float64
	found := false
	for _, d := range rs.Difficulties {
		if d.Level == difficulty {
			mult, found = d.ContributionMultiplier, true
		}
	}
	if !found {
		return 0, badRequest("no difficulty %d", difficulty)
	}
	if math.IsNaN(objectives) || objectives < 0 || objectives > 1 {
		return 0, badRequest("objectives completed must be 0 to 1")
	}
	return mt.BaseContribution * mult * objectives, nil
}

// AddContributions queues contributions to a planet for the next turn.
// playerID is "" for the simulator's. The war must be running.
func (s *Service) AddContributions(ctx context.Context, planet, source, playerID string, amounts []float64) error {
	return s.store.InTx(ctx, func(q *db.Queries) error {
		state, err := q.GetWarState(ctx)
		if err != nil {
			return err
		}
		if state.Status != StatusRunning {
			return wrongStatus("the war is %s: contributions count only while it is running", state.Status)
		}
		if _, err := q.GetPlanet(ctx, planet); errors.Is(err, sql.ErrNoRows) {
			return ErrUnknownPlanet
		} else if err != nil {
			return err
		}
		now := s.now()
		for _, amount := range amounts {
			err := q.InsertContribution(ctx, db.InsertContributionParams{
				PlanetID: planet, Amount: amount, Source: source, PlayerID: nullString(playerID), CreatedAt: now,
			})
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// Activity counts the players active in the last day (who count in the
// liberation formula) and the contributions waiting for the next turn.
func (s *Service) Activity(ctx context.Context) (active, pending int, err error) {
	a, err := s.store.CountActivePlayers(ctx, s.now().Add(-activeWindow))
	if err != nil {
		return 0, 0, err
	}
	p, err := s.store.CountPendingContributions(ctx)
	return int(a), int(p), err
}
