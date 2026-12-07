package ruleset

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/wet-hands/libretroopers-server/schemas"
)

// The files every ruleset must have, and the schema each is checked against.
var requiredFiles = map[string]string{
	"ruleset.json":  "urn:libretroopers:ruleset:v1:ruleset",
	"factions.json": "urn:libretroopers:ruleset:v1:factions",
	"galaxy.json":   "urn:libretroopers:ruleset:v1:galaxy",
	"missions.json": "urn:libretroopers:ruleset:v1:missions",
}

var (
	compileOnce sync.Once
	compiled    map[string]*jsonschema.Schema
	compileErr  error
)

// compileSchemas compiles the embedded schemas once.
func compileSchemas() (map[string]*jsonschema.Schema, error) {
	compileOnce.Do(func() {
		c := jsonschema.NewCompiler()
		entries, err := fs.ReadDir(schemas.Ruleset, "ruleset/v1")
		if err != nil {
			compileErr = err
			return
		}
		for _, e := range entries {
			raw, err := fs.ReadFile(schemas.Ruleset, "ruleset/v1/"+e.Name())
			if err != nil {
				compileErr = err
				return
			}
			doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
			if err != nil {
				compileErr = fmt.Errorf("schema %s: %w", e.Name(), err)
				return
			}
			var head struct {
				ID string `json:"$id"`
			}
			if err := json.Unmarshal(raw, &head); err != nil {
				compileErr = err
				return
			}
			if err := c.AddResource(head.ID, doc); err != nil {
				compileErr = err
				return
			}
		}
		compiled = map[string]*jsonschema.Schema{}
		for _, id := range requiredFiles {
			s, err := c.Compile(id)
			if err != nil {
				compileErr = err
				return
			}
			compiled[id] = s
		}
	})
	return compiled, compileErr
}

// Parse validates files (keyed by slash-separated path) against the
// schemas and each other, then builds the archive. Load reads a folder
// and calls it; the admin panel's editor calls it on edited files.
func Parse(files map[string][]byte) (*Ruleset, error) {
	sch, err := compileSchemas()
	if err != nil {
		return nil, fmt.Errorf("compile schemas: %w", err)
	}

	var errs []error
	for _, name := range sortedKeys(files) {
		if !strings.HasSuffix(strings.ToLower(name), ".json") {
			continue
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(files[name]))
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: invalid JSON: %w", name, err))
			continue
		}
		if id, ok := requiredFiles[name]; ok {
			if err := sch[id].Validate(doc); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", name, err))
			}
		}
	}
	for _, name := range sortedKeys(requiredFiles) {
		if _, ok := files[name]; !ok {
			errs = append(errs, fmt.Errorf("%s: missing", name))
		}
	}
	for _, name := range sortedKeys(files) {
		if err := checkImage(name, files[name]); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}

	rs := &Ruleset{}
	var factions struct {
		Factions []Faction `json:"factions"`
	}
	var galaxy struct {
		Biomes      []Biome     `json:"biomes"`
		Sectors     []Sector    `json:"sectors"`
		Planets     []Planet    `json:"planets"`
		SupplyLines [][2]string `json:"supply_lines"`
		Map         MapSettings `json:"map"`
	}
	var missions struct {
		Difficulties []Difficulty  `json:"difficulties"`
		MissionTypes []MissionType `json:"mission_types"`
	}
	for name, dst := range map[string]any{
		"ruleset.json":  &rs.Info,
		"factions.json": &factions,
		"galaxy.json":   &galaxy,
		"missions.json": &missions,
	} {
		if err := json.Unmarshal(files[name], dst); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	rs.Factions = factions.Factions
	rs.Biomes, rs.Sectors, rs.Planets, rs.SupplyLines = galaxy.Biomes, galaxy.Sectors, galaxy.Planets, galaxy.SupplyLines
	rs.Map = galaxy.Map
	rs.Difficulties, rs.MissionTypes = missions.Difficulties, missions.MissionTypes
	if rs.Info.SquadSize == 0 {
		rs.Info.SquadSize = 4
	}

	if err := rs.check(); err != nil {
		return nil, err
	}
	if img := rs.BackgroundImage(); img != "" {
		if _, ok := files[img]; !ok || ImageTypes[strings.ToLower(path.Ext(img))] == "" {
			return nil, fmt.Errorf("galaxy.json: map background image %q is not an image file in the ruleset", img)
		}
	}

	rs.Files = files
	rs.Archive, err = buildArchive(files)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(rs.Archive)
	rs.SHA256 = hex.EncodeToString(sum[:])
	return rs, nil
}

