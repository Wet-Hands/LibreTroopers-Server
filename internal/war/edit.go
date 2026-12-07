package war

import (
	"context"
	"errors"
	"fmt"

	"github.com/wet-hands/libretroopers-server/internal/ruleset"
	"github.com/wet-hands/libretroopers-server/internal/rulesetstore"
	"github.com/wet-hands/libretroopers-server/internal/store/db"
)

// ErrNotEditable means the server was started without a place to save
// ruleset edits.
var ErrNotEditable = errors.New("ruleset editing is not available on this server")

// InvalidEditError is an edit that would leave the ruleset broken. Its
// message lists every problem, for the GM to fix.
type InvalidEditError struct{ Err error }

func (e *InvalidEditError) Error() string { return e.Err.Error() }
func (e *InvalidEditError) Unwrap() error { return e.Err }

// RulesetSource says where the galaxy's ruleset comes from.
type RulesetSource struct {
	// Edited is true when the galaxy plays a copy edited in the admin panel.
	Edited bool
	// Configured is the ruleset the config names.
	ConfiguredPath    string
	ConfiguredID      string
	ConfiguredVersion string
	ConfiguredSHA256  string
	// Base is the configured ruleset the edits started from.
	Base rulesetstore.Base
}

// RulesetSource describes the active ruleset's origin. ok is false when
// editing is not available.
func (s *Service) RulesetSource() (src RulesetSource, ok bool) {
	s.editMu.Lock()
	defer s.editMu.Unlock()
	if s.files == nil {
		return RulesetSource{}, false
	}
	c := s.files.Configured()
	return RulesetSource{
		Edited:            s.files.Edited(),
		ConfiguredPath:    s.files.ConfiguredPath(),
		ConfiguredID:      c.Info.ID,
		ConfiguredVersion: c.Info.Version,
		ConfiguredSHA256:  c.SHA256,
		Base:              s.files.Base(),
	}, true
}

// EditRuleset applies edit to the current ruleset, gives the result a
// new version (<base version>-gm.<n>), saves it in the data folder,
// brings the galaxy in line with it, and starts serving it to players.
// The whole change is recorded in the audit log as action, with details.
//
// Planets that edit removes are retired, keeping their history. Planets
// it adds start with their ruleset owner and liberation. Existing
// planets keep their current owner and liberation.
func (s *Service) EditRuleset(ctx context.Context, actor, action string, details map[string]any, edit func(*ruleset.Doc) error) (*ruleset.Ruleset, LoadResult, error) {
	s.editMu.Lock()
	defer s.editMu.Unlock()
	if s.files == nil {
		return nil, LoadResult{}, ErrNotEditable
	}

	doc, err := s.Ruleset().Edit()
	if err != nil {
		return nil, LoadResult{}, err
	}
	if err := edit(doc); err != nil {
		return nil, LoadResult{}, err
	}
	// Check the edit before spending a version number on it.
	base := s.files.BaseVersion()
	doc.SetVersion(base + "-gm.0")
	if _, err := doc.Build(); err != nil {
		return nil, LoadResult{}, &InvalidEditError{Err: err}
	}

	var (
		rs  *ruleset.Ruleset
		res LoadResult
	)
	err = s.store.InTx(ctx, func(q *db.Queries) error {
		seq, err := q.NextRulesetEditSeq(ctx)
		if err != nil {
			return err
		}
		doc.SetVersion(fmt.Sprintf("%s-gm.%d", base, seq))
		if rs, err = doc.Build(); err != nil {
			return &InvalidEditError{Err: err}
		}
		if res, err = loadInto(ctx, q, rs); err != nil {
			return &InvalidEditError{Err: err}
		}
		if details == nil {
			details = map[string]any{}
		}
		details["version"] = rs.Info.Version
		details["sha256"] = rs.SHA256
		if res.Retired > 0 {
			details["retired_planets"] = res.Retired
		}
		if err := audit(ctx, q, actor, action, details); err != nil {
			return err
		}
		// Saving the files is the last step: if the database commit then
		// failed, the next start would load the saved files and bring the
		// database in line with them.
		pending, err := s.files.Prepare(rs)
		if err != nil {
			return fmt.Errorf("save the edited ruleset: %w", err)
		}
		if err := pending.Commit(); err != nil {
			pending.Abort()
			return fmt.Errorf("save the edited ruleset: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, LoadResult{}, err
	}
	s.ruleset.Store(rs)
	go rs.Layout() // work out the map now, not on the first request
	return rs, res, nil
}

// ResetRuleset discards the admin panel's edits and goes back to the
// configured ruleset.
func (s *Service) ResetRuleset(ctx context.Context, actor string) (*ruleset.Ruleset, LoadResult, error) {
	s.editMu.Lock()
	defer s.editMu.Unlock()
	if s.files == nil {
		return nil, LoadResult{}, ErrNotEditable
	}
	if !s.files.Edited() {
		return s.Ruleset(), LoadResult{}, nil
	}
	rs := s.files.Configured()
	var res LoadResult
	err := s.store.InTx(ctx, func(q *db.Queries) error {
		var err error
		if res, err = loadInto(ctx, q, rs); err != nil {
			return &InvalidEditError{Err: err}
		}
		if err := audit(ctx, q, actor, "ruleset.reset", map[string]any{
			"version": rs.Info.Version, "sha256": rs.SHA256, "retired_planets": res.Retired,
		}); err != nil {
			return err
		}
		return s.files.Discard()
	})
	if err != nil {
		return nil, LoadResult{}, err
	}
	s.ruleset.Store(rs)
	go rs.Layout() // work out the map now, not on the first request
	return rs, res, nil
}
