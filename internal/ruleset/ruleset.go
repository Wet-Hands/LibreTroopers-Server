// Package ruleset loads, validates, hashes and serves the galaxy's
// ruleset.
//
// A ruleset is a folder of data files, never code. Four files are
// required, each defined by a JSON Schema in schemas/ruleset/v1:
//
//	ruleset.json    id, name, version, format
//	factions.json   the player faction and enemy factions
//	galaxy.json     biomes, sectors, planets, supply lines
//	missions.json   difficulty levels and mission types
//
// Any other .json, .md or .txt files (for example enemy and weapon data
// the client reads), and PNG, JPEG and WebP images (such as the map's
// background), are shipped to players unchanged. Files of any other type
// are refused, and images must really be images, so a ruleset can never
// carry code.
//
// Players download the ruleset as one zip archive. The archive is built
// deterministically, so the same files always give the same SHA-256,
// which the launcher and every lobby peer compare.
package ruleset

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// Format is the only ruleset format this server reads.
const Format = "libretroopers-ruleset/1"

// Limits on what a ruleset folder may contain.
const (
	MaxFiles     = 1024
	MaxFileBytes = 8 << 20
	MaxBytes     = 64 << 20
)

// AllowedExtensions are the file types a ruleset may contain.
var AllowedExtensions = []string{".json", ".md", ".txt", ".png", ".jpg", ".jpeg", ".webp"}

// ImageTypes maps the image extensions a ruleset may contain to their
// media types.
var ImageTypes = map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".webp": "image/webp"}

// Ruleset is a loaded, validated ruleset.
type Ruleset struct {
	Info         Info
	Factions     []Faction
	Biomes       []Biome
	Sectors      []Sector
	Planets      []Planet
	SupplyLines  [][2]string
	Difficulties []Difficulty
	MissionTypes []MissionType
	// Map is galaxy.json's map section, as written.
	Map MapSettings

	// Archive is the zip players download, and SHA256 its hex digest.
	Archive []byte
	SHA256  string
	// Files are the ruleset's files by slash-separated path, as loaded.
	// Treat them as read-only.
	Files map[string][]byte

	factions     map[string]*Faction
	planets      map[string]*Planet
	missionTypes map[string]*MissionType

	layoutOnce sync.Once
	layout     *Layout
}

// Info is ruleset.json.
type Info struct {
	Format      string   `json:"format"`
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Description string   `json:"description,omitempty"`
	Authors     []string `json:"authors,omitempty"`
	License     string   `json:"license,omitempty"`
	SquadSize   int      `json:"squad_size,omitempty"`
}

// Faction kinds.
const (
	KindPlayer = "player"
	KindEnemy  = "enemy"
)

// Faction is one entry in factions.json.
type Faction struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Kind        string  `json:"kind"`
	Aggression  float64 `json:"aggression,omitempty"`
	Color       string  `json:"color,omitempty"`
	Description string  `json:"description,omitempty"`
}

// Biome is one entry in galaxy.json's biomes.
type Biome struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Color       string `json:"color,omitempty"`
}

// Sector is one entry in galaxy.json's sectors.
type Sector struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// LabelPosition places the sector's name on the map.
	LabelPosition *Position `json:"label_position,omitempty"`
	// Border is a hand-drawn territory, in place of the computed one.
	Border []Position `json:"border,omitempty"`
}

// Position is a point on the galaxy map.
type Position struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Planet is one entry in galaxy.json's planets.
type Planet struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Sector       string   `json:"sector"`
	Biome        string   `json:"biome"`
	Position     Position `json:"position"`
	Owner        string   `json:"owner"`
	Liberation   *float64 `json:"liberation,omitempty"`
	Resistance   float64  `json:"resistance,omitempty"`
	MissionTypes []string `json:"mission_types"`
	Description  string   `json:"description,omitempty"`
	// Size scales the planet on the map; 0 means 1.
	Size float64 `json:"size,omitempty"`
	// Hidden planets are left off the public map and war state.
	Hidden bool `json:"hidden,omitempty"`
}

// MapSettings is galaxy.json's map section. Every field is optional;
// Layout fills in the defaults.
type MapSettings struct {
	Bounds          *Rect          `json:"bounds,omitempty"`
	Background      *MapBackground `json:"background,omitempty"`
	Grid            *MapGrid       `json:"grid,omitempty"`
	PlanetScale     float64        `json:"planet_scale,omitempty"`
	TerritoryRadius float64        `json:"territory_radius,omitempty"`
	Layers          *MapLayers     `json:"layers,omitempty"`
	View            *MapView       `json:"view,omitempty"`
	MaxZoom         float64        `json:"max_zoom,omitempty"`
	Colors          *MapColors     `json:"colors,omitempty"`
	// TerritoryOpacity is how strongly sector colors tint the map.
	TerritoryOpacity *float64 `json:"territory_opacity,omitempty"`
	// Style is how the web map draws sectors; "" means classic.
	Style string `json:"style,omitempty"`
	// TerritoryRounding and TerritoryGap override the style's: how much
	// sectors' corners are rounded, and the space between neighbors.
	TerritoryRounding *float64 `json:"territory_rounding,omitempty"`
	TerritoryGap      *float64 `json:"territory_gap,omitempty"`
}

