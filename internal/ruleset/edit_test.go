package ruleset

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func loadExample(t *testing.T) *Ruleset {
	t.Helper()
	rs, err := Load("../../rulesets/example")
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

func TestEditWithoutChangesKeepsContent(t *testing.T) {
	rs := loadExample(t)
	doc, err := rs.Edit()
	if err != nil {
		t.Fatal(err)
	}
	again, err := doc.Build()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(again.Planets, rs.Planets) || !reflect.DeepEqual(again.SupplyLines, rs.SupplyLines) ||
		!reflect.DeepEqual(again.Sectors, rs.Sectors) || !reflect.DeepEqual(again.Biomes, rs.Biomes) || !reflect.DeepEqual(again.Info, rs.Info) {
		t.Fatal("rebuilding without edits changed the ruleset")
	}
	for name, data := range rs.Files {
		if name != "galaxy.json" && name != "ruleset.json" && string(again.Files[name]) != string(data) {
			t.Errorf("%s changed", name)
		}
	}
}

func TestPutPlanetCreatesAndLinks(t *testing.T) {
	rs := loadExample(t)
	doc, _ := rs.Edit()
	lib := 40.0
	created, err := doc.PutPlanet(PlanetDef{
		Planet: Planet{ID: "newhope", Name: "New Hope", Sector: "haven", Biome: "ice", Position: Position{X: 10, Y: -20},
			Owner: "brood", Liberation: &lib, Resistance: 1, MissionTypes: []string{"evacuate"}},
		Links: []string{"harbor", "tessaly", "harbor"},
	})
	if err != nil || !created {
		t.Fatal(created, err)
	}
	doc.SetVersion("0.1.0-gm.1")
	out, err := doc.Build()
	if err != nil {
		t.Fatal(err)
	}
	p, ok := out.Planet("newhope")
	if !ok || p.Name != "New Hope" || *p.Liberation != 40 || p.Position.Y != -20 {
		t.Fatalf("planet = %+v", p)
	}
	if out.Info.Version != "0.1.0-gm.1" || out.SHA256 == rs.SHA256 {
		t.Fatalf("version %s, sha unchanged: %v", out.Info.Version, out.SHA256 == rs.SHA256)
	}
	links := 0
	for _, l := range out.SupplyLines {
		if l[0] == "newhope" || l[1] == "newhope" {
			links++
		}
	}
	if links != 2 {
		t.Fatalf("newhope has %d supply lines, want 2", links)
	}
}

func TestPutPlanetKeepsUnknownFields(t *testing.T) {
	rs := loadExample(t)
	files := map[string][]byte{}
	for k, v := range rs.Files {
		files[k] = v
	}
	files["galaxy.json"] = []byte(strings.Replace(string(files["galaxy.json"]),
		`{ "id": "harbor",`, `{ "client": { "model": "harbor.glb" }, "id": "harbor",`, 1))
	withClient, err := Parse(files)
	if err != nil {
		t.Fatal(err)
	}
	doc, _ := withClient.Edit()
	harbor, _ := withClient.Planet("harbor")
	def := PlanetDef{Planet: *harbor}
	def.Name = "Harbor Prime"
	if created, err := doc.PutPlanet(def); err != nil || created {
		t.Fatal(created, err)
	}
	out, err := doc.Build()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out.Files["galaxy.json"]), `"client": {"model": "harbor.glb"}`) {
		t.Fatalf("client field lost:\n%s", out.Files["galaxy.json"])
	}
	if p, _ := out.Planet("harbor"); p.Name != "Harbor Prime" {
		t.Fatalf("name = %q", p.Name)
	}
	if !reflect.DeepEqual(out.SupplyLines, rs.SupplyLines) {
		t.Fatal("nil Links changed supply lines")
	}
}

