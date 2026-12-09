package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/wet-hands/libretroopers-server/internal/config"
	"github.com/wet-hands/libretroopers-server/internal/ruleset"
)

const testPNG = "\x89PNG\r\n\x1a\nnot really pixels"

// upload sends an image to the background endpoint.
func (ts *testServer) upload(t *testing.T, token string, data []byte, out any) int {
	t.Helper()
	req, err := http.NewRequest("PUT", ts.URL+"/api/v1/admin/galaxy/map/background", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "image/png")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if out != nil && resp.StatusCode == http.StatusOK {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatal(err)
		}
	}
	return resp.StatusCode
}

func TestWarMap(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	var m MapLayout
	resp := ts.call(t, "GET", "/api/v1/war/map", "", nil, &m)
	if resp.StatusCode != http.StatusOK || len(m.Sectors) != 3 || m.RulesetVersion != "0.1.0" || m.Background.ImageUrl != nil {
		t.Fatalf("map: %d %+v", resp.StatusCode, m)
	}
	for _, s := range m.Sectors {
		if len(s.Cells) == 0 || len(s.Borders) == 0 || s.Drawn {
			t.Errorf("sector %s = %d cells, %d borders", s.Id, len(s.Cells), len(s.Borders))
		}
		if len(s.CellPlanets) != len(s.Cells) || len(s.Outline) == 0 || len(s.Areas) != len(s.Cells) {
			t.Errorf("sector %s = %d cell planets, %d outline rings, %d areas", s.Id, len(s.CellPlanets), len(s.Outline), len(s.Areas))
		}
		for _, a := range s.Areas {
			if a.Planet == "" || len(a.Rings) == 0 {
				t.Errorf("sector %s's area = %+v", s.Id, a)
			}
		}
	}
	if !m.Layers.Sectors || m.View.Zoom != 1 || m.MaxZoom != ruleset.DefaultMaxZoom {
		t.Errorf("map = %+v", m)
	}
	if m.Style != Classic || m.TerritoryRounding != 0 || m.TerritoryGap != 0 || m.TerritoryOpacity != ruleset.DefaultTerritoryOpacity {
		t.Errorf("style = %s, rounding %v, gap %v, opacity %v", m.Style, m.TerritoryRounding, m.TerritoryGap, m.TerritoryOpacity)
	}
	if len(m.PlanetEdges) == 0 {
		t.Error("no planet edges")
	}
	for _, e := range m.PlanetEdges {
		if len(e.Planets) != 2 || len(e.Line) != 4 {
			t.Errorf("planet edge = %+v", e)
		}
	}

	// The ETag is the body's hash, so a browser can't keep a map from an
	// older server version that sent another shape for the same ruleset.
	raw, body := ts.get(t, "/api/v1/war/map")
	sum := sha256.Sum256([]byte(body))
	if raw.Header.Get("ETag") != `"map-`+hex.EncodeToString(sum[:12])+`"` {
		t.Errorf("ETag %s isn't the body's hash", raw.Header.Get("ETag"))
	}

	// The same ruleset gives the same map, so clients can revalidate cheaply.
	req, _ := http.NewRequest("GET", ts.URL+"/api/v1/war/map", nil)
	req.Header.Set("If-None-Match", resp.Header.Get("ETag"))
	again, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = again.Body.Close()
	if again.StatusCode != http.StatusNotModified {
		t.Errorf("revalidate: %d", again.StatusCode)
	}

	if r := ts.call(t, "GET", "/api/v1/war/map/background", "", nil, nil); r.StatusCode != http.StatusNotFound {
		t.Errorf("background without one: %d", r.StatusCode)
	}
}

