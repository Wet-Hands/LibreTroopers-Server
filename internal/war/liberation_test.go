package war

import (
	"math"
	"testing"
)

func TestNextLiberation(t *testing.T) {
	base := LiberationInput{
		Current:       50,
		ActivePlayers: 100,
		MinPlayers:    20,
		WarSpeed:      1,
		TickHours:     5.0 / 60,
	}

	tests := []struct {
		name string
		edit func(*LiberationInput)
		want float64
	}{
		{"no missions, no resistance", func(*LiberationInput) {}, 50},
		{"contributions scaled by players", func(in *LiberationInput) {
			in.Contributions = []float64{100, 100}
		}, 52},
		{"small galaxy uses the floor", func(in *LiberationInput) {
			in.ActivePlayers = 2
			in.Contributions = []float64{100}
		}, 55},
		{"resistance per hour", func(in *LiberationInput) {
			in.Resistance = 12 // 1 per 5-minute tick
		}, 49},
		{"war speed", func(in *LiberationInput) {
			in.WarSpeed = 2
			in.Contributions = []float64{100}
		}, 52},
		{"clamped at 100", func(in *LiberationInput) {
			in.Current = 99
			in.Contributions = []float64{10000}
		}, 100},
		{"clamped at 0", func(in *LiberationInput) {
			in.Current = 0.5
			in.Resistance = 1000
		}, 0},
		{"zero players and zero floor don't divide by zero", func(in *LiberationInput) {
			in.ActivePlayers, in.MinPlayers = 0, 0
			in.Contributions = []float64{1}
		}, 51},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := base
			tt.edit(&in)
			if got := NextLiberation(in); math.Abs(got-tt.want) > 1e-9 {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}
