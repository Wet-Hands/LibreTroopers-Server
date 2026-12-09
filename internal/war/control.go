package war

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/config"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

// WrongStatusError means the war isn't in a state that allows the
// action, such as starting a war that is already running.
type WrongStatusError struct{ Msg string }

func (e *WrongStatusError) Error() string { return e.Msg }

func wrongStatus(format string, args ...any) error {
	return &WrongStatusError{Msg: fmt.Sprintf(format, args...)}
}

// UseConfig sets where the war reads its pacing (turn length, war speed,
// expected players). Without it, the war uses the config defaults.
func (s *Service) UseConfig(cfg func() config.War) {
	s.cfgMu.Lock()
	defer s.cfgMu.Unlock()
	s.cfg = cfg
}

// UseLogger sets where the turn loop logs.
func (s *Service) UseLogger(log *slog.Logger) { s.log = log }

func (s *Service) config() config.War {
	s.cfgMu.Lock()
	cfg := s.cfg
	s.cfgMu.Unlock()
	if cfg == nil {
		return config.Default().War
	}
	return cfg()
}

func (s *Service) random() float64 {
	s.rngMu.Lock()
	defer s.rngMu.Unlock()
	return s.rng.Float64()
}

// poisson draws from a Poisson distribution with the given mean, up to
// limit.
func (s *Service) poisson(mean float64, limit int) int {
	if mean <= 0 || limit <= 0 {
		return 0
	}
	floor := math.Exp(-mean)
	k, p := 0, s.random()
	for p > floor && k < limit {
		k++
		p *= s.random()
	}
	return k
}

// TurnLength is how long a turn lasts now.
func (s *Service) TurnLength() time.Duration {
	return hours(s.config().TurnHours)
}

// NextTurnAt is when the next turn is due, if the war is running and not
// paused.
func (s *Service) NextTurnAt(state db.WarState) (time.Time, bool) {
	if state.Status != StatusRunning || state.Paused || !state.LastTickAt.Valid {
		return time.Time{}, false
	}
	return state.LastTickAt.Time.Add(s.TurnLength()), true
}

// Start starts a prepared war: turn 1 begins now.
func (s *Service) Start(ctx context.Context, actor string) error {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	err := s.store.InTx(ctx, func(q *db.Queries) error {
		state, err := q.GetWarState(ctx)
		if err != nil {
			return err
		}
		if state.Status != StatusPreparing {
			return wrongStatus("the war is %s: only a war being prepared can start", state.Status)
		}
		now := s.now()
		state.Tick++
		state.Status, state.Outcome = StatusRunning, sql.NullString{}
		state.StartedAt, state.StartedTick = nullTime(now), state.Tick
		state.EndedAt, state.Paused, state.PausedAt = sql.NullTime{}, false, sql.NullTime{}
		state.LastTickAt = nullTime(now)
		planets, err := q.ListPlanets(ctx)
		if err != nil {
			return err
		}
		if err := writeHistory(ctx, q, state.Tick, now, planets); err != nil {
			return err
		}
		if err := insertEvent(ctx, q, state.Tick, now, EventWarStarted, "", "", map[string]any{"by": actor}); err != nil {
			return err
		}
		if err := q.UpdateWarState(ctx, stateParams(state)); err != nil {
			return err
		}
		return audit(ctx, q, actor, "war.start", map[string]any{"tick": state.Tick})
	})
	s.wakeLoop()
	return err
}