func TestAdminMap(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	gm := ts.consoleToken(t)

	// Settings.
	scale, radius, maxZoom := 1.5, 40.0, 4.0
	off := false
	settings := MapSettings{
		PlanetScale:     &scale,
		TerritoryRadius: &radius,
		MaxZoom:         &maxZoom,
		Grid:            &MapGrid{Spacing: 25},
		Layers:          &MapLayerSettings{SupplyLines: &off},
		View:            &MapStartView{Center: Position{X: 0, Y: 60}, Zoom: 2},
	}
	var g AdminGalaxy
	if resp := ts.call(t, "PUT", "/api/v1/admin/galaxy/map", gm, settings, &g); resp.StatusCode != http.StatusOK {
		t.Fatalf("put map: %d", resp.StatusCode)
	}
	if g.Map.PlanetScale == nil || *g.Map.PlanetScale != 1.5 || g.Map.Grid == nil || g.Map.Grid.Spacing != 25 {
		t.Errorf("map settings = %+v", g.Map)
	}
	var m MapLayout
	ts.call(t, "GET", "/api/v1/war/map", "", nil, &m)
	if m.PlanetScale != 1.5 || m.TerritoryRadius != 40 || m.GridSpacing != 25 || !m.Layers.Grid || m.Layers.SupplyLines || m.View.Zoom != 2 || m.MaxZoom != 4 {
		t.Errorf("map = %+v", m)
	}
	bad := 9.0
	if resp := ts.call(t, "PUT", "/api/v1/admin/galaxy/map", gm, MapSettings{PlanetScale: &bad}, nil); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("planet_scale 9: %d", resp.StatusCode)
	}

	// A style, with the GM's own gap.
	style, gap := Atlas, 3.0
	if resp := ts.call(t, "PUT", "/api/v1/admin/galaxy/map", gm, MapSettings{Style: &style, TerritoryGap: &gap}, &g); resp.StatusCode != http.StatusOK {
		t.Fatalf("put style: %d", resp.StatusCode)
	}
	if g.Map.Style == nil || *g.Map.Style != Atlas || g.Map.TerritoryRounding != nil || g.Map.TerritoryGap == nil || *g.Map.TerritoryGap != 3 {
		t.Errorf("map settings = %+v", g.Map)
	}
	ts.call(t, "GET", "/api/v1/war/map", "", nil, &m)
	atlas := ruleset.Styles[ruleset.StyleAtlas]
	if m.Style != Atlas || m.TerritoryGap != 3 || m.TerritoryRounding != atlas.Rounding*m.TerritoryRadius || m.TerritoryOpacity != atlas.Opacity {
		t.Errorf("style = %s, rounding %v, gap %v, opacity %v", m.Style, m.TerritoryRounding, m.TerritoryGap, m.TerritoryOpacity)
	}
	sketchy := MapStyle("sketchy")
	if resp := ts.call(t, "PUT", "/api/v1/admin/galaxy/map", gm, MapSettings{Style: &sketchy}, nil); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("unknown style: %d", resp.StatusCode)
	}
	negative := -1.0
	if resp := ts.call(t, "PUT", "/api/v1/admin/galaxy/map", gm, MapSettings{TerritoryRounding: &negative}, nil); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("negative rounding: %d", resp.StatusCode)
	}

	// Background image.
	if code := ts.upload(t, gm, []byte("<svg onload=alert(1)>"), nil); code != http.StatusBadRequest {
		t.Errorf("svg upload: %d", code)
	}
	if code := ts.upload(t, gm, append([]byte(testPNG), bytes.Repeat([]byte{0}, ruleset.MaxFileBytes)...), nil); code != http.StatusRequestEntityTooLarge {
		t.Errorf("huge upload: %d", code)
	}
	if code := ts.upload(t, gm, []byte(testPNG), &g); code != http.StatusOK || g.Map.Background == nil || deref(g.Map.Background.Image) != "map/background.png" {
		t.Fatalf("upload: %d %+v", code, g.Map.Background)
	}
	ts.call(t, "GET", "/api/v1/war/map", "", nil, &m)
	if m.Background.ImageUrl == nil {
		t.Fatal("no image url after upload")
	}
	img, err := http.Get(ts.URL + *m.Background.ImageUrl)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(img.Body)
	_ = img.Body.Close()
	if img.StatusCode != http.StatusOK || string(body) != testPNG || img.Header.Get("Content-Type") != "image/png" || img.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("background: %d %q %v", img.StatusCode, body, img.Header)
	}
	// Changing other settings keeps the image.
	ts.call(t, "PUT", "/api/v1/admin/galaxy/map", gm, MapSettings{}, &g)
	if g.Map.Background == nil || deref(g.Map.Background.Image) != "map/background.png" {
		t.Errorf("image lost when settings changed: %+v", g.Map)
	}
	var after AdminGalaxy
	if resp := ts.call(t, "DELETE", "/api/v1/admin/galaxy/map/background", gm, nil, &after); resp.StatusCode != http.StatusOK || after.Map.Background != nil {
		t.Errorf("delete background: %d %+v", resp.StatusCode, after.Map.Background)
	}
	if rs := ts.war.Ruleset(); rs.Files["map/background.png"] != nil {
		t.Error("the image file is still in the ruleset")
	}
}

