package api

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/config"
	"github.com/wet-hands/libretroopers-server/internal/war"
)

func TestAdminWarLifecycle(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	gm := ts.consoleToken(t)
	_, player := ts.register(t, newPlayer(t), "Vale", "")

	if resp := ts.call(t, "GET", "/api/v1/admin/war", player, nil, nil); resp.StatusCode != http.StatusForbidden {
		t.Errorf("player reads the war: %d", resp.StatusCode)
	}
	var aw AdminWar
	if resp := ts.call(t, "GET", "/api/v1/admin/war", gm, nil, &aw); resp.StatusCode != http.StatusOK {
		t.Fatalf("get: %d", resp.StatusCode)
	}
	if aw.Status != AdminWarStatusPreparing || aw.Rules.AttackScope != WarRulesAttackScopeFrontLine || len(aw.Rules.Enemies) != 2 || len(aw.Planets) != 10 || aw.NextTickAt != nil {
		t.Fatalf("new war = %+v", aw)
	}
	brood := aw.Rules.Enemies["brood"]
	if brood.Automatic || brood.AttacksPerDay != nil || brood.MaxActive != 1 {
		t.Errorf("brood = %+v", brood)
	}
	for _, f := range aw.Factions {
		if f.Id == "brood" && (f.AttacksPerDay == nil || *f.AttacksPerDay != 1.2) {
			t.Errorf("brood faction = %+v", f)
		}
	}
	for _, p := range aw.Planets {
		if p.Attackable != slices.Contains([]string{"ochre", "saltmarch", "kiln", "anvil"}, p.Id) {
			t.Errorf("%s attackable = %v", p.Id, p.Attackable)
		}
	}

	// Rules: a partial body fills in the defaults; bad ones say what's wrong.
	body := map[string]any{
		"attack_scope": "any",
		"enemies":      map[string]any{"lattice": map[string]any{"automatic": true, "attacks_per_day": 3, "protected": []string{"harbor"}}},
		"end":          map[string]any{"defeat_planets": []string{"harbor"}},
	}
	if resp := ts.call(t, "PUT", "/api/v1/admin/war/rules", gm, body, &aw); resp.StatusCode != http.StatusOK {
		t.Fatalf("set rules: %d", resp.StatusCode)
	}
	lattice := aw.Rules.Enemies["lattice"]
	if aw.Rules.AttackScope != WarRulesAttackScopeAny || !lattice.Automatic || *lattice.AttacksPerDay != 3 || lattice.DurationHours != 24 ||
		!slices.Equal(aw.Rules.End.DefeatPlanets, []string{"harbor"}) || aw.RulesUpdatedBy == nil {
		t.Errorf("rules = %+v", aw.Rules)
	}
	var e Error
	bad := map[string]any{"attack_scope": "nowhere", "enemies": map[string]any{"coalition": map[string]any{}}}
	if resp := ts.call(t, "PUT", "/api/v1/admin/war/rules", gm, bad, &e); resp.StatusCode != http.StatusBadRequest || e.Error != "invalid_rules" {
		t.Errorf("bad rules: %d %+v", resp.StatusCode, e)
	}
	if resp := ts.call(t, "POST", "/api/v1/admin/war/turn", gm, nil, &e); resp.StatusCode != http.StatusConflict {
		t.Errorf("turn before the start: %d", resp.StatusCode)
	}

	// Start, and the public state follows.
	if resp := ts.call(t, "POST", "/api/v1/admin/war/start", gm, nil, &aw); resp.StatusCode != http.StatusOK || aw.Status != AdminWarStatusRunning || aw.Tick != 1 || aw.NextTickAt == nil {
		t.Fatalf("start: %d %+v", resp.StatusCode, aw)
	}
	if resp := ts.call(t, "POST", "/api/v1/admin/war/start", gm, nil, &e); resp.StatusCode != http.StatusConflict {
		t.Errorf("start twice: %d", resp.StatusCode)
	}
	var ws WarState
	ts.call(t, "GET", "/api/v1/war", "", nil, &ws)
	if ws.Status != WarStateStatusRunning || ws.AttackScope != WarStateAttackScopeAny || ws.NextTickAt == nil || len(ws.Events) != 1 || ws.Events[0].Kind != WarStarted {
		t.Errorf("public war = %+v", ws)
	}

	// The simulator's contributions take a planet on the next turn.
	if err := ts.war.AddContributions(context.Background(), "forge-heart", war.SourceSimulator, "", []float64{5000}); err != nil {
		t.Fatal(err)
	}
	var turn WarTurnResult
	if resp := ts.call(t, "POST", "/api/v1/admin/war/turn", gm, nil, &turn); resp.StatusCode != http.StatusOK || turn.Tick != 2 || !slices.Equal(turn.Captured, []string{"forge-heart"}) {
		t.Fatalf("turn: %d %+v", resp.StatusCode, turn)
	}

	// Attacks by hand.
	var a AdminAttack
	dur := 6.0
	if resp := ts.call(t, "POST", "/api/v1/admin/war/attacks", gm, AttackDraft{Planet: "meridian", Attacker: "brood", DurationHours: &dur}, &a); resp.StatusCode != http.StatusCreated || a.Status != AdminAttackStatusActive || a.Source != AdminAttackSourceGm || a.TargetProgress != 100 {
		t.Fatalf("start attack: %d %+v", resp.StatusCode, a)
	}
	if resp := ts.call(t, "POST", "/api/v1/admin/war/attacks", gm, AttackDraft{Planet: "kiln", Attacker: "brood"}, &e); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("attack on an enemy planet: %d %+v", resp.StatusCode, e)
	}
	if resp := ts.call(t, "POST", "/api/v1/admin/war/attacks", gm, AttackDraft{Planet: "atlantis", Attacker: "brood"}, &e); resp.StatusCode != http.StatusNotFound {
		t.Errorf("attack on no planet: %d %+v", resp.StatusCode, e)
	}
	later := a.Deadline.Add(24 * time.Hour)
	path := "/api/v1/admin/war/attacks/" + strconv.FormatInt(a.Id, 10)
	if resp := ts.call(t, "PATCH", path, gm, AttackChange{Deadline: &later}, &a); resp.StatusCode != http.StatusOK || !a.Deadline.Equal(later) {
		t.Errorf("extend: %d %+v", resp.StatusCode, a)
	}
	ts.call(t, "GET", "/api/v1/war", "", nil, &ws)
	if len(ws.DefenseEvents) != 1 || ws.DefenseEvents[0].Planet != "meridian" {
		t.Errorf("public attacks = %+v", ws.DefenseEvents)
	}
	if resp := ts.call(t, "DELETE", path, gm, nil, nil); resp.StatusCode != http.StatusNoContent {
		t.Errorf("cancel: %d", resp.StatusCode)
	}
	if resp := ts.call(t, "DELETE", path, gm, nil, &e); resp.StatusCode != http.StatusConflict {
		t.Errorf("cancel twice: %d", resp.StatusCode)
	}
	if resp := ts.call(t, "DELETE", "/api/v1/admin/war/attacks/999", gm, nil, &e); resp.StatusCode != http.StatusNotFound {
		t.Errorf("cancel unknown: %d", resp.StatusCode)
	}

	// End, then prepare the next war.
	if resp := ts.call(t, "POST", "/api/v1/admin/war/prepare", gm, WarPrepareRequest{}, &e); resp.StatusCode != http.StatusConflict {
		t.Errorf("prepare while running: %d", resp.StatusCode)
	}
	if resp := ts.call(t, "POST", "/api/v1/admin/war/end", gm, WarEndRequest{Outcome: "victory"}, &aw); resp.StatusCode != http.StatusOK || aw.Status != AdminWarStatusEnded || *aw.Outcome != AdminWarOutcomeVictory {
		t.Fatalf("end: %d %+v", resp.StatusCode, aw)
	}
	ts.call(t, "GET", "/api/v1/war", "", nil, &ws)
	if ws.Status != WarStateStatusEnded || ws.Outcome == nil || *ws.Outcome != WarStateOutcomeVictory || ws.Events[0].Kind != WarEnded || *ws.Events[0].Reason != "gm" {
		t.Errorf("public after the end = %+v", ws)
	}
	if resp := ts.call(t, "POST", "/api/v1/admin/war/prepare", gm, WarPrepareRequest{ResetPlanets: true}, &aw); resp.StatusCode != http.StatusOK || aw.Status != AdminWarStatusPreparing {
		t.Fatalf("prepare: %d", resp.StatusCode)
	}
	for _, p := range aw.Planets {
		if p.Id == "forge-heart" && p.Owner != "lattice" {
			t.Errorf("forge-heart after reset = %+v", p)
		}
	}

	// The audit log has it all.
	var log AuditPage
	ts.call(t, "GET", "/api/v1/admin/audit?limit=50", gm, nil, &log)
	var actions []string
	for _, entry := range log.Entries {
		actions = append(actions, entry.Action)
	}
	for _, want := range []string{"war.rules", "war.start", "war.turn", "war.attack.start", "war.attack.update", "war.attack.cancel", "war.end", "war.prepare"} {
		if !slices.Contains(actions, want) {
			t.Errorf("audit has no %s: %v", want, actions)
		}
	}
}