// SetPaused pauses or resumes a running war. While it is paused no turns
// run, and attacks' deadlines and the turn timer stand still: resuming
// moves them on by the time spent paused.
func (s *Service) SetPaused(ctx context.Context, actor string, paused bool) error {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	err := s.store.InTx(ctx, func(q *db.Queries) error {
		state, err := q.GetWarState(ctx)
		if err != nil {
			return err
		}
		if state.Status != StatusRunning {
			return wrongStatus("the war is %s: only a running war can be paused or resumed", state.Status)
		}
		if state.Paused == paused {
			return nil
		}
		now := s.now()
		kind, action := EventWarPaused, "war.pause"
		if paused {
			state.Paused, state.PausedAt = true, nullTime(now)
		} else {
			kind, action = EventWarResumed, "war.resume"
			if state.PausedAt.Valid {
				gap := now.Sub(state.PausedAt.Time)
				if state.LastTickAt.Valid {
					state.LastTickAt.Time = state.LastTickAt.Time.Add(gap)
				}
				if err := shiftAttacks(ctx, q, gap); err != nil {
					return err
				}
			}
			state.Paused, state.PausedAt = false, sql.NullTime{}
		}
		if err := insertEvent(ctx, q, state.Tick, now, kind, "", "", nil); err != nil {
			return err
		}
		if err := q.UpdateWarState(ctx, stateParams(state)); err != nil {
			return err
		}
		return audit(ctx, q, actor, action, map[string]any{"tick": state.Tick})
	})
	s.wakeLoop()
	return err
}

// End ends a running war with outcome (OutcomeVictory, OutcomeDefeat or
// OutcomeEnded). Its attacks are cancelled; the map stays as it is.
func (s *Service) End(ctx context.Context, actor, outcome string) error {
	switch outcome {
	case OutcomeVictory, OutcomeDefeat, OutcomeEnded:
	default:
		return badRequest("unknown outcome %q", outcome)
	}
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	err := s.store.InTx(ctx, func(q *db.Queries) error {
		state, err := q.GetWarState(ctx)
		if err != nil {
			return err
		}
		if state.Status != StatusRunning {
			return wrongStatus("the war is %s: only a running war can end", state.Status)
		}
		attacks, err := q.ListActiveDefenseEvents(ctx)
		if err != nil {
			return err
		}
		t := &turn{ctx: ctx, q: q, now: s.now(), tick: state.Tick, attacks: attacks}
		if err := t.endWar(&state, outcome, "gm"); err != nil {
			return err
		}
		t.events[len(t.events)-1].Details = fmt.Sprintf(`{"outcome":%q,"reason":"gm","by":%q}`, outcome, actor)
		for _, e := range t.events {
			if err := q.InsertWarEvent(ctx, e); err != nil {
				return err
			}
		}
		if err := q.UpdateWarState(ctx, stateParams(state)); err != nil {
			return err
		}
		return audit(ctx, q, actor, "war.end", map[string]any{"tick": state.Tick, "outcome": outcome})
	})
	s.wakeLoop()
	return err
}

// Prepare readies the galaxy for a new war after one ended. With
// resetPlanets, every planet goes back to its starting owner and
// liberation from the ruleset. Turn numbers carry on from the last war.
func (s *Service) Prepare(ctx context.Context, actor string, resetPlanets bool) error {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	rs := s.Ruleset()
	return s.store.InTx(ctx, func(q *db.Queries) error {
		state, err := q.GetWarState(ctx)
		if err != nil {
			return err
		}
		if state.Status == StatusRunning {
			return wrongStatus("the war is running: end it first")
		}
		if resetPlanets {
			planets, err := q.ListPlanets(ctx)
			if err != nil {
				return err
			}
			for _, p := range planets {
				rp, ok := rs.Planet(p.ID)
				if !ok {
					continue
				}
				if err := q.SetPlanetState(ctx, db.SetPlanetStateParams{OwnerFaction: rp.Owner, Liberation: rs.StartingLiberation(rp), ID: p.ID}); err != nil {
					return err
				}
			}
		}
		state.Status, state.Outcome = StatusPreparing, sql.NullString{}
		state.StartedAt, state.EndedAt = sql.NullTime{}, sql.NullTime{}
		state.Paused, state.PausedAt = false, sql.NullTime{}
		if err := q.UpdateWarState(ctx, stateParams(state)); err != nil {
			return err
		}
		return audit(ctx, q, actor, "war.prepare", map[string]any{"reset_planets": resetPlanets})
	})
}

