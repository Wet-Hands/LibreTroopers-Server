package war

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/config"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

// warTest is a galaxy playing the example ruleset, with a clock the test
// moves. The example's front line: the players (coalition) hold harbor,
// meridian and tessaly; ochre and saltmarch (brood) and kiln and anvil
// (lattice) are next to them.
type warTest struct {
	t   *testing.T
	ctx context.Context
	svc *Service
	now time.Time
}

func newWarTest(t *testing.T) *warTest {
	t.Helper()
	w := &warTest{t: t, ctx: context.Background(), now: time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)}
	w.svc = New(newStore(t), loadExample(t))
	w.svc.now = func() time.Time { return w.now }
	w.svc.rng = rand.New(rand.NewPCG(1, 2))
	w.svc.UseConfig(func() config.War { return config.War{TurnHours: 1, WarSpeed: 1, MinPlayers: 10} })
	if _, err := w.svc.LoadRuleset(w.ctx); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *warTest) must(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *warTest) start() {
	w.t.Helper()
	w.must(w.svc.Start(w.ctx, "gm"))
}

func (w *warTest) setRules(edit func(*Rules)) {
	w.t.Helper()
	r := DefaultRules()
	edit(&r)
	w.must(w.svc.SetRules(w.ctx, "gm", r))
}

// turn moves the clock on an hour (one turn) and plays the turn due.
func (w *warTest) turn() TurnResult {
	w.t.Helper()
	w.now = w.now.Add(time.Hour)
	res, ran, err := w.svc.runDueTurn(w.ctx)
	w.must(err)
	if !ran {
		w.t.Fatal("no turn was due")
	}
	return res
}

func (w *warTest) planet(id string) db.Planet {
	w.t.Helper()
	p, err := w.svc.store.GetPlanet(w.ctx, id)
	w.must(err)
	return p
}

func (w *warTest) state() db.WarState {
	w.t.Helper()
	s, err := w.svc.store.GetWarState(w.ctx)
	w.must(err)
	return s
}

func (w *warTest) contribute(planet string, amounts ...float64) {
	w.t.Helper()
	w.must(w.svc.AddContributions(w.ctx, planet, SourceSimulator, "", amounts))
}

func (w *warTest) activeAttacks() []db.DefenseEvent {
	w.t.Helper()
	a, err := w.svc.store.ListActiveDefenseEvents(w.ctx)
	w.must(err)
	return a
}

