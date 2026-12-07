package api

import (
	"net/http"
	"testing"

	"github.com/wet-hands/libretroopers-server/internal/config"
	"github.com/wet-hands/libretroopers-server/internal/war"
)

func TestAdminFactions(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	gm := ts.consoleToken(t)
	str := func(s string) *string { return &s }
	num := func(f float64) *float64 { return &f }

	var g AdminGalaxy
	def := FactionDefinition{Name: "The Swarm", Kind: "enemy", Color: str("#aa5500"), Aggression: num(0.9), Description: str("Hungry.")}
	if resp := ts.call(t, "PUT", "/api/v1/admin/galaxy/factions/brood", gm, def, &g); resp.StatusCode != http.StatusOK {
		t.Fatalf("put brood: %d", resp.StatusCode)
	}
	if f := g.Factions[1]; f.Name != "The Swarm" || deref(f.Color) != "#aa5500" || f.Aggression == nil || *f.Aggression != 0.9 || deref(f.Description) != "Hungry." {
		t.Errorf("brood = %+v", f)
	}
	if resp := ts.call(t, "PUT", "/api/v1/admin/galaxy/factions/pirates", gm, FactionDefinition{Name: "Void Pirates", Kind: "enemy"}, &g); resp.StatusCode != http.StatusOK || len(g.Factions) != 4 {
		t.Fatalf("put pirates: %d, %d factions", resp.StatusCode, len(g.Factions))
	}
	var ws WarState
	ts.call(t, "GET", "/api/v1/war", "", nil, &ws)
	if len(ws.Factions) != 4 || ws.Factions[1].Name != "The Swarm" {
		t.Errorf("war factions = %+v", ws.Factions)
	}

	// A second player faction, or none, breaks the ruleset.
	if resp := ts.call(t, "PUT", "/api/v1/admin/galaxy/factions/pirates", gm, FactionDefinition{Name: "Void Pirates", Kind: "player"}, nil); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("two player factions: %d", resp.StatusCode)
	}
	if resp := ts.call(t, "PUT", "/api/v1/admin/galaxy/factions/pirates", gm, FactionDefinition{Name: "Void Pirates", Kind: "enemy", Color: str("red")}, nil); resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("bad colour: %d", resp.StatusCode)
	}

	// Factions in use stay.
	if resp := ts.call(t, "DELETE", "/api/v1/admin/galaxy/factions/brood", gm, nil, nil); resp.StatusCode != http.StatusConflict {
		t.Errorf("delete brood: %d", resp.StatusCode)
	}
	// Pirates now hold a planet in the war, though no planet starts with them.
	owner := "pirates"
	if _, err := ts.war.SetPlanet(t.Context(), "test", "rime", war.PlanetChange{Owner: &owner}); err != nil {
		t.Fatal(err)
	}
	if resp := ts.call(t, "DELETE", "/api/v1/admin/galaxy/factions/pirates", gm, nil, nil); resp.StatusCode != http.StatusConflict {
		t.Errorf("delete pirates holding rime: %d", resp.StatusCode)
	}
	owner = "lattice"
	if _, err := ts.war.SetPlanet(t.Context(), "test", "rime", war.PlanetChange{Owner: &owner}); err != nil {
		t.Fatal(err)
	}
	if resp := ts.call(t, "DELETE", "/api/v1/admin/galaxy/factions/pirates", gm, nil, &g); resp.StatusCode != http.StatusOK || len(g.Factions) != 3 {
		t.Errorf("delete pirates: %d, %d factions", resp.StatusCode, len(g.Factions))
	}
	if resp := ts.call(t, "DELETE", "/api/v1/admin/galaxy/factions/pirates", gm, nil, nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("delete again: %d", resp.StatusCode)
	}
}
