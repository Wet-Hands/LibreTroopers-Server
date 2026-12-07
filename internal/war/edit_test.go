package war

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/wet-hands/libretroopers-server/internal/ruleset"
	"github.com/wet-hands/libretroopers-server/internal/rulesetstore"
)

// editableGalaxy starts a galaxy on the example ruleset with edits saved
// under dataDir.
func editableGalaxy(t *testing.T, dataDir string) *Service {
	t.Helper()
	files, active, warnings, err := rulesetstore.Open(dataDir, exampleDir)
	if err != nil || len(warnings) > 0 {
		t.Fatal(err, warnings)
	}
	svc := New(newStore(t), active)
	svc.UseRulesetStore(files)
	if _, err := svc.LoadRuleset(context.Background()); err != nil {
		t.Fatal(err)
	}
	return svc
}

func addPlanet(id string) func(*ruleset.Doc) error {
	return func(d *ruleset.Doc) error {
		_, err := d.PutPlanet(ruleset.PlanetDef{
			Planet: ruleset.Planet{ID: id, Name: "New " + id, Sector: "haven", Biome: "ice", Owner: "brood", MissionTypes: []string{}},
			Links:  []string{"harbor"},
		})
		return err
	}
}

func TestEditRulesetAddsPlanetAndSavesIt(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	svc := editableGalaxy(t, dataDir)

	rs, res, err := svc.EditRuleset(ctx, "gm1", "ruleset.planet.put", map[string]any{"planet": "frost"}, addPlanet("frost"))
	if err != nil {
		t.Fatal(err)
	}
	if rs.Info.Version != "0.1.0-gm.1" || svc.Ruleset() != rs || res.Retired != 0 {
		t.Fatalf("version %s, swapped %v, %+v", rs.Info.Version, svc.Ruleset() == rs, res)
	}
	p, err := svc.store.GetPlanet(ctx, "frost")
	if err != nil || p.OwnerFaction != "brood" || p.Liberation != 0 {
		t.Fatalf("planet %+v, %v", p, err)
	}
	snap, err := svc.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	linked := false
	for _, l := range snap.SupplyLines {
		linked = linked || (l.PlanetA == "frost" || l.PlanetB == "frost")
	}
	if !linked {
		t.Fatal("frost has no supply line")
	}
	if src, _ := svc.RulesetSource(); !src.Edited || src.Base.Version != "0.1.0" {
		t.Fatalf("source = %+v", src)
	}

	// A restart plays the edited copy.
	_, active, _, err := rulesetstore.Open(dataDir, exampleDir)
	if err != nil {
		t.Fatal(err)
	}
	if active.SHA256 != rs.SHA256 {
		t.Fatal("restart doesn't load the edited ruleset")
	}

	// The next edit gets the next version.
	rs2, _, err := svc.EditRuleset(ctx, "gm1", "ruleset.planet.delete", nil, func(d *ruleset.Doc) error { return d.DeletePlanet("frost") })
	if err != nil {
		t.Fatal(err)
	}
	if rs2.Info.Version != "0.1.0-gm.2" {
		t.Fatalf("version %s", rs2.Info.Version)
	}
	if _, err := svc.store.GetPlanet(ctx, "frost"); err == nil {
		t.Fatal("deleted planet is still active")
	}

	entries, err := svc.store.ListAudit(ctx, 5)
	if err != nil {
		t.Fatal(err)
	}
	if entries[0].Action != "ruleset.planet.delete" || entries[0].Actor != "gm1" {
		t.Fatalf("audit = %+v", entries[0])
	}
}

func TestEditRulesetRejectsBrokenEdit(t *testing.T) {
	ctx := context.Background()
	svc := editableGalaxy(t, t.TempDir())
	before := svc.Ruleset()
	_, _, err := svc.EditRuleset(ctx, "gm1", "ruleset.planet.put", nil, func(d *ruleset.Doc) error {
		_, err := d.PutPlanet(ruleset.PlanetDef{Planet: ruleset.Planet{ID: "x", Name: "X", Sector: "nowhere", Biome: "ice", Owner: "brood"}})
		return err
	})
	var invalid *InvalidEditError
	if !errors.As(err, &invalid) {
		t.Fatalf("err = %v", err)
	}
	if svc.Ruleset() != before {
		t.Fatal("a rejected edit replaced the ruleset")
	}
	state, err := svc.store.GetWarState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if state.RulesetEditSeq != 0 {
		t.Fatal("a rejected edit used up a version number")
	}
}

func TestResetRuleset(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	svc := editableGalaxy(t, dataDir)
	if _, _, err := svc.EditRuleset(ctx, "gm1", "ruleset.planet.put", nil, addPlanet("frost")); err != nil {
		t.Fatal(err)
	}
	rs, res, err := svc.ResetRuleset(ctx, "gm1")
	if err != nil {
		t.Fatal(err)
	}
	if rs.Info.Version != "0.1.0" || res.Retired != 1 {
		t.Fatalf("version %s, %+v", rs.Info.Version, res)
	}
	if _, err := os.Stat(filepath.Join(dataDir, rulesetstore.DirName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("edited copy still on disk: %v", err)
	}
	// Versions never repeat, even after a reset.
	rs, _, err = svc.EditRuleset(ctx, "gm1", "ruleset.planet.put", nil, addPlanet("frost"))
	if err != nil {
		t.Fatal(err)
	}
	if rs.Info.Version != "0.1.0-gm.2" {
		t.Fatalf("version after reset = %s", rs.Info.Version)
	}
}

func TestEditRulesetNeedsAStore(t *testing.T) {
	svc := New(newStore(t), loadExample(t))
	if _, _, err := svc.EditRuleset(context.Background(), "gm", "x", nil, addPlanet("p")); !errors.Is(err, ErrNotEditable) {
		t.Fatalf("err = %v", err)
	}
}
