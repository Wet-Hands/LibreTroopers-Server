package war

import "math"

// LiberationInput is everything the liberation formula needs for one
// planet on one tick.
type LiberationInput struct {
	// Current is the planet's liberation before this tick, 0–100.
	Current float64
	// Contributions holds c_i for each accepted mission on the planet
	// this tick: mission base value × difficulty multiplier ×
	// objectives completed, all from the ruleset.
	Contributions []float64
	// ActivePlayers is N_t, players active in the galaxy this tick.
	ActivePlayers int
	// MinPlayers is N_min, the floor that stops a tiny galaxy swinging
	// wildly from one mission.
	MinPlayers int
	// WarSpeed is S, the GM's war speed.
	WarSpeed float64
	// Resistance is r_p, liberation lost per hour.
	Resistance float64
	// TickHours is Δt, the tick length in hours.
	TickHours float64
}

// NextLiberation applies the design's liberation formula:
//
//	L(p,t+1) = clamp(0, 100, L(p,t) + S / max(N_t, N_min) · Σc_i − r_p · Δt)
//
// Dividing by the active player count makes a 20-player galaxy and a
// 2,000-player galaxy move at similar speeds.
func NextLiberation(in LiberationInput) float64 {
	return math.Min(100, math.Max(0, in.Current+NextLiberationDelta(in)))
}

// NextLiberationDelta is how much the liberation formula moves a planet
// this turn, before the clamp to 0–100. Attacks use it for the players'
// defense, with the attack's decay as the resistance.
func NextLiberationDelta(in LiberationInput) float64 {
	var sum float64
	for _, c := range in.Contributions {
		sum += c
	}
	n := max(in.ActivePlayers, in.MinPlayers, 1)
	return in.WarSpeed/float64(n)*sum - in.Resistance*in.TickHours
}
