package rulesetstore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const exampleDir = "../../rulesets/example"

// copyExample copies the example ruleset to a temporary folder.
func copyExample(t *testing.T) string {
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
		if err := os.WriteFile(filepath.Join(dir, e.Name()), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestEditedCopyWinsAndWarnsWhenConfiguredChanges(t *testing.T) {
	dataDir, configured := t.TempDir(), copyExample(t)
	s, active, warnings, err := Open(dataDir, configured)
	if err != nil || len(warnings) > 0 || s.Edited() || active != s.Configured() {
		t.Fatal(err, warnings)
	}

	doc, err := active.Edit()
	if err != nil {
		t.Fatal(err)
	}
	doc.SetVersion("0.1.0-gm.1")
	edited, err := doc.Build()
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Prepare(edited)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Commit(); err != nil {
		t.Fatal(err)
	}

	s, active, warnings, err = Open(dataDir, configured)
	if err != nil || len(warnings) > 0 || !s.Edited() || active.Info.Version != "0.1.0-gm.1" || s.BaseVersion() != "0.1.0" {
		t.Fatalf("after edit: %v %v edited=%v version=%s", err, warnings, s.Edited(), active.Info.Version)
	}

	// The operator ships a new version of the configured ruleset.
	info := filepath.Join(configured, "ruleset.json")
	raw, _ := os.ReadFile(info)
	if err := os.WriteFile(info, []byte(strings.Replace(string(raw), `"0.1.0"`, `"0.2.0"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	s, active, warnings, err = Open(dataDir, configured)
	if err != nil || len(warnings) != 1 || active.Info.Version != "0.1.0-gm.1" {
		t.Fatalf("after configured change: %v %v %s", err, warnings, active.Info.Version)
	}

	if err := s.Discard(); err != nil {
		t.Fatal(err)
	}
	if _, active, _, _ = Open(dataDir, configured); active.Info.Version != "0.2.0" {
		t.Fatalf("after discard: %s", active.Info.Version)
	}
}

func TestInterruptedCommitRecovers(t *testing.T) {
	dataDir := t.TempDir()
	dir := filepath.Join(dataDir, DirName)
	// The state a crash between Commit's two renames leaves behind.
	if err := os.Rename(copyExample(t), dir+".old"); err != nil {
		t.Fatal(err)
	}
	s, _, _, err := Open(dataDir, exampleDir)
	if err != nil || !s.Edited() {
		t.Fatalf("err %v, edited %v", err, s != nil && s.Edited())
	}
}
