package war

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/ruleset"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

// Which planets players can attack.
const (
	// ScopeFrontLine: enemy planets with a supply line to a planet the
	// players hold.
	ScopeFrontLine = "front_line"
	// ScopeAny: every enemy planet.
	ScopeAny = "any"
)

// Which player planets an enemy's automatic attacks can target.
const (
	// TargetBorder: player planets with a supply line to one of the
	// enemy's planets.
	TargetBorder = "border"
	// TargetAny: every player planet.
	TargetAny = "any"
)

// How an enemy picks among the planets it can attack.
const (
	// ChooseRandom picks any of them.
	ChooseRandom = "random"
	// ChooseNewest picks the one the players took most recently: a
	// counterattack.
	ChooseNewest = "newest"
	// ChooseExposed picks the one with the most supply lines to the
	// enemy's planets.
	ChooseExposed = "exposed"
)

// AggressionAttacksPerDay turns a faction's aggression (0 to 1) into
// attacks per day, when its rules don't set a rate: aggression 1 means
// about this many attacks a day.
const AggressionAttacksPerDay = 2

// Rules are how the war is played, set by GMs in the admin panel. The
// zero value is not valid: start from DefaultRules.
type Rules struct {
	// AttackScope is ScopeFrontLine or ScopeAny.
	AttackScope string `json:"attack_scope"`
	// Enemies holds each enemy faction's automatic attacks, by faction
	// ID. A faction left out has DefaultEnemyRules.
	Enemies map[string]EnemyRules `json:"enemies"`
	// End holds the conditions that end the war. All are off by default:
	// the war goes on until a GM ends it.
	End EndRules `json:"end"`
}

// EnemyRules are one enemy faction's attacks on planets the players hold.
type EnemyRules struct {
	// Automatic lets the faction start attacks on its own. GMs can start
	// attacks for it either way.
	Automatic bool `json:"automatic"`
	// AttacksPerDay is how many attacks the faction starts a day, on
	// average. Nil means its aggression × AggressionAttacksPerDay.
	AttacksPerDay *float64 `json:"attacks_per_day"`
	// MaxActive is how many of its attacks can run at once.
	MaxActive int `json:"max_active"`
	// HoursBetween is the least time between two of its attacks starting.
	HoursBetween float64 `json:"hours_between"`
	// StartAfterHours is how long after the war starts its first
	// automatic attack can come.
	StartAfterHours float64 `json:"start_after_hours"`
	// Targeting is TargetBorder or TargetAny.
	Targeting string `json:"targeting"`
	// Choice is ChooseRandom, ChooseNewest or ChooseExposed.
	Choice string `json:"choice"`
	// Protected planets are never attacked automatically.
	Protected []string `json:"protected"`

	// These are copied to each attack when it starts.

	// DurationHours is how long the players have to defend.
	DurationHours float64 `json:"duration_hours"`
	// Target is the defense the players need, in the units liberation
	// uses: missions on the planet add to it the way they add liberation.
	Target float64 `json:"target"`
	// DecayPerHour is defense lost each hour, as resistance is for
	// liberation.
	DecayPerHour float64 `json:"decay_per_hour"`
	// LossLiberation is the planet's liberation when the enemy takes it.
	LossLiberation float64 `json:"loss_liberation"`
}

// EndRules end the war in victory or defeat, or after a time.
type EndRules struct {
	// CaptureAll: victory when the players hold every planet.
	CaptureAll bool `json:"capture_all"`
	// VictoryPlanets: victory when the players hold all of these.
	VictoryPlanets []string `json:"victory_planets"`
	// NoPlanetsLeft: defeat when the players hold no planet.
	NoPlanetsLeft bool `json:"no_planets_left"`
	// DefeatPlanets: defeat when an enemy holds any of these, such as the
	// players' home world.
	DefeatPlanets []string `json:"defeat_planets"`
	// MaxTurns ends the war after this many turns. 0 means no limit.
	MaxTurns int `json:"max_turns"`
	// EndAt ends the war at this time, if set.
	EndAt *time.Time `json:"end_at"`
}

// DefaultRules are the rules of a galaxy no GM has changed: players
// attack along the front line, enemies don't attack on their own, and
// the war never ends by itself.
func DefaultRules() Rules {
	return Rules{AttackScope: ScopeFrontLine, Enemies: map[string]EnemyRules{}, End: EndRules{VictoryPlanets: []string{}, DefeatPlanets: []string{}}}
}

// DefaultEnemyRules are an enemy's rules until a GM changes them.
func DefaultEnemyRules() EnemyRules {
	return EnemyRules{
		MaxActive:       1,
		HoursBetween:    12,
		StartAfterHours: 24,
		Targeting:       TargetBorder,
		Choice:          ChooseRandom,
		Protected:       []string{},
		DurationHours:   48,
		Target:          100,
	}
}

// UnmarshalJSON fills in the defaults for fields the JSON leaves out.
func (r *Rules) UnmarshalJSON(b []byte) error {
	type plain Rules
	p := plain(DefaultRules())
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	if p.Enemies == nil {
		p.Enemies = map[string]EnemyRules{}
	}
	*r = Rules(p)
	return nil
}

// UnmarshalJSON fills in the defaults for fields the JSON leaves out.
func (e *EnemyRules) UnmarshalJSON(b []byte) error {
	type plain EnemyRules
	p := plain(DefaultEnemyRules())
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	*e = EnemyRules(p)
	return nil
}

// UnmarshalJSON keeps the lists non-nil.
func (e *EndRules) UnmarshalJSON(b []byte) error {
	type plain EndRules
	p := plain(EndRules{VictoryPlanets: []string{}, DefeatPlanets: []string{}})
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	if p.VictoryPlanets == nil {
		p.VictoryPlanets = []string{}
	}
	if p.DefeatPlanets == nil {
		p.DefeatPlanets = []string{}
	}
	*e = EndRules(p)
	return nil
}

