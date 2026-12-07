package ruleset

import (
	"math"
	"strings"
	"testing"
)

// A minimal PNG signature followed by junk is enough: the server only
// checks the type, the browser does the rest.
var pngData = "\x89PNG\r\n\x1a\nnot really pixels"

func sectorLayout(t *testing.T, l *Layout, id string) SectorLayout {
	t.Helper()
	for _, s := range l.Sectors {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("no layout for sector %q", id)
	return SectorLayout{}
}

func TestLayoutDefaults(t *testing.T) {
	rs := loadExample(t)
	l := rs.Layout()
	if l != rs.Layout() {
		t.Error("layout should be computed once")
	}
	if l.PlanetScale != 1 || l.MaxZoom != DefaultMaxZoom || l.View.Zoom != 1 || l.Background.Color != DefaultBackground || l.GridSpacing != 0 {
		t.Errorf("defaults = %+v", l)
	}
	if !l.Layers.Sectors || !l.Layers.SectorLabels || !l.Layers.SupplyLines || !l.Layers.PlanetLabels || !l.Layers.Liberation || l.Layers.Grid {
		t.Errorf("layers = %+v", l.Layers)
	}
	if l.TerritoryRadius <= 0 {
		t.Fatalf("radius = %v", l.TerritoryRadius)
	}
	b := l.Bounds
	for _, p := range rs.Planets {
		if p.Position.X-l.TerritoryRadius < b.X || p.Position.X+l.TerritoryRadius > b.X+b.Width ||
			p.Position.Y-l.TerritoryRadius < b.Y || p.Position.Y+l.TerritoryRadius > b.Y+b.Height {
			t.Errorf("planet %s's territory isn't inside the bounds %+v", p.ID, b)
		}
	}
	if c := l.View.Center; c.X != b.X+b.Width/2 || c.Y != b.Y+b.Height/2 {
		t.Errorf("view centre = %+v", c)
	}
}

func TestTerritories(t *testing.T) {
	rs := loadExample(t)
	l := rs.Layout()
	perSector := map[string]int{}
	for _, p := range rs.Planets {
		perSector[p.Sector]++
	}
	for i, s := range l.Sectors {
		if len(s.Cells) != perSector[s.ID] {
			t.Errorf("sector %s has %d cells, want one per planet (%d)", s.ID, len(s.Cells), perSector[s.ID])
		}
		if len(s.Borders) == 0 {
			t.Errorf("sector %s has no borders", s.ID)
		}
		if s.Color != SectorPalette[i] {
			t.Errorf("sector %s colour = %s", s.ID, s.Color)
		}
		if !insideAny(s.Label, s.Cells) {
			t.Errorf("sector %s's label %+v is outside its territory", s.ID, s.Label)
		}
	}
	// Each planet is in its own sector's territory and no other.
	for _, p := range rs.Planets {
		for _, s := range l.Sectors {
			if in := insideAny(p.Position, s.Cells); in != (s.ID == p.Sector) {
				t.Errorf("planet %s in sector %s's territory: %v", p.ID, s.ID, in)
			}
		}
	}
	// Territories don't overlap, and none reaches further than the radius.
	b := l.Bounds
	for ix := 0; ix < 60; ix++ {
		for iy := 0; iy < 60; iy++ {
			p := Position{b.X + b.Width*(float64(ix)+0.37)/60, b.Y + b.Height*(float64(iy)+0.61)/60}
			n := 0
			for _, s := range l.Sectors {
				if insideAny(p, s.Cells) {
					n++
				}
			}
			if n > 1 {
				t.Fatalf("%+v is in %d territories", p, n)
			}
			if n == 1 {
				near := math.Inf(1)
				for _, pl := range rs.Planets {
					near = math.Min(near, dist(p, pl.Position))
				}
				if near > l.TerritoryRadius*1.01 {
					t.Fatalf("%+v is %v from the nearest planet, beyond the radius %v", p, near, l.TerritoryRadius)
				}
			}
		}
	}
}

func TestMapSettings(t *testing.T) {
	galaxy := replaceIn(t, "galaxy.json", `"biomes": [`, `"map": {
    "bounds": { "x": -300, "y": -100, "width": 500, "height": 400 },
    "background": { "color": "#101820", "image": "map/stars.png", "image_opacity": 0.5 },
    "grid": { "spacing": 40 },
    "planet_scale": 1.5,
    "territory_radius": 45,
    "layers": { "supply_lines": false },
    "view": { "center": { "x": 0, "y": 50 }, "zoom": 9 },
    "max_zoom": 4
  },
  "biomes": [`)
	galaxy = strings.Replace(galaxy, `{ "id": "haven", "name": "Haven Reach" }`,
		`{ "id": "haven", "name": "Haven Reach", "color": "#336699", "label_position": { "x": 5, "y": -20 }, "border": [{ "x": -90, "y": -30 }, { "x": 90, "y": -30 }, { "x": 90, "y": 80 }, { "x": -90, "y": 80 }] }`, 1)
	galaxy = strings.Replace(galaxy, `"mission_types": ["sever-relay", "evacuate"] }`, `"mission_types": ["sever-relay", "evacuate"], "hidden": true, "size": 2 }`, 1)
	rs, err := Load(copyExample(t, map[string]string{"galaxy.json": galaxy, "map/stars.png": pngData}))
	if err != nil {
		t.Fatal(err)
	}
	l := rs.Layout()
	if l.Bounds != (Rect{X: -300, Y: -100, Width: 500, Height: 400}) || l.GridSpacing != 40 || !l.Layers.Grid || l.Layers.SupplyLines {
		t.Errorf("layout = %+v", l)
	}
	if l.Background != (LayoutBackground{Color: "#101820", Image: "map/stars.png", ImageOpacity: 0.5}) || l.PlanetScale != 1.5 || l.TerritoryRadius != 45 {
		t.Errorf("layout = %+v", l)
	}
	if l.View.Zoom != 4 || l.MaxZoom != 4 {
		t.Errorf("zoom %v should be capped at max_zoom %v", l.View.Zoom, l.MaxZoom)
	}
	haven := sectorLayout(t, l, "haven")
	if !haven.Drawn || len(haven.Cells) != 1 || len(haven.Borders) != 4 || haven.Color != "#336699" || haven.Label != (Position{5, -20}) {
		t.Errorf("haven = %+v", haven)
	}
	tessaly, _ := rs.Planet("tessaly")
	if !tessaly.Hidden || tessaly.Size != 2 {
		t.Errorf("tessaly = %+v", tessaly)
	}
}

func TestHiddenPlanetsHaveNoTerritory(t *testing.T) {
	galaxy := replaceIn(t, "galaxy.json", `"mission_types": ["sever-relay", "evacuate"] }`, `"mission_types": ["sever-relay", "evacuate"], "hidden": true }`)
	rs, err := Load(copyExample(t, map[string]string{"galaxy.json": galaxy}))
	if err != nil {
		t.Fatal(err)
	}
	haven := sectorLayout(t, rs.Layout(), "haven")
	if len(haven.Cells) != 2 {
		t.Errorf("haven has %d cells; the hidden planet's should be left out", len(haven.Cells))
	}
}

func TestImages(t *testing.T) {
	withImage := func(image string) string {
		return replaceIn(t, "galaxy.json", `"biomes": [`, `"map": { "background": { "image": "`+image+`" } },
  "biomes": [`)
	}
	if _, err := Load(copyExample(t, map[string]string{"map/bg.png": pngData, "galaxy.json": withImage("map/bg.png")})); err != nil {
		t.Fatalf("valid image refused: %v", err)
	}
	for name, files := range map[string]map[string]string{
		"fake png":      {"map/bg.png": "<html>hi</html>", "galaxy.json": withImage("map/bg.png")},
		"fake webp":     {"art.webp": "RIFF0000WAVE"},
		"missing image": {"galaxy.json": withImage("map/none.png")},
		"not an image":  {"galaxy.json": withImage("README.md")},
		"svg":           {"map/bg.svg": "<svg/>"},
	} {
		if _, err := Load(copyExample(t, files)); err == nil {
			t.Errorf("%s: loaded", name)
		}
	}
}

func TestEditMap(t *testing.T) {
	rs := loadExample(t)
	doc, err := rs.Edit()
	if err != nil {
		t.Fatal(err)
	}
	half := 0.5
	doc.SetFile("map/background.png", []byte(pngData))
	doc.SetMap(MapSettings{PlanetScale: 2, Background: &MapBackground{Image: "map/background.png", ImageOpacity: &half}})
	doc.PutSector(Sector{ID: "haven", Name: "Haven Reach", Color: "#112233", LabelPosition: &Position{1, 2},
		Border: []Position{{0, 0}, {10, 0}, {10, 10}}})
	doc.PutBiome(Biome{ID: "ice", Name: "Ice", Color: "#aaccff"})
	p, _ := rs.Planet("tessaly")
	def := PlanetDef{Planet: *p}
	def.Size, def.Hidden = 0.5, true
	if _, err := doc.PutPlanet(def); err != nil {
		t.Fatal(err)
	}
	out, err := doc.Build()
	if err != nil {
		t.Fatal(err)
	}
	if out.Map.PlanetScale != 2 || out.BackgroundImage() != "map/background.png" || string(out.Files["map/background.png"]) != pngData {
		t.Errorf("map = %+v", out.Map)
	}
	if s := out.Sectors[0]; s.Color != "#112233" || *s.LabelPosition != (Position{1, 2}) || len(s.Border) != 3 {
		t.Errorf("sector = %+v", s)
	}
	if out.Biomes[2].Color != "#aaccff" {
		t.Errorf("biome = %+v", out.Biomes[2])
	}
	if tp, _ := out.Planet("tessaly"); tp.Size != 0.5 || !tp.Hidden {
		t.Errorf("planet = %+v", tp)
	}
	m, err := doc.Map()
	if err != nil || m.PlanetScale != 2 {
		t.Errorf("Map() = %+v, %v", m, err)
	}

	// Taking everything away again leaves no trace in galaxy.json.
	doc.SetMap(MapSettings{})
	doc.RemoveFile("map/background.png")
	doc.PutSector(Sector{ID: "haven", Name: "Haven Reach"})
	out, err = doc.Build()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out.Files["galaxy.json"]), `"map"`) || out.Files["map/background.png"] != nil || out.Sectors[0].Border != nil {
		t.Errorf("galaxy.json still has map settings:\n%s", out.Files["galaxy.json"])
	}
}
