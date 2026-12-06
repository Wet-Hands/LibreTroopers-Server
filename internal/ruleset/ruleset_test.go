package ruleset

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const exampleDir = "../../rulesets/example"

// copyExample copies the example ruleset into a temp folder and applies
// edits (file name → new content, or "" to delete).
func copyExample(t *testing.T, edits map[string]string) string {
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
	for name, content := range edits {
		p := filepath.Join(dir, name)
		if content == "" {
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// replaceIn returns file's example content with old replaced by new.
func replaceIn(t *testing.T, file, old, new string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(exampleDir, file))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte(old)) {
		t.Fatalf("%s does not contain %q", file, old)
	}
	return strings.Replace(string(data), old, new, 1)
}

func TestLoadExample(t *testing.T) {
	rs, err := Load(exampleDir)
	if err != nil {
		t.Fatal(err)
	}
	if rs.Info.ID != "example" || rs.Info.SquadSize != 4 {
		t.Errorf("info = %+v", rs.Info)
	}
	if pf := rs.PlayerFaction(); pf == nil || pf.ID != "coalition" {
		t.Errorf("player faction = %+v", pf)
	}
	harbor, ok := rs.Planet("harbor")
	if !ok || rs.StartingLiberation(harbor) != 100 {
		t.Errorf("harbor should start fully liberated")
	}
	ochre, _ := rs.Planet("ochre")
	if rs.StartingLiberation(ochre) != 20 {
		t.Errorf("ochre starting liberation = %v, want 20 from the file", rs.StartingLiberation(ochre))
	}
	saltmarch, _ := rs.Planet("saltmarch")
	if rs.StartingLiberation(saltmarch) != 0 {
		t.Errorf("enemy planet without liberation should start at 0")
	}

	sum := sha256.Sum256(rs.Archive)
	if rs.SHA256 != hex.EncodeToString(sum[:]) {
		t.Error("SHA256 does not match the archive")
	}
	zr, err := zip.NewReader(bytes.NewReader(rs.Archive), int64(len(rs.Archive)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	if got := strings.Join(names, ","); got != "README.md,enemies.json,factions.json,galaxy.json,missions.json,ruleset.json" {
		t.Errorf("archive files = %s", got)
	}
}

func TestArchiveIsDeterministic(t *testing.T) {
	a, err := Load(exampleDir)
	if err != nil {
		t.Fatal(err)
	}
	// A copy has different modification times and an ignored hidden file.
	b, err := Load(copyExample(t, map[string]string{".gitkeep": "x"}))
	if err != nil {
		t.Fatal(err)
	}
	if a.SHA256 != b.SHA256 {
		t.Fatal("same content gave different hashes")
	}

	c, err := Load(copyExample(t, map[string]string{"README.md": "changed"}))
	if err != nil {
		t.Fatal(err)
	}
	if a.SHA256 == c.SHA256 {
		t.Fatal("changed content gave the same hash")
	}
}

func TestLoadAcceptsExtraDataFiles(t *testing.T) {
	rs, err := Load(copyExample(t, map[string]string{"weapons/rifles.json": `{"rifles": []}`}))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(rs.Archive, []byte("weapons/rifles.json")) {
		t.Error("extra file missing from archive")
	}
}

func TestLoadRejects(t *testing.T) {
	tests := []struct {
		name  string
		edits func(t *testing.T) map[string]string
		want  string
	}{
		{"code file", func(*testing.T) map[string]string {
			return map[string]string{"mods/cheat.gd": "extends Node"}
		}, "file type not allowed"},
		{"missing required file", func(*testing.T) map[string]string {
			return map[string]string{"missions.json": ""}
		}, "missions.json: missing"},
		{"invalid JSON in extra file", func(*testing.T) map[string]string {
			return map[string]string{"enemies.json": "{"}
		}, "enemies.json: invalid JSON"},
		{"unknown format", func(t *testing.T) map[string]string {
			return map[string]string{"ruleset.json": replaceIn(t, "ruleset.json", "libretroopers-ruleset/1", "libretroopers-ruleset/9")}
		}, "ruleset.json"},
		{"bad id", func(t *testing.T) map[string]string {
			return map[string]string{"galaxy.json": replaceIn(t, "galaxy.json", `"id": "harbor"`, `"id": "Harbor Prime"`)}
		}, "galaxy.json"},
		{"unknown field", func(t *testing.T) map[string]string {
			return map[string]string{"galaxy.json": replaceIn(t, "galaxy.json", `"owner": "coalition", "mission_types": []`, `"owner": "coalition", "mission_types": [], "colour": "red"`)}
		}, "galaxy.json"},
		{"unknown sector", func(t *testing.T) map[string]string {
			return map[string]string{"galaxy.json": replaceIn(t, "galaxy.json", `"sector": "haven", "biome": "temperate"`, `"sector": "nowhere", "biome": "temperate"`)}
		}, `unknown sector "nowhere"`},
		{"two player factions", func(t *testing.T) map[string]string {
			return map[string]string{"factions.json": replaceIn(t, "factions.json", `"kind": "enemy",
      "aggression": 0.6,`, `"kind": "player",`)}
		}, "exactly one faction"},
		{"supply line to unknown planet", func(t *testing.T) map[string]string {
			return map[string]string{"galaxy.json": replaceIn(t, "galaxy.json", `["harbor", "meridian"]`, `["harbor", "atlantis"]`)}
		}, `unknown planet "atlantis"`},
		{"duplicate supply line", func(t *testing.T) map[string]string {
			return map[string]string{"galaxy.json": replaceIn(t, "galaxy.json", `["harbor", "tessaly"]`, `["meridian", "harbor"]`)}
		}, "duplicate supply line"},
		{"max_kills length", func(t *testing.T) map[string]string {
			return map[string]string{"missions.json": replaceIn(t, "missions.json", "[150, 250, 400, 600, 900]", "[150, 250]")}
		}, "want one per difficulty"},
		{"unknown mission type on planet", func(t *testing.T) map[string]string {
			return map[string]string{"galaxy.json": replaceIn(t, "galaxy.json", `"mission_types": ["clear-nests"] }`, `"mission_types": ["bake-cake"] }`)}
		}, `unknown mission type "bake-cake"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(copyExample(t, tt.edits(t)))
			if err == nil {
				t.Fatal("want error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error %q does not mention %q", err, tt.want)
			}
		})
	}
}