// Enemy returns an enemy faction's rules.
func (r Rules) Enemy(faction string) EnemyRules {
	if e, ok := r.Enemies[faction]; ok {
		return e
	}
	return DefaultEnemyRules()
}

// For returns the rules with an entry for every enemy faction in rs and
// none for factions rs no longer has, as the admin panel shows them.
func (r Rules) For(rs *ruleset.Ruleset) Rules {
	out := r
	out.Enemies = map[string]EnemyRules{}
	for _, f := range rs.Factions {
		if f.Kind == ruleset.KindEnemy {
			out.Enemies[f.ID] = r.Enemy(f.ID)
		}
	}
	return out
}

// AttackRate is how many attacks a day the faction starts on average.
func (e EnemyRules) AttackRate(f *ruleset.Faction) float64 {
	if e.AttacksPerDay != nil {
		return *e.AttacksPerDay
	}
	if f == nil {
		return 0
	}
	return f.Aggression * AggressionAttacksPerDay
}

// InvalidRulesError lists what is wrong with rules a GM sent.
type InvalidRulesError struct{ Problems []string }

func (e *InvalidRulesError) Error() string { return strings.Join(e.Problems, "; ") }

// Validate checks rules against the ruleset the galaxy plays.
func (r Rules) Validate(rs *ruleset.Ruleset) error {
	var problems []string
	fail := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	between := func(name string, v, lo, hi float64) {
		if math.IsNaN(v) || v < lo || v > hi {
			fail("%s must be %g to %g", name, lo, hi)
		}
	}
	planets := func(name string, ids []string) {
		seen := map[string]bool{}
		for _, id := range ids {
			if _, ok := rs.Planet(id); !ok {
				fail("%s: no planet %q", name, id)
			}
			if seen[id] {
				fail("%s: %q is listed twice", name, id)
			}
			seen[id] = true
		}
	}

	if r.AttackScope != ScopeFrontLine && r.AttackScope != ScopeAny {
		fail("attack_scope must be %q or %q", ScopeFrontLine, ScopeAny)
	}
	for id, e := range r.Enemies {
		f, ok := rs.Faction(id)
		if !ok || f.Kind != ruleset.KindEnemy {
			fail("enemies: %q is not an enemy faction", id)
			continue
		}
		p := "enemies." + id + "."
		if e.AttacksPerDay != nil {
			between(p+"attacks_per_day", *e.AttacksPerDay, 0, 1000)
		}
		between(p+"max_active", float64(e.MaxActive), 1, 100)
		between(p+"hours_between", e.HoursBetween, 0, 24*365)
		between(p+"start_after_hours", e.StartAfterHours, 0, 24*365)
		between(p+"duration_hours", e.DurationHours, 0.05, 24*365)
		between(p+"target", e.Target, 0.01, 1e6)
		between(p+"decay_per_hour", e.DecayPerHour, 0, 1e6)
		between(p+"loss_liberation", e.LossLiberation, 0, 99)
		if e.Targeting != TargetBorder && e.Targeting != TargetAny {
			fail("%stargeting must be %q or %q", p, TargetBorder, TargetAny)
		}
		if !slices.Contains([]string{ChooseRandom, ChooseNewest, ChooseExposed}, e.Choice) {
			fail("%schoice must be %q, %q or %q", p, ChooseRandom, ChooseNewest, ChooseExposed)
		}
		planets(p+"protected", e.Protected)
	}
	planets("end.victory_planets", r.End.VictoryPlanets)
	planets("end.defeat_planets", r.End.DefeatPlanets)
	between("end.max_turns", float64(r.End.MaxTurns), 0, 1e9)
	if len(problems) > 0 {
		return &InvalidRulesError{Problems: problems}
	}
	return nil
}

// RulesInfo is the rules with who last changed them.
type RulesInfo struct {
	Rules     Rules
	UpdatedBy string
	UpdatedAt time.Time // zero if never changed
}

// readRules reads the stored rules. Rules that no longer parse (which
// takes a hand edit of the database) count as the defaults, so the war
// keeps running.
func readRules(ctx context.Context, q *db.Queries) (RulesInfo, error) {
	row, err := q.GetWarRules(ctx)
	if err != nil {
		return RulesInfo{}, err
	}
	info := RulesInfo{Rules: DefaultRules(), UpdatedBy: row.UpdatedBy}
	if row.UpdatedAt.Valid {
		info.UpdatedAt = row.UpdatedAt.Time
	}
	var r Rules
	if err := json.Unmarshal([]byte(row.Rules), &r); err == nil {
		info.Rules = r
	}
	return info, nil
}

// Rules returns the war's rules.
func (s *Service) Rules(ctx context.Context) (RulesInfo, error) {
	return readRules(ctx, s.store.Queries)
}

// ErrNoChange means a request would change nothing.
var ErrNoChange = errors.New("nothing to change")

// SetRules replaces the war's rules, after checking them, and records the
// change in the audit log.
func (s *Service) SetRules(ctx context.Context, actor string, r Rules) error {
	if err := r.Validate(s.Ruleset()); err != nil {
		return err
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return s.store.InTx(ctx, func(q *db.Queries) error {
		before, err := readRules(ctx, q)
		if err != nil {
			return err
		}
		if err := q.SetWarRules(ctx, db.SetWarRulesParams{Rules: string(raw), UpdatedBy: actor, UpdatedAt: nullTime(s.now())}); err != nil {
			return err
		}
		return audit(ctx, q, actor, "war.rules", map[string]any{"before": before.Rules, "after": r})
	})
}