func (w *warTest) eventKinds() []string {
	w.t.Helper()
	events, err := w.svc.Events(w.ctx, 100)
	w.must(err)
	var kinds []string
	for i := len(events) - 1; i >= 0; i-- {
		kinds = append(kinds, events[i].Kind+":"+events[i].PlanetID.String)
	}
	return kinds
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestWarStartsPreparedAndOnlyOnce(t *testing.T) {
	w := newWarTest(t)
	if s := w.state(); s.Status != StatusPreparing || s.Tick != 0 {
		t.Fatalf("new galaxy: %+v", s)
	}
	if _, ran, err := w.svc.runDueTurn(w.ctx); err != nil || ran {
		t.Fatalf("a turn ran before the war started: %v %v", ran, err)
	}
	if err := w.svc.AddContributions(w.ctx, "ochre", SourceSimulator, "", []float64{1}); !IsWrongStatus(err) {
		t.Errorf("contribution before the start: %v", err)
	}

	w.start()
	s := w.state()
	if s.Status != StatusRunning || s.Tick != 1 || s.StartedTick != 1 || !s.LastTickAt.Time.Equal(w.now) {
		t.Fatalf("started: %+v", s)
	}
	if err := w.svc.Start(w.ctx, "gm"); !IsWrongStatus(err) {
		t.Errorf("second start: %v", err)
	}
	// Not due yet.
	w.now = w.now.Add(59 * time.Minute)
	if _, ran, _ := w.svc.runDueTurn(w.ctx); ran {
		t.Error("turn ran early")
	}
	w.now = w.now.Add(-59 * time.Minute)
	if res := w.turn(); res.Tick != 2 {
		t.Errorf("turn = %+v", res)
	}
	hist, err := w.svc.History(w.ctx, "ochre", w.now.Add(-24*time.Hour), w.now)
	w.must(err)
	if len(hist) != 2 || hist[0].Tick != 1 || hist[1].Tick != 2 {
		t.Errorf("history = %+v", hist)
	}
}

func TestResistanceOnlyOnTheFrontLine(t *testing.T) {
	w := newWarTest(t)
	w.start()
	w.turn()
	// Ochre (front line, 20%, resistance 1.5/h) loses 1.5 in an hour.
	if p := w.planet("ochre"); !near(p.Liberation, 18.5) {
		t.Errorf("ochre = %v", p.Liberation)
	}
	// Kiln (front line, 35%, resistance 1).
	if p := w.planet("kiln"); !near(p.Liberation, 34) {
		t.Errorf("kiln = %v", p.Liberation)
	}

	// Behind the lines nothing moves, even with contributions.
	w.must(w.svc.SetPlanetLiberation("forge-heart", 50))
	w.contribute("forge-heart", 1000)
	w.turn()
	if p := w.planet("forge-heart"); p.Liberation != 50 {
		t.Errorf("forge-heart = %v", p.Liberation)
	}

	// With every planet in reach, it does.
	w.setRules(func(r *Rules) { r.AttackScope = ScopeAny })
	w.turn()
	if p := w.planet("forge-heart"); !near(p.Liberation, 46) {
		t.Errorf("forge-heart with scope any = %v", p.Liberation)
	}
}

// SetPlanetLiberation sets a planet's liberation without a GM action, for tests.
func (s *Service) SetPlanetLiberation(id string, lib float64) error {
	p, err := s.store.GetPlanet(context.Background(), id)
	if err != nil {
		return err
	}
	return s.store.SetPlanetState(context.Background(), db.SetPlanetStateParams{OwnerFaction: p.OwnerFaction, Liberation: lib, ID: id})
}

func TestContributionsCapturePlanets(t *testing.T) {
	w := newWarTest(t)
	w.start()
	// 10 expected players: each point of contribution is 0.1%.
	w.contribute("saltmarch", 300, 200)
	res := w.turn()
	if res.Contributions != 2 {
		t.Errorf("turn = %+v", res)
	}
	if p := w.planet("saltmarch"); !near(p.Liberation, 48) { // 50 − 2 resistance
		t.Errorf("saltmarch = %v", p.Liberation)
	}
	// Spent: the next turn doesn't count them again.
	w.turn()
	if p := w.planet("saltmarch"); !near(p.Liberation, 46) {
		t.Errorf("saltmarch after = %v", p.Liberation)
	}

	w.contribute("saltmarch", 1000)
	res = w.turn()
	p := w.planet("saltmarch")
	if p.OwnerFaction != "coalition" || p.Liberation != 100 || !slices.Equal(res.Captured, []string{"saltmarch"}) {
		t.Fatalf("saltmarch = %+v, turn = %+v", p, res)
	}
	// Rime is now on the front line, and loses liberation to resistance.
	w.must(w.svc.SetPlanetLiberation("rime", 10))
	w.turn()
	if p := w.planet("rime"); !near(p.Liberation, 7.5) {
		t.Errorf("rime = %v", p.Liberation)
	}
	if kinds := w.eventKinds(); !slices.Contains(kinds, "planet_captured:saltmarch") {
		t.Errorf("events = %v", kinds)
	}
}

func TestActivePlayersScaleContributions(t *testing.T) {
	w := newWarTest(t)
	w.start()
	// 20 players took part in the last day: twice the 10 expected.
	for i := range 20 {
		id := "p" + string(rune('a'+i))
		_, err := w.svc.store.DB.ExecContext(w.ctx, `INSERT INTO players (id, name) VALUES (?, ?)`, id, id)
		w.must(err)
		w.must(w.svc.AddContributions(w.ctx, "anvil", SourceMission, id, []float64{10}))
	}
	res := w.turn()
	if res.ActivePlayers != 20 {
		t.Errorf("active = %d", res.ActivePlayers)
	}
	if p := w.planet("anvil"); !near(p.Liberation, 8) { // 200/20 − 2
		t.Errorf("anvil = %v", p.Liberation)
	}
}

func TestMissedTurnsAreSkipped(t *testing.T) {
	w := newWarTest(t)
	w.start()
	start := w.now
	// Down for five and a half hours: one turn, and the next an hour later.
	w.now = start.Add(5*time.Hour + 30*time.Minute)
	res, ran, err := w.svc.runDueTurn(w.ctx)
	w.must(err)
	if !ran || res.Tick != 2 {
		t.Fatalf("ran %v, %+v", ran, res)
	}
	if s := w.state(); !s.LastTickAt.Time.Equal(w.now) {
		t.Errorf("last turn at %v, want %v", s.LastTickAt.Time, w.now)
	}
	if _, ran, _ := w.svc.runDueTurn(w.ctx); ran {
		t.Error("a second turn ran")
	}
	// A turn a little late keeps the schedule.
	w.now = w.now.Add(time.Hour + 10*time.Second)
	_, ran, err = w.svc.runDueTurn(w.ctx)
	w.must(err)
	if s := w.state(); !ran || !s.LastTickAt.Time.Equal(start.Add(6*time.Hour+30*time.Minute)) {
		t.Errorf("ran %v, last turn at %v", ran, s.LastTickAt.Time)
	}
}

func TestPauseStopsTheClock(t *testing.T) {
	w := newWarTest(t)
	w.start()
	attack, err := w.svc.StartAttack(w.ctx, "gm", AttackRequest{Planet: "meridian", Attacker: "brood"})
	w.must(err)

	w.now = w.now.Add(30 * time.Minute)
	w.must(w.svc.SetPaused(w.ctx, "gm", true))
	w.now = w.now.Add(10 * time.Hour)
	if _, ran, _ := w.svc.runDueTurn(w.ctx); ran {
		t.Fatal("a turn ran while paused")
	}
	w.must(w.svc.SetPaused(w.ctx, "gm", false))
	s := w.state()
	next, _ := w.svc.NextTurnAt(s)
	if want := w.now.Add(30 * time.Minute); !next.Equal(want) {
		t.Errorf("next turn at %v, want %v", next, want)
	}
	a, err := w.svc.store.GetDefenseEvent(w.ctx, attack.ID)
	w.must(err)
	if want := attack.Deadline.Add(10 * time.Hour); !a.Deadline.Equal(want) {
		t.Errorf("deadline %v, want %v", a.Deadline, want)
	}

	// Stepping while paused: the turn runs, the pause goes on, and the
	// attack's deadline moves on by the time paused before the step.
	w.must(w.svc.SetPaused(w.ctx, "gm", true))
	w.now = w.now.Add(2 * time.Hour)
	res, err := w.svc.RunTurn(w.ctx, "gm")
	w.must(err)
	if res.Tick != 2 || !w.state().Paused {
		t.Errorf("step: %+v, %+v", res, w.state())
	}
	a, err = w.svc.store.GetDefenseEvent(w.ctx, attack.ID)
	w.must(err)
	if want := attack.Deadline.Add(12 * time.Hour); !a.Deadline.Equal(want) || a.Status != AttackActive {
		t.Errorf("after step: %+v, want deadline %v", a, want)
	}
}

func TestAttacksAreHeldOrLost(t *testing.T) {
	w := newWarTest(t)
	w.start()
	dur, target := 2.5, 50.0
	held, err := w.svc.StartAttack(w.ctx, "gm", AttackRequest{Planet: "meridian", Attacker: "brood", DurationHours: &dur, Target: &target})
	w.must(err)
	lost, err := w.svc.StartAttack(w.ctx, "gm", AttackRequest{Planet: "tessaly", Attacker: "lattice", DurationHours: &dur})
	w.must(err)
	if _, err := w.svc.StartAttack(w.ctx, "gm", AttackRequest{Planet: "tessaly", Attacker: "brood"}); err == nil {
		t.Error("second attack on tessaly started")
	}
	if _, err := w.svc.StartAttack(w.ctx, "gm", AttackRequest{Planet: "kiln", Attacker: "brood"}); err == nil {
		t.Error("attack on an enemy planet started")
	}

	w.contribute("meridian", 300) // 30 of 50
	w.contribute("tessaly", 900)
	w.turn()
	a, _ := w.svc.store.GetDefenseEvent(w.ctx, held.ID)
	if !near(a.Progress, 30) || a.Status != AttackActive {
		t.Errorf("meridian attack after a turn: %+v", a)
	}
	w.contribute("meridian", 300)
	res := w.turn()
	a, _ = w.svc.store.GetDefenseEvent(w.ctx, held.ID)
	if a.Status != AttackHeld || res.AttacksHeld != 1 {
		t.Errorf("meridian attack: %+v", a)
	}
	// Tessaly's defense reached 90 of 100: not enough, and at the
	// deadline the planet falls.
	res = w.turn()
	a, _ = w.svc.store.GetDefenseEvent(w.ctx, lost.ID)
	p := w.planet("tessaly")
	if a.Status != AttackLost || p.OwnerFaction != "lattice" || p.Liberation != 0 || !slices.Equal(res.Lost, []string{"tessaly"}) {
		t.Errorf("tessaly: attack %+v, planet %+v", a, p)
	}
	if p := w.planet("meridian"); p.OwnerFaction != "coalition" {
		t.Errorf("meridian = %+v", p)
	}
}

func TestGMEditsAndCancelsAttacks(t *testing.T) {
	w := newWarTest(t)
	w.start()
	a, err := w.svc.StartAttack(w.ctx, "gm", AttackRequest{Planet: "meridian", Attacker: "brood"})
	w.must(err)
	later := a.Deadline.Add(48 * time.Hour)
	progress := 12.0
	a, err = w.svc.UpdateAttack(w.ctx, "gm", a.ID, AttackChange{Deadline: &later, Progress: &progress})
	w.must(err)
	if !a.Deadline.Equal(later) || a.Progress != 12 {
		t.Errorf("updated: %+v", a)
	}
	w.must(w.svc.CancelAttack(w.ctx, "gm", a.ID))
	if err := w.svc.CancelAttack(w.ctx, "gm", a.ID); err == nil {
		t.Error("cancelled twice")
	}

	// A GM handing an attacked planet to the enemy ends the attack.
	b, err := w.svc.StartAttack(w.ctx, "gm", AttackRequest{Planet: "tessaly", Attacker: "lattice"})
	w.must(err)
	owner := "lattice"
	_, err = w.svc.SetPlanet(w.ctx, "gm", "tessaly", PlanetChange{Owner: &owner})
	w.must(err)
	b, _ = w.svc.store.GetDefenseEvent(w.ctx, b.ID)
	if b.Status != AttackCancelled {
		t.Errorf("attack on a planet the GM gave away: %+v", b)
	}
	kinds := w.eventKinds()
	want := []string{"war_started:", "attack_started:meridian", "attack_cancelled:meridian", "attack_started:tessaly", "planet_lost:tessaly", "attack_cancelled:tessaly"}
	if !slices.Equal(kinds, want) {
		t.Errorf("events = %v\nwant %v", kinds, want)
	}
}

func TestEnemyAttacksOnTheirOwn(t *testing.T) {
	w := newWarTest(t)
	rate := 1000.0 // an attack every turn it may
	w.setRules(func(r *Rules) {
		e := DefaultEnemyRules()
		e.Automatic, e.AttacksPerDay, e.StartAfterHours, e.HoursBetween = true, &rate, 2, 3
		r.Enemies["brood"] = e
	})
	w.start()
	if res := w.turn(); res.AttacksBegun != 0 {
		t.Fatalf("attacked before start_after_hours: %+v", res)
	}
	res := w.turn()
	attacks := w.activeAttacks()
	// The brood borders only meridian.
	if res.AttacksBegun != 1 || len(attacks) != 1 || attacks[0].PlanetID != "meridian" || attacks[0].Attacker != "brood" || attacks[0].Source != "enemy" {
		t.Fatalf("turn %+v, attacks %+v", res, attacks)
	}
	if !attacks[0].Deadline.Equal(w.now.Add(48 * time.Hour)) {
		t.Errorf("deadline = %v", attacks[0].Deadline)
	}
	// One at a time (max_active 1), and the lattice stays quiet.
	w.turn()
	w.turn()
	w.turn()
	if n := len(w.activeAttacks()); n != 1 {
		t.Errorf("%d attacks", n)
	}
	w.must(w.svc.CancelAttack(w.ctx, "gm", attacks[0].ID))
	w.turn() // 4 hours since the last started: another
	if a := w.activeAttacks(); len(a) != 1 || a[0].ID == attacks[0].ID {
		t.Errorf("attacks = %+v", a)
	}
}

func TestEnemyTargeting(t *testing.T) {
	rate := 1000.0
	w := newWarTest(t)
	w.setRules(func(r *Rules) {
		e := DefaultEnemyRules()
		e.Automatic, e.AttacksPerDay, e.StartAfterHours, e.HoursBetween, e.MaxActive = true, &rate, 0, 0, 5
		e.Targeting, e.Protected = TargetAny, []string{"harbor"}
		r.Enemies["lattice"] = e
	})
	w.start()
	for range 4 {
		w.turn()
	}
	var hit []string
	for _, a := range w.activeAttacks() {
		hit = append(hit, a.PlanetID)
	}
	slices.Sort(hit)
	// Harbor is protected and no planet is attacked twice.
	if !slices.Equal(hit, []string{"meridian", "tessaly"}) {
		t.Errorf("attacked %v", hit)
	}

	// Newest: the counterattack goes to the planet just taken.
	w2 := newWarTest(t)
	w2.setRules(func(r *Rules) {
		e := DefaultEnemyRules()
		e.Automatic, e.AttacksPerDay, e.StartAfterHours, e.Choice, e.Targeting = true, &rate, 3, ChooseNewest, TargetAny
		r.Enemies["brood"] = e
	})
	w2.start()
	w2.contribute("ochre", 2000)
	w2.turn()
	w2.turn()
	w2.turn()
	if a := w2.activeAttacks(); len(a) != 1 || a[0].PlanetID != "ochre" {
		t.Errorf("counterattack = %+v", a)
	}
}

func TestAttackChanceFollowsTheRate(t *testing.T) {
	w := newWarTest(t)
	// Aggression 0.6 × 2 = 1.2 attacks a day; hours_between 0 so every
	// turn may attack, and each attack is cancelled at once.
	w.setRules(func(r *Rules) {
		e := DefaultEnemyRules()
		e.Automatic, e.StartAfterHours, e.HoursBetween = true, 0, 0
		r.Enemies["brood"] = e
	})
	w.start()
	begun := 0
	for range 24 * 30 {
		begun += w.turn().AttacksBegun
		for _, a := range w.activeAttacks() {
			w.must(w.svc.CancelAttack(w.ctx, "gm", a.ID))
		}
	}
	if begun < 20 || begun > 55 { // expect 36
		t.Errorf("%d attacks in 30 days", begun)
	}
}

func TestEndConditions(t *testing.T) {
	cases := []struct {
		name    string
		rules   func(*Rules)
		play    func(*warTest)
		outcome string
	}{
		{"never by default", func(*Rules) {}, func(w *warTest) {
			w.contribute("ochre", 5000)
		}, ""},
		{"victory planets", func(r *Rules) { r.End.VictoryPlanets = []string{"ochre", "saltmarch"} }, func(w *warTest) {
			w.contribute("ochre", 5000)
			w.contribute("saltmarch", 5000)
		}, OutcomeVictory},
		{"defeat planets", func(r *Rules) { r.End.DefeatPlanets = []string{"harbor"} }, func(w *warTest) {
			owner := "brood"
			_, err := w.svc.SetPlanet(w.ctx, "gm", "harbor", PlanetChange{Owner: &owner})
			w.must(err)
		}, OutcomeDefeat},
		{"no planets left", func(r *Rules) { r.End.NoPlanetsLeft = true }, func(w *warTest) {
			owner := "lattice"
			for _, id := range []string{"harbor", "meridian", "tessaly"} {
				_, err := w.svc.SetPlanet(w.ctx, "gm", id, PlanetChange{Owner: &owner})
				w.must(err)
			}
		}, OutcomeDefeat},
		{"capture all", func(r *Rules) { r.End.CaptureAll = true; r.AttackScope = ScopeAny }, func(w *warTest) {
			for _, id := range []string{"ochre", "saltmarch", "verdance", "kiln", "anvil", "rime", "forge-heart"} {
				w.contribute(id, 5000)
			}
		}, OutcomeVictory},
		{"max turns", func(r *Rules) { r.End.MaxTurns = 1 }, func(*warTest) {}, OutcomeEnded},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWarTest(t)
			w.setRules(c.rules)
			w.start()
			c.play(w)
			res := w.turn()
			s := w.state()
			if res.Outcome != c.outcome || (c.outcome != "") != (s.Status == StatusEnded) || s.Outcome.String != c.outcome {
				t.Errorf("turn %+v, state %+v", res, s)
			}
			if c.outcome != "" {
				if _, ran, _ := w.svc.runDueTurn(w.ctx); ran {
					t.Error("turn ran after the end")
				}
			}
		})
	}
}

