package war

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/ruleset"
	"github.com/wet-hands/libretroopers-server/internal/rulesetstore"
	"github.com/wet-hands/libretroopers-server/internal/store"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

// ErrUnknownPlanet means no active planet has the given ID.
var ErrUnknownPlanet = errors.New("unknown planet")

// MaxHistoryPoints caps one history response.
const MaxHistoryPoints = 10000

// Service owns the war's state in the database.
type Service struct {
	store   *store.Store
	ruleset atomic.Pointer[ruleset.Ruleset]
	now     func() time.Time

	// editMu serializes ruleset edits; files is where they are saved.
	editMu sync.Mutex
	files  *rulesetstore.Store
}

// New returns a war service for a galaxy playing rs.
func New(st *store.Store, rs *ruleset.Ruleset) *Service {
	s := &Service{store: st, now: func() time.Time { return time.Now().UTC() }}
	s.ruleset.Store(rs)
	go rs.Layout() // work out the map now, not on the first request
	return s
}

// UseRulesetStore lets GMs edit the ruleset, saving edits in files.
func (s *Service) UseRulesetStore(files *rulesetstore.Store) {
	s.editMu.Lock()
	defer s.editMu.Unlock()
	s.files = files
}

// Ruleset returns the ruleset the war is played with. It changes when a
// GM edits the ruleset, so read it once per request.
func (s *Service) Ruleset() *ruleset.Ruleset {
	return s.ruleset.Load()
}

// LoadResult describes what LoadRuleset changed.
type LoadResult struct {
	// FirstLoad is true when the galaxy was empty: every planet got its
	// starting owner and liberation.
	FirstLoad bool
	// Changed is true when the ruleset differs from the last one loaded.
	Changed bool
	// PreviousVersion is the version loaded before, if any.
	PreviousVersion string
	// Retired counts planets that the new ruleset no longer has.
	Retired int
}

// LoadRuleset brings the galaxy in the database in line with the
// ruleset, in one transaction. New planets start with the ruleset's
// owner and liberation; existing planets keep theirs and only take the
// static fields (name, sector, biome, position, resistance). Planets the
// ruleset dropped are retired, not deleted, so their history survives.
func (s *Service) LoadRuleset(ctx context.Context) (LoadResult, error) {
	rs := s.Ruleset()
	var res LoadResult
	err := s.store.InTx(ctx, func(q *db.Queries) error {
		var err error
		if res, err = loadInto(ctx, q, rs); err != nil || !res.Changed {
			return err
		}
		return audit(ctx, q, "server", "ruleset.load", map[string]any{
			"id":               rs.Info.ID,
			"version":          rs.Info.Version,
			"sha256":           rs.SHA256,
			"previous_version": res.PreviousVersion,
			"retired_planets":  res.Retired,
		})
	})
	return res, err
}

// loadInto brings the galaxy in the database in line with rs.
func loadInto(ctx context.Context, q *db.Queries, rs *ruleset.Ruleset) (LoadResult, error) {
	var res LoadResult
	state, err := q.GetWarState(ctx)
	if err != nil {
		return res, err
	}
	res.PreviousVersion = state.RulesetVersion.String
	res.FirstLoad = !state.RulesetSha256.Valid
	res.Changed = state.RulesetSha256.String != rs.SHA256

	existing, err := q.ListPlanets(ctx)
	if err != nil {
		return res, err
	}
	for _, p := range existing {
		if _, ok := rs.Faction(p.OwnerFaction); !ok {
			return res, fmt.Errorf("planet %q is owned by faction %q, which ruleset %s no longer has", p.ID, p.OwnerFaction, rs.Info.Version)
		}
	}

	for _, sec := range rs.Sectors {
		if err := q.UpsertSector(ctx, db.UpsertSectorParams{ID: sec.ID, Name: sec.Name}); err != nil {
			return res, err
		}
	}
	if err := q.RetireAllPlanets(ctx); err != nil {
		return res, err
	}
	for i := range rs.Planets {
		p := &rs.Planets[i]
		err := q.UpsertPlanet(ctx, db.UpsertPlanetParams{
			ID:           p.ID,
			SectorID:     p.Sector,
			Name:         p.Name,
			Biome:        p.Biome,
			OwnerFaction: p.Owner,
			Liberation:   rs.StartingLiberation(p),
			Resistance:   p.Resistance,
			PosX:         p.Position.X,
			PosY:         p.Position.Y,
		})
		if err != nil {
			return res, fmt.Errorf("planet %q: %w", p.ID, err)
		}
	}
	for _, p := range existing {
		if _, ok := rs.Planet(p.ID); !ok {
			res.Retired++
		}
	}

	if err := q.DeleteSupplyLines(ctx); err != nil {
		return res, err
	}
	for _, l := range rs.SupplyLines {
		a, b := l[0], l[1]
		if b < a {
			a, b = b, a
		}
		if err := q.InsertSupplyLine(ctx, db.InsertSupplyLineParams{PlanetA: a, PlanetB: b}); err != nil {
			return res, err
		}
	}

	if !res.Changed {
		return res, nil
	}
	err = q.SetWarRuleset(ctx, db.SetWarRulesetParams{
		RulesetID:      sql.NullString{String: rs.Info.ID, Valid: true},
		RulesetVersion: sql.NullString{String: rs.Info.Version, Valid: true},
		RulesetSha256:  sql.NullString{String: rs.SHA256, Valid: true},
	})
	return res, err
}