func TestDeletePlanetRemovesSupplyLines(t *testing.T) {
	rs := loadExample(t)
	doc, _ := rs.Edit()
	if err := doc.DeletePlanet("harbor"); err != nil {
		t.Fatal(err)
	}
	if err := doc.DeletePlanet("nowhere"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	out, err := doc.Build()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := out.Planet("harbor"); ok {
		t.Fatal("harbor still there")
	}
	for _, l := range out.SupplyLines {
		if l[0] == "harbor" || l[1] == "harbor" {
			t.Fatalf("supply line %v survived", l)
		}
	}
}

func TestSectorsAndBiomes(t *testing.T) {
	rs := loadExample(t)
	doc, _ := rs.Edit()
	var inUse *InUseError
	if err := doc.DeleteSector("haven"); !errors.As(err, &inUse) || len(inUse.UsedBy) == 0 {
		t.Fatalf("err = %v", err)
	}
	if !doc.PutSector(Sector{ID: "rim", Name: "The Rim"}) {
		t.Fatal("rim should be new")
	}
	if doc.PutBiome(Biome{ID: "ice", Name: "Glacial"}) {
		t.Fatal("ice should exist")
	}
	if err := doc.DeleteBiome("ice"); !errors.As(err, &inUse) {
		t.Fatalf("err = %v", err)
	}
	out, err := doc.Build()
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Sectors) != len(rs.Sectors)+1 || out.Biomes[2].Name != "Glacial" {
		t.Fatalf("sectors %v biomes %v", out.Sectors, out.Biomes)
	}
	if err := doc.DeleteSector("rim"); err != nil {
		t.Fatal(err)
	}
}

func TestBuildRejectsBrokenEdits(t *testing.T) {
	rs := loadExample(t)
	doc, _ := rs.Edit()
	_, _ = doc.PutPlanet(PlanetDef{Planet: Planet{ID: "bad", Name: "Bad", Sector: "nowhere", Biome: "ice", Owner: "brood"}, Links: []string{"ghost"}})
	_, err := doc.Build()
	if err == nil {
		t.Fatal("broken edit built")
	}
	for _, want := range []string{`unknown sector "nowhere"`, `unknown planet "ghost"`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
}

func TestFactions(t *testing.T) {
	rs := loadExample(t)
	doc, _ := rs.Edit()

	// Unchanged factions keep factions.json byte for byte.
	out, err := doc.Build()
	if err != nil {
		t.Fatal(err)
	}
	if string(out.Files["factions.json"]) != string(rs.Files["factions.json"]) {
		t.Error("factions.json changed without a faction edit")
	}

	if doc.PutFaction(Faction{ID: "brood", Name: "The Swarm", Kind: KindEnemy, Aggression: 0.8, Color: "#aa5500"}) {
		t.Error("brood should exist")
	}
	if !doc.PutFaction(Faction{ID: "pirates", Name: "Void Pirates", Kind: KindEnemy, Description: "Raiders."}) {
		t.Error("pirates should be new")
	}
	out, err = doc.Build()
	if err != nil {
		t.Fatal(err)
	}
	brood, _ := out.Faction("brood")
	pirates, _ := out.Faction("pirates")
	if brood.Name != "The Swarm" || brood.Aggression != 0.8 || brood.Color != "#aa5500" || brood.Description != "" || pirates.Description != "Raiders." {
		t.Errorf("brood %+v, pirates %+v", brood, pirates)
	}

	var inUse *InUseError
	if err := doc.DeleteFaction("brood"); !errors.As(err, &inUse) || !strings.Contains(err.Error(), "planet ochre") || !strings.Contains(err.Error(), "mission type clear-nests") {
		t.Errorf("deleting brood: %v", err)
	}
	if err := doc.DeleteFaction("pirates"); err != nil {
		t.Fatal(err)
	}
	if err := doc.DeleteFaction("pirates"); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleting twice: %v", err)
	}

	// The ruleset still needs exactly one player faction.
	doc.PutFaction(Faction{ID: "coalition", Name: "Coalition", Kind: KindEnemy})
	if _, err := doc.Build(); err == nil || !strings.Contains(err.Error(), "exactly one faction") {
		t.Errorf("no player faction: %v", err)
	}
}