func TestEndAtAndGMEnd(t *testing.T) {
	w := newWarTest(t)
	end := w.now.Add(90 * time.Minute)
	w.setRules(func(r *Rules) { r.End.EndAt = &end })
	w.start()
	if w.turn().Ended {
		t.Fatal("ended early")
	}
	if res := w.turn(); res.Outcome != OutcomeEnded {
		t.Errorf("turn = %+v", res)
	}

	w2 := newWarTest(t)
	w2.start()
	_, err := w2.svc.StartAttack(w2.ctx, "gm", AttackRequest{Planet: "meridian", Attacker: "brood"})
	w2.must(err)
	w2.must(w2.svc.End(w2.ctx, "gm", OutcomeVictory))
	if s := w2.state(); s.Status != StatusEnded || s.Outcome.String != OutcomeVictory {
		t.Errorf("state = %+v", s)
	}
	if n := len(w2.activeAttacks()); n != 0 {
		t.Errorf("%d attacks left", n)
	}
	if err := w2.svc.SetPaused(w2.ctx, "gm", true); !IsWrongStatus(err) {
		t.Errorf("pause after the end: %v", err)
	}

	// A new war: back to the starting map, turn numbers carry on.
	owner := "coalition"
	_, err = w2.svc.SetPlanet(w2.ctx, "gm", "ochre", PlanetChange{Owner: &owner})
	w2.must(err)
	w2.must(w2.svc.Prepare(w2.ctx, "gm", true))
	if p := w2.planet("ochre"); p.OwnerFaction != "brood" || p.Liberation != 20 {
		t.Errorf("ochre after reset = %+v", p)
	}
	w2.start()
	if s := w2.state(); s.Tick != 2 || s.StartedTick != 2 || s.Status != StatusRunning || s.Outcome.Valid {
		t.Errorf("second war = %+v", s)
	}
}