// check verifies everything the schemas can't: unique IDs and
// references between files. It also builds the lookup maps.
func (rs *Ruleset) check() error {
	var errs []error
	fail := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	rs.factions = map[string]*Faction{}
	players := 0
	for i := range rs.Factions {
		f := &rs.Factions[i]
		if _, dup := rs.factions[f.ID]; dup {
			fail("factions.json: duplicate faction id %q", f.ID)
		}
		rs.factions[f.ID] = f
		if f.Kind == KindPlayer {
			players++
			if f.Aggression != 0 {
				fail("factions.json: player faction %q has aggression; only enemy factions do", f.ID)
			}
		}
	}
	if players != 1 {
		fail("factions.json: want exactly one faction with kind \"player\", found %d", players)
	}

	biomes := map[string]bool{}
	for _, b := range rs.Biomes {
		if biomes[b.ID] {
			fail("galaxy.json: duplicate biome id %q", b.ID)
		}
		biomes[b.ID] = true
	}
	sectors := map[string]bool{}
	for _, s := range rs.Sectors {
		if sectors[s.ID] {
			fail("galaxy.json: duplicate sector id %q", s.ID)
		}
		sectors[s.ID] = true
	}

	for i, d := range rs.Difficulties {
		if d.Level != i+1 {
			fail("missions.json: difficulty %d has level %d; levels must be 1, 2, 3... in order", i+1, d.Level)
		}
	}
	rs.missionTypes = map[string]*MissionType{}
	for i := range rs.MissionTypes {
		m := &rs.MissionTypes[i]
		if _, dup := rs.missionTypes[m.ID]; dup {
			fail("missions.json: duplicate mission type id %q", m.ID)
		}
		rs.missionTypes[m.ID] = m
		objectives := map[string]bool{}
		for _, o := range m.Objectives {
			if objectives[o.ID] {
				fail("missions.json: mission type %q: duplicate objective id %q", m.ID, o.ID)
			}
			objectives[o.ID] = true
		}
		for _, fid := range sortedKeys(m.MaxKills) {
			f, ok := rs.factions[fid]
			switch {
			case !ok:
				fail("missions.json: mission type %q: max_kills names unknown faction %q", m.ID, fid)
			case f.Kind != KindEnemy:
				fail("missions.json: mission type %q: max_kills names %q, which is not an enemy faction", m.ID, fid)
			}
			if n := len(m.MaxKills[fid]); n != len(rs.Difficulties) {
				fail("missions.json: mission type %q: max_kills[%q] has %d values, want one per difficulty (%d)", m.ID, fid, n, len(rs.Difficulties))
			}
		}
	}

	rs.planets = map[string]*Planet{}
	for i := range rs.Planets {
		p := &rs.Planets[i]
		if _, dup := rs.planets[p.ID]; dup {
			fail("galaxy.json: duplicate planet id %q", p.ID)
		}
		rs.planets[p.ID] = p
		if !sectors[p.Sector] {
			fail("galaxy.json: planet %q: unknown sector %q", p.ID, p.Sector)
		}
		if !biomes[p.Biome] {
			fail("galaxy.json: planet %q: unknown biome %q", p.ID, p.Biome)
		}
		if _, ok := rs.factions[p.Owner]; !ok {
			fail("galaxy.json: planet %q: unknown owner faction %q", p.ID, p.Owner)
		}
		for _, mt := range p.MissionTypes {
			if _, ok := rs.missionTypes[mt]; !ok {
				fail("galaxy.json: planet %q: unknown mission type %q", p.ID, mt)
			}
		}
	}

	seen := map[[2]string]bool{}
	for _, l := range rs.SupplyLines {
		for _, id := range l {
			if _, ok := rs.planets[id]; !ok {
				fail("galaxy.json: supply line %s–%s: unknown planet %q", l[0], l[1], id)
			}
		}
		if l[0] == l[1] {
			fail("galaxy.json: supply line from %q to itself", l[0])
		}
		key := l
		if key[1] < key[0] {
			key[0], key[1] = key[1], key[0]
		}
		if seen[key] {
			fail("galaxy.json: duplicate supply line %s–%s", l[0], l[1])
		}
		seen[key] = true
	}

	return errors.Join(errs...)
}

// zipEpoch is the modification time written for every archive entry, so
// the archive's bytes depend only on file names and contents.
var zipEpoch = time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)

// buildArchive zips files in name order, uncompressed, with fixed
// timestamps, so identical rulesets always produce identical archives.
func buildArchive(files map[string][]byte) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range sortedKeys(files) {
		w, err := zw.CreateHeader(&zip.FileHeader{
			Name:     name,
			Method:   zip.Store,
			Modified: zipEpoch,
		})
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(files[name]); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// checkImage refuses image files whose contents aren't the image type
// their name says, so nothing else can be shipped under an image name.
func checkImage(name string, data []byte) error {
	var ok bool
	switch strings.ToLower(path.Ext(name)) {
	case ".png":
		ok = bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n"))
	case ".jpg", ".jpeg":
		ok = bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff})
	case ".webp":
		ok = len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP"
	default:
		return nil
	}
	if !ok {
		return fmt.Errorf("%s: not a valid %s image", name, strings.TrimPrefix(strings.ToLower(path.Ext(name)), "."))
	}
	return nil
}

// BackgroundImage is the path of the map's background image in Files,
// or "".
func (rs *Ruleset) BackgroundImage() string {
	if rs.Map.Background == nil {
		return ""
	}
	return rs.Map.Background.Image
}
