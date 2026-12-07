// Package rulesetstore decides which ruleset a galaxy plays and keeps
// the copy GMs edit in the admin panel.
//
// The config names a ruleset folder (ruleset.path). The first edit in
// the admin panel copies that ruleset, with the edit, into
// <data_dir>/ruleset, and from then on the edited copy is the one the
// galaxy plays, across restarts, until a GM discards the edits. The
// copy records which configured ruleset it started from, so the server
// can warn when the configured one has changed underneath it.
package rulesetstore

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/wet-hands/libretroopers-server/internal/ruleset"
)

// DirName is the edited ruleset's folder inside the data folder.
const DirName = "ruleset"

// baseFile records the configured ruleset the edits started from. It is
// hidden, so ruleset loading skips it and it never reaches players.
const baseFile = ".libretroopers-base.json"

// Base identifies the configured ruleset an edited copy started from.
type Base struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
	Path    string `json:"path"`
}

// Store knows the configured ruleset and the edited copy, if any.
type Store struct {
	dir            string
	configuredPath string
	configured     *ruleset.Ruleset
	edited         bool
	base           Base
}

// Open loads the configured ruleset and, if there is one, the edited
// copy in dataDir. active is the ruleset the galaxy should play.
// warnings explain anything a GM should know about the choice.
func Open(dataDir, configuredPath string) (s *Store, active *ruleset.Ruleset, warnings []string, err error) {
	configured, err := ruleset.Load(configuredPath)
	if err != nil {
		return nil, nil, nil, err
	}
	s = &Store{dir: filepath.Join(dataDir, DirName), configuredPath: configuredPath, configured: configured}
	recoverInterruptedSave(s.dir)

	if _, err := os.Stat(filepath.Join(s.dir, "ruleset.json")); errors.Is(err, fs.ErrNotExist) {
		return s, configured, nil, nil
	}
	edited, err := ruleset.Load(s.dir)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("the ruleset edited in the admin panel: %w (move %s away to use the configured ruleset)", err, s.dir)
	}
	s.edited = true
	raw, err := os.ReadFile(filepath.Join(s.dir, baseFile))
	if err == nil {
		err = json.Unmarshal(raw, &s.base)
	}
	if err != nil {
		warnings = append(warnings, fmt.Sprintf("can't read which ruleset the admin panel edits started from: %v", err))
	}
	if s.base.SHA256 != "" && s.base.SHA256 != configured.SHA256 {
		warnings = append(warnings, fmt.Sprintf(
			"the configured ruleset (%s %s) has changed since the admin panel edits started from %s %s; the galaxy keeps playing the edited ruleset until a GM discards the edits",
			configured.Info.ID, configured.Info.Version, s.base.ID, s.base.Version))
	}
	return s, edited, warnings, nil
}

// Configured returns the ruleset the config names.
func (s *Store) Configured() *ruleset.Ruleset { return s.configured }

// ConfiguredPath returns the config's ruleset folder.
func (s *Store) ConfiguredPath() string { return s.configuredPath }

// Edited reports whether the galaxy plays an edited copy.
func (s *Store) Edited() bool { return s.edited }

// Base returns the configured ruleset the edits started from. It is the
// zero Base when there are no edits.
func (s *Store) Base() Base { return s.base }

// BaseVersion is the version edited versions are numbered from.
func (s *Store) BaseVersion() string {
	if s.edited && s.base.Version != "" {
		return s.base.Version
	}
	return s.configured.Info.Version
}

// Pending is an edited ruleset written to disk but not yet in use.
type Pending struct {
	s    *Store
	tmp  string
	base Base
}

// Prepare writes rs to a temporary folder next to the edited copy.
// Commit puts it in place; Abort throws it away.
func (s *Store) Prepare(rs *ruleset.Ruleset) (*Pending, error) {
	parent := filepath.Dir(s.dir)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp(parent, DirName+".new-")
	if err != nil {
		return nil, err
	}
	base := s.base
	if !s.edited || base.SHA256 == "" {
		c := s.configured
		base = Base{ID: c.Info.ID, Version: c.Info.Version, SHA256: c.SHA256, Path: s.configuredPath}
	}
	names := make([]string, 0, len(rs.Files))
	for name := range rs.Files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		p := filepath.Join(tmp, filepath.FromSlash(name))
		err := os.MkdirAll(filepath.Dir(p), 0o700)
		if err == nil {
			err = os.WriteFile(p, rs.Files[name], 0o600)
		}
		if err != nil {
			_ = os.RemoveAll(tmp)
			return nil, err
		}
	}
	raw, _ := json.MarshalIndent(base, "", "  ")
	if err := os.WriteFile(filepath.Join(tmp, baseFile), raw, 0o600); err != nil {
		_ = os.RemoveAll(tmp)
		return nil, err
	}
	return &Pending{s: s, tmp: tmp, base: base}, nil
}

// Commit replaces the edited copy with the prepared one.
func (p *Pending) Commit() error {
	old := p.s.dir + ".old"
	_ = os.RemoveAll(old)
	if err := os.Rename(p.s.dir, old); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Rename(p.tmp, p.s.dir); err != nil {
		_ = os.Rename(old, p.s.dir)
		return err
	}
	_ = os.RemoveAll(old)
	p.s.edited = true
	p.s.base = p.base
	return nil
}

// Abort deletes the prepared copy.
func (p *Pending) Abort() {
	_ = os.RemoveAll(p.tmp)
}

// Discard deletes the edited copy, so the configured ruleset is used
// again. The caller loads Configured into the galaxy.
func (s *Store) Discard() error {
	if !s.edited {
		return nil
	}
	old := s.dir + ".old"
	_ = os.RemoveAll(old)
	if err := os.Rename(s.dir, old); err != nil {
		return err
	}
	s.edited = false
	s.base = Base{}
	return os.RemoveAll(old)
}

// recoverInterruptedSave finishes a Commit that stopped between its two
// renames, so the last good edited copy is used.
func recoverInterruptedSave(dir string) {
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		if _, err := os.Stat(dir + ".old"); err == nil {
			_ = os.Rename(dir+".old", dir)
		}
	}
}