func TestRulesDefaultsAndValidation(t *testing.T) {
	var r Rules
	if err := json.Unmarshal([]byte(`{"enemies": {"brood": {"automatic": true, "max_active": 3}}}`), &r); err != nil {
		t.Fatal(err)
	}
	b := r.Enemy("brood")
	if r.AttackScope != ScopeFrontLine || !b.Automatic || b.MaxActive != 3 || b.DurationHours != 48 || b.Targeting != TargetBorder || b.Protected == nil {
		t.Errorf("parsed = %+v, brood = %+v", r, b)
	}
	if l := r.Enemy("lattice"); l.Automatic || l.MaxActive != 1 {
		t.Errorf("lattice = %+v", l)
	}
	rs := loadExample(t)
	if f := r.For(rs); len(f.Enemies) != 2 {
		t.Errorf("for = %+v", f)
	}
	if got := DefaultEnemyRules().AttackRate(&rs.Factions[1]); !near(got, 1.2) {
		t.Errorf("rate from aggression = %v", got)
	}

	bad := DefaultRules()
	bad.AttackScope = "everywhere"
	e := DefaultEnemyRules()
	e.MaxActive, e.Choice, e.Protected = 0, "closest", []string{"nowhere"}
	bad.Enemies["coalition"] = e
	bad.Enemies["brood"] = e
	bad.End.VictoryPlanets = []string{"atlantis"}
	err := bad.Validate(rs)
	var inv *InvalidRulesError
	if !errors.As(err, &inv) || len(inv.Problems) != 6 {
		t.Errorf("problems = %v", err)
	}
	if err := DefaultRules().Validate(rs); err != nil {
		t.Error(err)
	}
}