func TestAdminSectorShapesAndHiddenPlanets(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	gm := ts.consoleToken(t)

	border := []Position{{X: -90, Y: -30}, {X: 90, Y: -30}, {X: 90, Y: 80}, {X: -90, Y: 80}}
	var g AdminGalaxy
	def := SectorDefinition{Name: "Haven Reach", LabelPosition: &Position{X: 1, Y: 2}, Border: &border}
	if resp := ts.call(t, "PUT", "/api/v1/admin/galaxy/sectors/haven", gm, def, &g); resp.StatusCode != http.StatusOK {
		t.Fatalf("put sector: %d", resp.StatusCode)
	}
	if s := g.Sectors[0]; s.Border == nil || len(*s.Border) != 4 || *s.LabelPosition != (Position{X: 1, Y: 2}) {
		t.Errorf("sector = %+v", s)
	}
	short := border[:2]
	if resp := ts.call(t, "PUT", "/api/v1/admin/galaxy/sectors/haven", gm, SectorDefinition{Name: "Haven", Border: &short}, nil); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("two-corner border: %d", resp.StatusCode)
	}
	biomeColor := "#aaccff"
	if resp := ts.call(t, "PUT", "/api/v1/admin/galaxy/biomes/ice", gm, BiomeDefinition{Name: "Ice", Color: &biomeColor}, &g); resp.StatusCode != http.StatusOK || deref(g.Biomes[2].Color) != biomeColor {
		t.Errorf("put biome: %d %+v", resp.StatusCode, g.Biomes[2])
	}

	// Hide tessaly and make it bigger.
	var tessaly AdminPlanet
	for _, p := range g.Planets {
		if p.Id == "tessaly" {
			tessaly = p
		}
	}
	hidden, size := true, 2.0
	links := []string{"harbor", "anvil", "kiln"}
	pd := PlanetDefinition{Name: tessaly.Name, Sector: tessaly.Sector, Biome: tessaly.Biome, Position: tessaly.Position, Owner: tessaly.StartOwner,
		MissionTypes: &tessaly.MissionTypes, Links: &links, Hidden: &hidden, Size: &size}
	if resp := ts.call(t, "PUT", "/api/v1/admin/galaxy/planets/tessaly", gm, pd, &g); resp.StatusCode != http.StatusOK {
		t.Fatalf("put planet: %d", resp.StatusCode)
	}
	var ws WarState
	ts.call(t, "GET", "/api/v1/war", "", nil, &ws)
	for _, p := range ws.Planets {
		if p.Id == "tessaly" {
			t.Error("hidden planet in the war state")
		}
	}
	for _, l := range ws.SupplyLines {
		if l[0] == "tessaly" || l[1] == "tessaly" {
			t.Errorf("supply line to a hidden planet: %v", l)
		}
	}
	if deref(ws.Biomes[2].Color) != biomeColor {
		t.Errorf("biome color missing from the war state: %+v", ws.Biomes[2])
	}
	if r := ts.call(t, "GET", "/api/v1/war/history?planet=tessaly", "", nil, nil); r.StatusCode != http.StatusNotFound {
		t.Errorf("hidden planet's history: %d", r.StatusCode)
	}
	var m MapLayout
	ts.call(t, "GET", "/api/v1/war/map", "", nil, &m)
	if h := m.Sectors[0]; !h.Drawn || len(h.Cells) != 1 {
		t.Errorf("haven territory = %+v", h)
	}
	// Admins still see it.
	for _, p := range g.Planets {
		if p.Id == "tessaly" && (p.Hidden == nil || !*p.Hidden || p.Size == nil || *p.Size != 2) {
			t.Errorf("admin tessaly = %+v", p)
		}
	}
	if !strings.Contains(string(ts.war.Ruleset().Files["galaxy.json"]), `"hidden": true`) {
		t.Error("galaxy.json doesn't record the hidden planet")
	}
}
