package api

import (
	"net/http"
	"strings"

	"github.com/wet-hands/libretroopers-server/internal/roles"
	"github.com/wet-hands/libretroopers-server/internal/ruleset"
)

// AdminPutFaction implements ServerInterface.
func (s *Server) AdminPutFaction(w http.ResponseWriter, r *http.Request, id RulesetID) {
	p, _, ok := s.require(w, r, roles.ManageGalaxy)
	if !ok {
		return
	}
	var req FactionDefinition
	if !s.decode(w, r, &req) {
		return
	}
	f := ruleset.Faction{
		ID:          id,
		Name:        strings.TrimSpace(req.Name),
		Kind:        string(req.Kind),
		Color:       deref(req.Color),
		Description: strings.TrimSpace(deref(req.Description)),
	}
	if req.Aggression != nil && f.Kind == ruleset.KindEnemy {
		f.Aggression = *req.Aggression
	}
	details := map[string]any{"faction": id}
	s.editGalaxy(w, r, p, "ruleset.faction.put", details, func(d *ruleset.Doc) error {
		details["created"] = d.PutFaction(f)
		return nil
	})
}

// AdminDeleteFaction implements ServerInterface.
func (s *Server) AdminDeleteFaction(w http.ResponseWriter, r *http.Request, id RulesetID) {
	p, _, ok := s.require(w, r, roles.ManageGalaxy)
	if !ok {
		return
	}
	// The ruleset can only say which planets a faction starts with; the
	// war knows which it holds and attacks now.
	snap, err := s.deps.War.Snapshot(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var users []string
	for _, pl := range snap.Planets {
		if pl.OwnerFaction == id {
			users = append(users, "planet "+pl.ID+" (held now)")
		}
	}
	for _, e := range snap.DefenseEvents {
		if e.Attacker == id {
			users = append(users, "the attack on "+e.PlanetID)
		}
	}
	if len(users) > 0 {
		s.fail(w, r, &ruleset.InUseError{What: "faction", ID: id, UsedBy: users})
		return
	}
	s.editGalaxy(w, r, p, "ruleset.faction.delete", map[string]any{"faction": id}, func(d *ruleset.Doc) error {
		return d.DeleteFaction(id)
	})
}