func TestContribution(t *testing.T) {
	rs := loadExample(t)
	c, err := Contribution(rs, "sever-relay", 3, 0.5)
	if err != nil || !near(c, 12*1.5*0.5) {
		t.Errorf("contribution = %v, %v", c, err)
	}
	if _, err := Contribution(rs, "sever-relay", 9, 1); err == nil {
		t.Error("unknown difficulty accepted")
	}
}

func TestRunPlaysDueTurns(t *testing.T) {
	w := newWarTest(t)
	w.start()
	w.now = w.now.Add(time.Hour)
	ctx, cancel := context.WithCancel(w.ctx)
	done := make(chan struct{})
	go func() { w.svc.Run(ctx); close(done) }()
	deadline := time.Now().Add(5 * time.Second)
	for w.state().Tick < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
	if s := w.state(); s.Tick != 2 {
		t.Errorf("tick = %d", s.Tick)
	}
}

func TestSeveralAttacksInALongTurn(t *testing.T) {
	w := newWarTest(t)
	w.svc.UseConfig(func() config.War { return config.War{TurnHours: 12, WarSpeed: 1, MinPlayers: 10} })
	rate := 100.0
	w.setRules(func(r *Rules) {
		e := DefaultEnemyRules()
		e.Automatic, e.AttacksPerDay, e.StartAfterHours, e.HoursBetween, e.MaxActive, e.Targeting = true, &rate, 0, 0, 2, TargetAny
		r.Enemies["lattice"] = e
	})
	w.start()
	w.now = w.now.Add(12 * time.Hour)
	res, ran, err := w.svc.runDueTurn(w.ctx)
	w.must(err)
	// 50 expected in 12 hours: as many as max_active allows.
	if !ran || res.AttacksBegun != 2 || len(w.activeAttacks()) != 2 {
		t.Errorf("turn %+v, attacks %+v", res, w.activeAttacks())
	}

	// Spaced attacks start one a turn, however high the rate.
	w2 := newWarTest(t)
	w2.svc.UseConfig(func() config.War { return config.War{TurnHours: 12, WarSpeed: 1, MinPlayers: 10} })
	w2.setRules(func(r *Rules) {
		e := DefaultEnemyRules()
		e.Automatic, e.AttacksPerDay, e.StartAfterHours, e.HoursBetween, e.MaxActive, e.Targeting = true, &rate, 0, 1, 3, TargetAny
		r.Enemies["lattice"] = e
	})
	w2.start()
	w2.now = w2.now.Add(12 * time.Hour)
	res, _, err = w2.svc.runDueTurn(w2.ctx)
	w2.must(err)
	if res.AttacksBegun != 1 {
		t.Errorf("spaced: %+v", res)
	}
}