// MapColors are the map's colors as #rrggbb. Empty ones follow the
// website's theme, or for liberation the players' faction.
type MapColors struct {
	SupplyLines  string `json:"supply_lines,omitempty"`
	Borders      string `json:"borders,omitempty"`
	SectorLabels string `json:"sector_labels,omitempty"`
	Liberation   string `json:"liberation,omitempty"`
	Attack       string `json:"attack,omitempty"`
	Selection    string `json:"selection,omitempty"`
}

// Rect is an area of the map.
type Rect struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// MapBackground is what the map is drawn on.
type MapBackground struct {
	Color string `json:"color,omitempty"`
	// Image is the path of an image file in the ruleset.
	Image        string   `json:"image,omitempty"`
	ImageOpacity *float64 `json:"image_opacity,omitempty"`
}

// MapGrid draws grid lines every Spacing map units.
type MapGrid struct {
	Spacing float64 `json:"spacing"`
}

// MapLayers says which layers show when the map opens. Nil means the
// default.
type MapLayers struct {
	Sectors      *bool `json:"sectors,omitempty"`
	SectorLabels *bool `json:"sector_labels,omitempty"`
	SupplyLines  *bool `json:"supply_lines,omitempty"`
	PlanetLabels *bool `json:"planet_labels,omitempty"`
	Liberation   *bool `json:"liberation,omitempty"`
	Grid         *bool `json:"grid,omitempty"`
}

// MapView is where the map opens: zoom 1 shows all of the bounds.
type MapView struct {
	Center Position `json:"center"`
	Zoom   float64  `json:"zoom"`
}

// Difficulty is one entry in missions.json's difficulties.
type Difficulty struct {
	Level                  int     `json:"level"`
	Name                   string  `json:"name"`
	ContributionMultiplier float64 `json:"contribution_multiplier"`
	Description            string  `json:"description,omitempty"`
}

// MissionType is one entry in missions.json's mission_types.
type MissionType struct {
	ID                 string           `json:"id"`
	Name               string           `json:"name"`
	BaseContribution   float64          `json:"base_contribution"`
	MinDurationSeconds int              `json:"min_duration_seconds"`
	Objectives         []Objective      `json:"objectives"`
	MaxKills           map[string][]int `json:"max_kills"`
	Description        string           `json:"description,omitempty"`
}

// Objective is one objective of a mission type.
type Objective struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// Load reads and validates the ruleset in dir.
func Load(dir string) (*Ruleset, error) {
	files, err := readFiles(dir)
	if err != nil {
		return nil, err
	}
	rs, err := Parse(files)
	if err != nil {
		return nil, fmt.Errorf("ruleset %s: %w", dir, err)
	}
	return rs, nil
}

// readFiles returns every file in dir keyed by its slash-separated path
// relative to dir, enforcing the type and size limits.
func readFiles(dir string) (map[string][]byte, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("ruleset: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("ruleset: %s is not a folder", dir)
	}

	files := map[string][]byte{}
	var total int64
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel != "." && strings.HasPrefix(path.Base(rel), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil // hidden files such as .gitkeep are not part of the ruleset
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s: only regular files are allowed", rel)
		}
		if !allowedExtension(rel) {
			return fmt.Errorf("%s: file type not allowed in a ruleset (allowed: %s)", rel, strings.Join(AllowedExtensions, ", "))
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		if fi.Size() > MaxFileBytes {
			return fmt.Errorf("%s: larger than %d bytes", rel, MaxFileBytes)
		}
		total += fi.Size()
		if total > MaxBytes {
			return fmt.Errorf("ruleset larger than %d bytes", MaxBytes)
		}
		if len(files) >= MaxFiles {
			return fmt.Errorf("ruleset has more than %d files", MaxFiles)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		files[rel] = data
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("ruleset %s: %w", dir, err)
	}
	return files, nil
}

func allowedExtension(name string) bool {
	ext := strings.ToLower(path.Ext(name))
	for _, a := range AllowedExtensions {
		if ext == a {
			return true
		}
	}
	return false
}

// Faction returns the faction with the given ID.
func (rs *Ruleset) Faction(id string) (*Faction, bool) {
	f, ok := rs.factions[id]
	return f, ok
}

// PlayerFaction returns the player faction.
func (rs *Ruleset) PlayerFaction() *Faction {
	for i := range rs.Factions {
		if rs.Factions[i].Kind == KindPlayer {
			return &rs.Factions[i]
		}
	}
	return nil // unreachable: validation requires exactly one
}

// Planet returns the planet with the given ID.
func (rs *Ruleset) Planet(id string) (*Planet, bool) {
	p, ok := rs.planets[id]
	return p, ok
}

// MissionType returns the mission type with the given ID.
func (rs *Ruleset) MissionType(id string) (*MissionType, bool) {
	m, ok := rs.missionTypes[id]
	return m, ok
}

// StartingLiberation is the planet's liberation when a galaxy starts.
func (rs *Ruleset) StartingLiberation(p *Planet) float64 {
	if p.Liberation != nil {
		return *p.Liberation
	}
	if f, ok := rs.factions[p.Owner]; ok && f.Kind == KindPlayer {
		return 100
	}
	return 0
}

// FileName is the archive's download name.
func (rs *Ruleset) FileName() string {
	return rs.Info.Version + ".zip"
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