// RunTurn plays a turn now, whether or not one is due; the next comes a
// full turn later. It works while the war is paused, so a GM can step
// through turns one at a time.
func (s *Service) RunTurn(ctx context.Context, actor string) (TurnResult, error) {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	var res TurnResult
	err := s.store.InTx(ctx, func(q *db.Queries) error {
		state, err := q.GetWarState(ctx)
		if err != nil {
			return err
		}
		if state.Status != StatusRunning {
			return wrongStatus("the war is %s: turns run only while it is running", state.Status)
		}
		now := s.now()
		if state.Paused && state.PausedAt.Valid {
			// Attacks' deadlines stood still while paused; the pause
			// carries on from this turn.
			if err := shiftAttacks(ctx, q, now.Sub(state.PausedAt.Time)); err != nil {
				return err
			}
			state.PausedAt = nullTime(now)
		}
		if res, err = s.playTurn(ctx, q, state, now, now); err != nil {
			return err
		}
		return audit(ctx, q, actor, "war.turn", map[string]any{"tick": res.Tick})
	})
	s.wakeLoop()
	return res, err
}

// runDueTurn plays a turn if one is due. A turn that is more than a full
// turn late (the server was down) is played once, and the next comes a
// full turn after it: missed turns are skipped, not caught up.
func (s *Service) runDueTurn(ctx context.Context) (res TurnResult, ran bool, err error) {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	err = s.store.InTx(ctx, func(q *db.Queries) error {
		state, err := q.GetWarState(ctx)
		if err != nil {
			return err
		}
		due, ok := s.NextTurnAt(state)
		now := s.now()
		if !ok || now.Before(due) {
			return nil
		}
		at := due
		if now.Sub(due) >= s.TurnLength() {
			at = now
		}
		ran = true
		res, err = s.playTurn(ctx, q, state, now, at)
		return err
	})
	return res, ran, err
}

// Run plays turns as they come due until ctx ends. Run it once, in its
// own goroutine.
func (s *Service) Run(ctx context.Context) {
	const poll = 15 * time.Second // also picks up a changed turn length
	for {
		wait := poll
		if state, err := s.store.GetWarState(ctx); err == nil {
			if due, ok := s.NextTurnAt(state); ok {
				wait = min(poll, max(0, due.Sub(s.now())))
			}
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-s.wake:
			timer.Stop()
			continue
		case <-timer.C:
		}
		res, ran, err := s.runDueTurn(ctx)
		switch {
		case err != nil && ctx.Err() == nil:
			s.logger().Error("war turn failed", "err", err)
			select { // don't spin on a lasting error
			case <-ctx.Done():
				return
			case <-time.After(poll):
			}
		case ran:
			s.logger().Info("war turn", "tick", res.Tick, "contributions", res.Contributions,
				"captured", res.Captured, "lost", res.Lost, "attacks_begun", res.AttacksBegun, "ended", res.Ended)
		}
	}
}

func (s *Service) logger() *slog.Logger {
	if s.log != nil {
		return s.log
	}
	return slog.Default()
}

// wakeLoop makes Run look at the war state again now.
func (s *Service) wakeLoop() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func insertEvent(ctx context.Context, q *db.Queries, tick int64, at time.Time, kind, planet, faction string, details map[string]any) error {
	t := &turn{tick: tick, now: at}
	t.event(kind, planet, faction, details)
	return q.InsertWarEvent(ctx, t.events[0])
}

// RequestError is a request the war can't carry out as asked, such as an
// attack on a planet the players don't hold.
type RequestError struct{ Msg string }

func (e *RequestError) Error() string { return e.Msg }

func badRequest(format string, args ...any) error {
	return &RequestError{Msg: fmt.Sprintf(format, args...)}
}

// IsWrongStatus reports whether err is a WrongStatusError.
func IsWrongStatus(err error) bool {
	var e *WrongStatusError
	return errors.As(err, &e)
}

// shiftAttacks moves the active attacks' deadlines on by d.
func shiftAttacks(ctx context.Context, q *db.Queries, d time.Duration) error {
	attacks, err := q.ListActiveDefenseEvents(ctx)
	if err != nil {
		return err
	}
	for i := range attacks {
		attacks[i].Deadline = attacks[i].Deadline.Add(d)
		if err := q.UpdateDefenseEvent(ctx, updateAttackParams(&attacks[i])); err != nil {
			return err
		}
	}
	return nil
}