// Snapshot is the whole public war state at one moment.
type Snapshot struct {
	State         db.WarState
	Sectors       []db.Sector
	Planets       []db.Planet
	SupplyLines   []db.SupplyLine
	DefenseEvents []db.DefenseEvent
	MajorOrders   []db.MajorOrder
}

// Snapshot reads the war state in one transaction, so it is consistent.
func (s *Service) Snapshot(ctx context.Context) (Snapshot, error) {
	var snap Snapshot
	err := s.store.InTx(ctx, func(q *db.Queries) error {
		var err error
		if snap.State, err = q.GetWarState(ctx); err != nil {
			return err
		}
		if snap.Sectors, err = q.ListSectors(ctx); err != nil {
			return err
		}
		if snap.Planets, err = q.ListPlanets(ctx); err != nil {
			return err
		}
		if snap.SupplyLines, err = q.ListSupplyLines(ctx); err != nil {
			return err
		}
		if snap.DefenseEvents, err = q.ListActiveDefenseEvents(ctx); err != nil {
			return err
		}
		snap.MajorOrders, err = q.ListActiveMajorOrders(ctx)
		return err
	})
	return snap, err
}

// History returns a planet's recorded liberation between from and to.
func (s *Service) History(ctx context.Context, planetID string, from, to time.Time) ([]db.WarHistory, error) {
	if _, err := s.store.GetPlanet(ctx, planetID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUnknownPlanet
		}
		return nil, err
	}
	return s.store.PlanetHistory(ctx, db.PlanetHistoryParams{
		PlanetID: planetID,
		FromTime: from.UTC(),
		ToTime:   to.UTC(),
		MaxRows:  MaxHistoryPoints,
	})
}

// PlanetChange is a GM edit to one planet. Nil fields are left as they are.
type PlanetChange struct {
	Owner      *string
	Liberation *float64
}

// SetPlanet applies a GM's direct edit to a planet and records it in
// the audit log.
func (s *Service) SetPlanet(ctx context.Context, actor, planetID string, change PlanetChange) (db.Planet, error) {
	if change.Owner != nil {
		if _, ok := s.Ruleset().Faction(*change.Owner); !ok {
			return db.Planet{}, fmt.Errorf("unknown faction %q", *change.Owner)
		}
	}
	if change.Liberation != nil && (*change.Liberation < 0 || *change.Liberation > 100) {
		return db.Planet{}, fmt.Errorf("liberation %v is outside 0–100", *change.Liberation)
	}

	var updated db.Planet
	err := s.store.InTx(ctx, func(q *db.Queries) error {
		p, err := q.GetPlanet(ctx, planetID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrUnknownPlanet
		}
		if err != nil {
			return err
		}
		before := map[string]any{"owner": p.OwnerFaction, "liberation": p.Liberation}
		if change.Owner != nil {
			p.OwnerFaction = *change.Owner
		}
		if change.Liberation != nil {
			p.Liberation = *change.Liberation
		}
		if err := q.SetPlanetState(ctx, db.SetPlanetStateParams{OwnerFaction: p.OwnerFaction, Liberation: p.Liberation, ID: p.ID}); err != nil {
			return err
		}
		updated = p
		return audit(ctx, q, actor, "planet.set", map[string]any{
			"planet": p.ID,
			"before": before,
			"after":  map[string]any{"owner": p.OwnerFaction, "liberation": p.Liberation},
		})
	})
	return updated, err
}

func audit(ctx context.Context, q *db.Queries, actor, action string, details map[string]any) error {
	raw, err := json.Marshal(details)
	if err != nil {
		return err
	}
	return q.InsertAudit(ctx, db.InsertAuditParams{Actor: actor, Action: action, Details: string(raw)})
}

// SetPaused pauses or resumes the war and records it in the audit log.
func (s *Service) SetPaused(ctx context.Context, actor string, paused bool) error {
	return s.store.InTx(ctx, func(q *db.Queries) error {
		state, err := q.GetWarState(ctx)
		if err != nil {
			return err
		}
		if state.Paused == paused {
			return nil
		}
		if err := q.SetWarPaused(ctx, paused); err != nil {
			return err
		}
		action := "war.resume"
		if paused {
			action = "war.pause"
		}
		return audit(ctx, q, actor, action, map[string]any{"tick": state.Tick})
	})
}
