package war

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/config"
	"github.com/wet-hands/libretroopers-server/internal/ruleset"
	"github.com/wet-hands/libretroopers-server/internal/store"
)

const exampleDir = "../../rulesets/example"

func newStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), config.Database{Driver: config.DriverSQLite, DSN: filepath.Join(t.TempDir(), "galaxy.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return st
}

func loadExample(t *testing.T) *ruleset.Ruleset {
	t.Helper()
	rs, err := ruleset.Load(exampleDir)
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

// modifiedExample loads the example ruleset with galaxy.json rewritten by edit.
func modifiedExample(t *testing.T, edit func(string) string) *ruleset.Ruleset {
	t.Helper()
	dir := t.TempDir()
	entries, err := os.ReadDir(exampleDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(exampleDir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if e.Name() == "galaxy.json" {
			data = []byte(edit(string(data)))
		}
		if err := os.WriteFile(filepath.Join(dir, e.Name()), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rs, err := ruleset.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

func TestLoadRulesetFirstTime(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	svc := New(st, loadExample(t))

	res, err := svc.LoadRuleset(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !res.FirstLoad || !res.Changed {
		t.Errorf("result = %+v", res)
	}

	snap, err := svc.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Planets) != 10 || len(snap.Sectors) != 3 || len(snap.SupplyLines) != 12 {
		t.Fatalf("got %d planets, %d sectors, %d supply lines", len(snap.Planets), len(snap.Sectors), len(snap.SupplyLines))
	}
	for _, p := range snap.Planets {
		if p.ID == "ochre" && (p.OwnerFaction != "brood" || p.Liberation != 20) {
			t.Errorf("ochre = %+v", p)
		}
	}
	if snap.State.RulesetVersion.String != "0.1.0" {
		t.Errorf("state = %+v", snap.State)
	}

	// Loading the same ruleset again changes nothing and writes no audit entry.
	res, err = svc.LoadRuleset(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.FirstLoad || res.Changed {
		t.Errorf("reload result = %+v", res)
	}
	entries, err := st.ListAudit(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Action != "ruleset.load" {
		t.Errorf("audit = %+v", entries)
	}
}

func TestNewRulesetVersionKeepsWarState(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	if _, err := New(st, loadExample(t)).LoadRuleset(ctx); err != nil {
		t.Fatal(err)
	}
	lib := 77.0
	if _, err := New(st, loadExample(t)).SetPlanet(ctx, "gm", "saltmarch", PlanetChange{Liberation: &lib}); err != nil {
		t.Fatal(err)
	}

	// Version 2 renames Saltmarch, moves its starting liberation, and drops Forge Heart.
	v2 := modifiedExample(t, func(s string) string {
		s = strings.Replace(s, `"name": "Saltmarch"`, `"name": "Salt March"`, 1)
		s = strings.Replace(s, `"owner": "brood", "resistance": 2,`, `"owner": "brood", "liberation": 5, "resistance": 2,`, 1)
		s = strings.Replace(s, `,
    { "id": "forge-heart", "name": "Forge Heart", "sector": "cinder", "biome": "volcanic", "position": { "x": 170, "y": 200 }, "owner": "lattice", "resistance": 4, "mission_types": ["sever-relay"] }`, "", 1)
		s = strings.Replace(s, `["anvil", "forge-heart"],`, "", 1)
		s = strings.Replace(s, `["rime", "forge-heart"],`, "", 1)
		return s
	})
	svc := New(st, v2)
	res, err := svc.LoadRuleset(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Changed || res.FirstLoad || res.Retired != 1 {
		t.Errorf("result = %+v", res)
	}

	snap, err := svc.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Planets) != 9 || len(snap.SupplyLines) != 10 {
		t.Fatalf("got %d planets, %d supply lines", len(snap.Planets), len(snap.SupplyLines))
	}
	for _, p := range snap.Planets {
		if p.ID == "saltmarch" && (p.Name != "Salt March" || p.Liberation != 77) {
			t.Errorf("saltmarch should take the new name but keep its war liberation: %+v", p)
		}
	}
}

func TestLoadRulesetRefusesMissingOwnerFaction(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	svc := New(st, loadExample(t))
	if _, err := svc.LoadRuleset(ctx); err != nil {
		t.Fatal(err)
	}
	// Planets keep their owner across versions, so an owner the new
	// ruleset lacks would leave the galaxy inconsistent.
	if _, err := st.DB.ExecContext(ctx, `UPDATE planets SET owner_faction = 'vanished' WHERE id = 'kiln'`); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.LoadRuleset(ctx); err == nil || !strings.Contains(err.Error(), "vanished") {
		t.Fatalf("want refusal, got %v", err)
	}
}

func TestSetPlanet(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	svc := New(st, loadExample(t))
	if _, err := svc.LoadRuleset(ctx); err != nil {
		t.Fatal(err)
	}

	owner, lib := "coalition", 100.0
	p, err := svc.SetPlanet(ctx, "cli", "kiln", PlanetChange{Owner: &owner, Liberation: &lib})
	if err != nil {
		t.Fatal(err)
	}
	if p.OwnerFaction != "coalition" || p.Liberation != 100 {
		t.Errorf("planet = %+v", p)
	}

	bad := "pirates"
	if _, err := svc.SetPlanet(ctx, "cli", "kiln", PlanetChange{Owner: &bad}); err == nil {
		t.Error("unknown faction accepted")
	}
	over := 101.0
	if _, err := svc.SetPlanet(ctx, "cli", "kiln", PlanetChange{Liberation: &over}); err == nil {
		t.Error("liberation over 100 accepted")
	}
	if _, err := svc.SetPlanet(ctx, "cli", "atlantis", PlanetChange{Liberation: &lib}); !errors.Is(err, ErrUnknownPlanet) {
		t.Errorf("err = %v", err)
	}

	entries, err := st.ListAudit(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if entries[0].Action != "planet.set" || !strings.Contains(entries[0].Details, `"before":{"liberation":35,"owner":"lattice"}`) {
		t.Errorf("audit = %+v", entries[0])
	}
}

func TestHistory(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	svc := New(st, loadExample(t))
	if _, err := svc.LoadRuleset(ctx); err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	for tick := 1; tick <= 3; tick++ {
		if _, err := st.DB.ExecContext(ctx,
			`INSERT INTO war_history (tick, planet_id, liberation, owner_faction, recorded_at) VALUES (?, 'ochre', ?, 'brood', ?)`,
			tick, 20+tick, base.Add(time.Duration(tick)*5*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}

	points, err := svc.History(ctx, "ochre", base, base.Add(12*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(points) != 2 || points[0].Tick != 1 || points[1].Liberation != 22 {
		t.Errorf("points = %+v", points)
	}
	if _, err := svc.History(ctx, "atlantis", base, base); !errors.Is(err, ErrUnknownPlanet) {
		t.Errorf("err = %v", err)
	}
}
