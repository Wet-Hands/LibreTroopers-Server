package ruleset

import (
	"math"
	"strings"
	"testing"
)

// withMap loads the example ruleset with galaxy.json's map section set
// to settings, and edits made by edit.
func withMap(t *testing.T, settings string, edit func(galaxy string) string) *Ruleset {
	t.Helper()
	galaxy := replaceIn(t, "galaxy.json", `"biomes": [`, `"map": `+settings+`,
  "biomes": [`)
	if edit != nil {
		galaxy = edit(galaxy)
	}
	rs, err := Load(copyExample(t, map[string]string{"galaxy.json": galaxy}))
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

// insideRings is the even-odd rule over every ring.
func insideRings(p Position, rings [][]Position) bool {
	in := false
	for _, r := range rings {
		if inside(p, r) {
			in = !in
		}
	}
	return in
}

func TestCellPlanets(t *testing.T) {
	rs := loadExample(t)
	l := rs.Layout()
	for _, s := range l.Sectors {
		if len(s.CellPlanets) != len(s.Cells) {
			t.Fatalf("sector %s: %d cell planets for %d cells", s.ID, len(s.CellPlanets), len(s.Cells))
		}
		for i, id := range s.CellPlanets {
			p, ok := rs.Planet(id)
			if !ok || p.Sector != s.ID {
				t.Errorf("sector %s's cell %d belongs to %q, not one of its planets", s.ID, i, id)
				continue
			}
			if !inside(p.Position, s.Cells[i]) {
				t.Errorf("planet %s isn't inside its own cell", id)
			}
		}
	}

	// A hand-drawn territory belongs to no one planet.
	rs = withMap(t, `{}`, func(g string) string {
		return strings.Replace(g, `{ "id": "haven", "name": "Haven Reach" }`,
			`{ "id": "haven", "name": "Haven Reach", "border": [{ "x": -90, "y": -30 }, { "x": 90, "y": -30 }, { "x": 90, "y": 80 }, { "x": -90, "y": 80 }] }`, 1)
	})
	if haven := sectorLayout(t, rs.Layout(), "haven"); len(haven.CellPlanets) != 1 || haven.CellPlanets[0] != "" {
		t.Errorf("drawn haven's cell planets = %q", haven.CellPlanets)
	}
}

func TestPlanetEdges(t *testing.T) {
	rs := loadExample(t)
	l := rs.Layout()
	pairs := map[[2]string]bool{}
	for _, e := range l.PlanetEdges {
		a, okA := rs.Planet(e.Planets[0])
		b, okB := rs.Planet(e.Planets[1])
		if !okA || !okB || a.ID == b.ID {
			t.Fatalf("edge between %q and %q", e.Planets[0], e.Planets[1])
		}
		pairs[[2]string{a.ID, b.ID}] = true
		pairs[[2]string{b.ID, a.ID}] = true
		// The edge lies halfway between the two planets.
		for _, p := range e.Line {
			if d := math.Abs(dist(p, a.Position) - dist(p, b.Position)); d > 0.5 {
				t.Errorf("edge %s-%s: %+v is %v nearer one planet", a.ID, b.ID, p, d)
			}
		}
		if dist(e.Line[0], e.Line[1]) == 0 {
			t.Errorf("edge %s-%s has no length", a.ID, b.ID)
		}
	}
	// Neighbors within a sector, and across sectors, meet.
	for _, want := range [][2]string{{"harbor", "meridian"}, {"meridian", "ochre"}, {"tessaly", "kiln"}} {
		if !pairs[want] {
			t.Errorf("no edge between %s and %s", want[0], want[1])
		}
	}
	// Planets too far apart for their territories to meet have none.
	if pairs[[2]string{"verdance", "forge-heart"}] {
		t.Error("verdance and forge-heart share an edge")
	}

	// Hidden planets are on no edge.
	rs = withMap(t, `{}`, func(g string) string {
		return strings.Replace(g, `"mission_types": ["sever-relay", "evacuate"] }`, `"mission_types": ["sever-relay", "evacuate"], "hidden": true }`, 1)
	})
	for _, e := range rs.Layout().PlanetEdges {
		if e.Planets[0] == "tessaly" || e.Planets[1] == "tessaly" {
			t.Errorf("hidden tessaly has an edge: %+v", e)
		}
	}
}

func TestStyles(t *testing.T) {
	classic := loadExample(t).Layout()
	if classic.Style != StyleClassic || classic.TerritoryRounding != 0 || classic.TerritoryGap != 0 || classic.TerritoryOpacity != DefaultTerritoryOpacity {
		t.Errorf("default style: %s rounding %v gap %v opacity %v", classic.Style, classic.TerritoryRounding, classic.TerritoryGap, classic.TerritoryOpacity)
	}
	for name, d := range Styles {
		l := withMap(t, `{ "style": "`+name+`" }`, nil).Layout()
		if l.Style != name || l.TerritoryRounding != d.Rounding*l.TerritoryRadius || l.TerritoryGap != d.Gap*l.TerritoryRadius || l.TerritoryOpacity != d.Opacity {
			t.Errorf("%s: rounding %v gap %v opacity %v", name, l.TerritoryRounding, l.TerritoryGap, l.TerritoryOpacity)
		}
	}
	// A GM's own values win over the style's, zero included.
	l := withMap(t, `{ "style": "nebula", "territory_rounding": 0, "territory_gap": 3, "territory_opacity": 0.4 }`, nil).Layout()
	if l.TerritoryRounding != 0 || l.TerritoryGap != 3 || l.TerritoryOpacity != 0.4 {
		t.Errorf("own values: rounding %v gap %v opacity %v", l.TerritoryRounding, l.TerritoryGap, l.TerritoryOpacity)
	}
	if _, err := Load(copyExample(t, map[string]string{"galaxy.json": replaceIn(t, "galaxy.json", `"biomes": [`, `"map": { "style": "sketchy" },
  "biomes": [`)})); err == nil {
		t.Error("an unknown style loaded")
	}
}

func TestOutlines(t *testing.T) {
	for _, settings := range []string{`{}`, `{ "style": "atlas" }`, `{ "style": "tactical" }`, `{ "style": "nebula" }`} {
		t.Run(settings, func(t *testing.T) {
			rs := withMap(t, settings, nil)
			l := rs.Layout()
			for _, s := range l.Sectors {
				if len(s.Outline) == 0 {
					t.Fatalf("sector %s has no outline", s.ID)
				}
			}
			// Each planet is in its sector's outline and its own area,
			// and in no other.
			for _, p := range rs.Planets {
				for _, s := range l.Sectors {
					if in := insideRings(p.Position, s.Outline); in != (s.ID == p.Sector) {
						t.Errorf("planet %s in sector %s's outline: %v", p.ID, s.ID, in)
					}
					for _, a := range s.Areas {
						if in := insideRings(p.Position, a.Rings); in != (a.Planet == p.ID) {
							t.Errorf("planet %s in %s's area: %v", p.ID, a.Planet, in)
						}
					}
				}
			}
			// Outlines don't overlap; areas cover their sector's outline
			// and nothing outside it.
			b := l.Bounds
			for ix := 0; ix < 80; ix++ {
				for iy := 0; iy < 80; iy++ {
					p := Position{b.X + b.Width*(float64(ix)+0.37)/80, b.Y + b.Height*(float64(iy)+0.61)/80}
					n := 0
					for _, s := range l.Sectors {
						in := insideRings(p, s.Outline)
						if in {
							n++
						}
						areas, edge := 0, nearRing(p, s.Outline, l.Bounds)
						for _, a := range s.Areas {
							if insideRings(p, a.Rings) {
								areas++
							}
							edge = edge || nearRing(p, a.Rings, l.Bounds)
						}
						// Edges are traced on a grid, and a point on the
						// line between two areas may count for neither.
						if (in && areas != 1 || !in && areas != 0) && !edge {
							t.Errorf("%+v: in sector %s's outline %v, in %d of its areas", p, s.ID, in, areas)
						}
					}
					if n > 1 {
						t.Fatalf("%+v is in %d outlines", p, n)
					}
				}
			}
			// The gap keeps sectors apart where their planets' cells meet.
			if l.TerritoryGap > 0 {
				sectorOf := map[string]string{}
				for _, p := range rs.Planets {
					sectorOf[p.ID] = p.Sector
				}
				for _, e := range l.PlanetEdges {
					if sectorOf[e.Planets[0]] == sectorOf[e.Planets[1]] {
						continue
					}
					mid := Position{(e.Line[0].X + e.Line[1].X) / 2, (e.Line[0].Y + e.Line[1].Y) / 2}
					for _, s := range l.Sectors {
						if insideRings(mid, s.Outline) {
							t.Errorf("the edge between %s and %s is inside sector %s", e.Planets[0], e.Planets[1], s.ID)
						}
					}
				}
			}
		})
	}
}

// nearRing is whether p is within a grid step of a ring's edge.
func nearRing(p Position, rings [][]Position, bounds Rect) bool {
	tol := 1.5 * math.Max(bounds.Width, bounds.Height) / 600
	for _, r := range rings {
		for i, j := 0, len(r)-1; i < len(r); j, i = i, i+1 {
			if segmentDist(p, r[j], r[i]) < tol {
				return true
			}
		}
	}
	return false
}

func TestRounding(t *testing.T) {
	// The notch between two planets' circles fills in as rounding grows.
	gap := func(rounding string) bool {
		rs := withMap(t, `{ "territory_rounding": `+rounding+` }`, nil)
		l := rs.Layout()
		verdance, _ := rs.Planet("verdance")
		ochre, _ := rs.Planet("ochre")
		dustway := sectorLayout(t, l, "dustway")
		// Step out from the middle of the pair, across the line joining
		// them, to where the two circles pinch together.
		mid := Position{(verdance.Position.X + ochre.Position.X) / 2, (verdance.Position.Y + ochre.Position.Y) / 2}
		dx, dy := ochre.Position.X-verdance.Position.X, ochre.Position.Y-verdance.Position.Y
		n := math.Hypot(dx, dy)
		half := n / 2
		out := math.Sqrt(l.TerritoryRadius*l.TerritoryRadius - half*half)
		// Just past where the circles cross, on the side away from the
		// sector's other planets.
		pinch := Position{mid.X + dy/n*(out+1), mid.Y - dx/n*(out+1)}
		return insideRings(pinch, dustway.Outline)
	}
	if gap("0") {
		t.Error("with no rounding, the notch between verdance and ochre is filled")
	}
	if !gap("15") {
		t.Error("with rounding, the notch between verdance and ochre isn't filled")
	}

	// Hand-drawn territories get rounded corners, and are still split
	// between their planets.
	rs := withMap(t, `{ "style": "atlas", "territory_rounding": 20 }`, func(g string) string {
		return strings.Replace(g, `{ "id": "haven", "name": "Haven Reach" }`,
			`{ "id": "haven", "name": "Haven Reach", "border": [{ "x": -90, "y": -30 }, { "x": 90, "y": -30 }, { "x": 90, "y": 80 }, { "x": -90, "y": 80 }] }`, 1)
	})
	haven := sectorLayout(t, rs.Layout(), "haven")
	if insideRings(Position{-88, -28}, haven.Outline) {
		t.Error("the drawn territory's corner isn't rounded")
	}
	if !insideRings(Position{0, 0}, haven.Outline) || len(haven.Areas) != 3 {
		t.Errorf("drawn haven: %d areas", len(haven.Areas))
	}
}

func TestLabelsFitTheMap(t *testing.T) {
	for name, st := range Styles {
		rs := withMap(t, `{ "style": "`+name+`" }`, nil)
		l := rs.Layout()
		unit := unitFrac * math.Max(l.Bounds.Width, l.Bounds.Height)
		for i, s := range l.Sectors {
			half := float64(len([]rune(rs.Sectors[i].Name))) * st.LabelCharEm * st.LabelFont * unit / 2
			if s.Label.X-half < l.Bounds.X || s.Label.X+half > l.Bounds.X+l.Bounds.Width {
				t.Errorf("%s: sector %s's name at %+v runs off the map %+v", name, s.ID, s.Label, l.Bounds)
			}
		}
	}
}
