package ruleset

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// ErrNotFound means an edit named an ID the ruleset doesn't have.
var ErrNotFound = errors.New("not found")

// InUseError means something can't be deleted because other entries
// still refer to it.
type InUseError struct {
	What, ID string
	UsedBy   []string
}

func (e *InUseError) Error() string {
	return fmt.Sprintf("%s %q is still used by %s", e.What, e.ID, strings.Join(e.UsedBy, ", "))
}

// object is a JSON object whose values are kept as raw JSON, so fields
// this server doesn't model (such as "client") survive an edit.
type object map[string]json.RawMessage

// Doc is an editable copy of a ruleset. Edits change galaxy.json,
// factions.json (only when a faction is edited) and ruleset.json's
// version; every other file is kept byte for byte.
// Build checks the result exactly like a ruleset loaded from disk.
type Doc struct {
	files map[string][]byte
	info  object
	// top holds galaxy.json's top-level keys other than the four lists.
	top         object
	biomes      []object
	sectors     []object
	planets     []object
	supplyLines [][2]string
	// factionsTop holds factions.json's keys other than the list.
	factionsTop     object
	factions        []object
	factionsChanged bool
}

// Edit starts an edit of rs.
func (rs *Ruleset) Edit() (*Doc, error) {
	d := &Doc{files: make(map[string][]byte, len(rs.Files))}
	for name, data := range rs.Files {
		d.files[name] = data
	}
	if err := json.Unmarshal(rs.Files["ruleset.json"], &d.info); err != nil {
		return nil, fmt.Errorf("ruleset.json: %w", err)
	}
	var g struct {
		Biomes      []object    `json:"biomes"`
		Sectors     []object    `json:"sectors"`
		Planets     []object    `json:"planets"`
		SupplyLines [][2]string `json:"supply_lines"`
	}
	if err := json.Unmarshal(rs.Files["galaxy.json"], &g); err != nil {
		return nil, fmt.Errorf("galaxy.json: %w", err)
	}
	if err := json.Unmarshal(rs.Files["galaxy.json"], &d.top); err != nil {
		return nil, fmt.Errorf("galaxy.json: %w", err)
	}
	for _, k := range []string{"biomes", "sectors", "planets", "supply_lines"} {
		delete(d.top, k)
	}
	d.biomes, d.sectors, d.planets, d.supplyLines = g.Biomes, g.Sectors, g.Planets, g.SupplyLines

	var f struct {
		Factions []object `json:"factions"`
	}
	if err := json.Unmarshal(rs.Files["factions.json"], &f); err != nil {
		return nil, fmt.Errorf("factions.json: %w", err)
	}
	if err := json.Unmarshal(rs.Files["factions.json"], &d.factionsTop); err != nil {
		return nil, fmt.Errorf("factions.json: %w", err)
	}
	delete(d.factionsTop, "factions")
	d.factions = f.Factions
	return d, nil
}

// PutFaction adds a faction or replaces an existing one's definition, and
// reports whether it was new. Its ID can't change: the war stores it.
func (d *Doc) PutFaction(f Faction) (created bool) {
	i := indexOf(d.factions, f.ID)
	entry := object{}
	if i >= 0 {
		entry = d.factions[i]
	}
	entry["id"] = mustJSON(f.ID)
	entry["name"] = mustJSON(f.Name)
	entry["kind"] = mustJSON(f.Kind)
	setOptional(entry, "aggression", f.Aggression, f.Kind != KindEnemy || f.Aggression == 0)
	setOptional(entry, "color", f.Color, f.Color == "")
	setOptional(entry, "description", f.Description, f.Description == "")
	if i < 0 {
		d.factions = append(d.factions, entry)
	}
	d.factionsChanged = true
	return i < 0
}

// DeleteFaction removes a faction that no planet starts with and no
// mission type names.
func (d *Doc) DeleteFaction(id string) error {
	i := indexOf(d.factions, id)
	if i < 0 {
		return ErrNotFound
	}
	var users []string
	for _, p := range d.planets {
		if field(p, "owner") == id {
			users = append(users, "planet "+field(p, "id"))
		}
	}
	var missions struct {
		MissionTypes []struct {
			ID       string                     `json:"id"`
			MaxKills map[string]json.RawMessage `json:"max_kills"`
		} `json:"mission_types"`
	}
	if err := json.Unmarshal(d.files["missions.json"], &missions); err == nil {
		for _, m := range missions.MissionTypes {
			if _, ok := m.MaxKills[id]; ok {
				users = append(users, "mission type "+m.ID)
			}
		}
	}
	if len(users) > 0 {
		return &InUseError{What: "faction", ID: id, UsedBy: users}
	}
	d.factions = slices.Delete(d.factions, i, i+1)
	d.factionsChanged = true
	return nil
}

// SetVersion sets ruleset.json's version.
func (d *Doc) SetVersion(v string) {
	d.info["version"] = mustJSON(v)
}

// PlanetDef is a planet's definition in the ruleset. For a planet the
// galaxy already has, Owner and Liberation are only its starting state:
// the war keeps the current owner and liberation.
type PlanetDef struct {
	Planet
	// Links lists the planets this one has supply lines to. Nil leaves
	// the planet's supply lines as they are.
	Links []string
}

// PutPlanet adds a planet or replaces an existing one's definition, and
// reports whether it was new.
func (d *Doc) PutPlanet(p PlanetDef) (created bool, err error) {
	i := indexOf(d.planets, p.ID)
	created = i < 0
	entry := object{}
	if !created {
		entry = d.planets[i]
	}
	entry["id"] = mustJSON(p.ID)
	entry["name"] = mustJSON(p.Name)
	entry["sector"] = mustJSON(p.Sector)
	entry["biome"] = mustJSON(p.Biome)
	entry["position"] = mustJSON(p.Position)
	entry["owner"] = mustJSON(p.Owner)
	setOptional(entry, "liberation", p.Liberation, p.Liberation == nil)
	setOptional(entry, "resistance", p.Resistance, p.Resistance == 0)
	missionTypes := p.MissionTypes
	if missionTypes == nil {
		missionTypes = []string{}
	}
	entry["mission_types"] = mustJSON(missionTypes)
	setOptional(entry, "description", p.Description, p.Description == "")
	setOptional(entry, "size", p.Size, p.Size == 0 || p.Size == 1)
	setOptional(entry, "hidden", p.Hidden, !p.Hidden)
	if created {
		d.planets = append(d.planets, entry)
	}

	if p.Links != nil {
		lines := d.supplyLines[:0:0]
		for _, l := range d.supplyLines {
			if l[0] != p.ID && l[1] != p.ID {
				lines = append(lines, l)
			}
		}
		seen := map[string]bool{}
		for _, other := range p.Links {
			if !seen[other] {
				seen[other] = true
				lines = append(lines, [2]string{p.ID, other})
			}
		}
		d.supplyLines = lines
	}
	return created, nil
}

// DeletePlanet removes a planet and its supply lines.
func (d *Doc) DeletePlanet(id string) error {
	i := indexOf(d.planets, id)
	if i < 0 {
		return ErrNotFound
	}
	d.planets = slices.Delete(d.planets, i, i+1)
	d.supplyLines = slices.DeleteFunc(d.supplyLines, func(l [2]string) bool { return l[0] == id || l[1] == id })
	return nil
}

// PutSector adds a sector or replaces an existing one's definition, and
// reports whether it was new.
func (d *Doc) PutSector(s Sector) (created bool) {
	entry, created := putNamed(&d.sectors, s.ID, s.Name, s.Description)
	// Sectors take the color of the faction holding most of their planets;
	// rulesets from before that may still set one.
	delete(entry, "color")
	setOptional(entry, "label_position", s.LabelPosition, s.LabelPosition == nil)
	setOptional(entry, "border", s.Border, len(s.Border) == 0)
	return created
}

// DeleteSector removes a sector that no planet is in.
func (d *Doc) DeleteSector(id string) error {
	return d.deleteNamed(&d.sectors, "sector", "sector", id)
}

// PutBiome adds a biome or replaces an existing one's definition, and
// reports whether it was new.
func (d *Doc) PutBiome(b Biome) (created bool) {
	entry, created := putNamed(&d.biomes, b.ID, b.Name, b.Description)
	setOptional(entry, "color", b.Color, b.Color == "")
	return created
}

// Map returns galaxy.json's map section as it stands in the edit.
func (d *Doc) Map() (MapSettings, error) {
	var m MapSettings
	if raw, ok := d.top["map"]; ok {
		if err := json.Unmarshal(raw, &m); err != nil {
			return MapSettings{}, fmt.Errorf("galaxy.json map: %w", err)
		}
	}
	return m, nil
}

// SetMap replaces galaxy.json's map section.
func (d *Doc) SetMap(m MapSettings) {
	raw := mustJSON(m)
	if string(raw) == "{}" {
		delete(d.top, "map")
		return
	}
	d.top["map"] = raw
}

// SetFile adds or replaces a file other than the four the editor
// writes, such as an image. Build checks it like any other.
func (d *Doc) SetFile(name string, data []byte) {
	d.files[name] = data
}

// RemoveFile removes a file. Removing one that isn't there does nothing.
func (d *Doc) RemoveFile(name string) {
	delete(d.files, name)
}

// HasFile reports whether the edit has a file of that name.
func (d *Doc) HasFile(name string) bool {
	_, ok := d.files[name]
	return ok
}

// DeleteBiome removes a biome that no planet uses.
func (d *Doc) DeleteBiome(id string) error {
	return d.deleteNamed(&d.biomes, "biome", "biome", id)
}

func putNamed(list *[]object, id, name, description string) (object, bool) {
	i := indexOf(*list, id)
	entry := object{}
	if i >= 0 {
		entry = (*list)[i]
	}
	entry["id"] = mustJSON(id)
	entry["name"] = mustJSON(name)
	setOptional(entry, "description", description, description == "")
	if i < 0 {
		*list = append(*list, entry)
	}
	return entry, i < 0
}

func (d *Doc) deleteNamed(list *[]object, what, planetField, id string) error {
	i := indexOf(*list, id)
	if i < 0 {
		return ErrNotFound
	}
	var users []string
	for _, p := range d.planets {
		if field(p, planetField) == id {
			users = append(users, field(p, "id"))
		}
	}
	if len(users) > 0 {
		return &InUseError{What: what, ID: id, UsedBy: users}
	}
	*list = slices.Delete(*list, i, i+1)
	return nil
}

// Build encodes the edited files and loads them as a ruleset, checking
// them like any other. The result's archive and hash reflect the edit.
func (d *Doc) Build() (*Ruleset, error) {
	files := make(map[string][]byte, len(d.files))
	for name, data := range d.files {
		files[name] = data
	}
	files["ruleset.json"] = encodeInfo(d.info)
	files["galaxy.json"] = d.encodeGalaxy()
	if d.factionsChanged {
		files["factions.json"] = d.encodeFactions()
	}
	return Parse(files)
}

// Key orders for the files the editor writes. Keys not listed follow,
// sorted.
var (
	infoOrder    = []string{"$schema", "format", "id", "name", "version", "description", "authors", "license", "squad_size"}
	entryOrder   = []string{"id", "name", "sector", "biome", "position", "owner", "liberation", "resistance", "mission_types", "size", "hidden", "color", "label_position", "border", "description"}
	galaxyLists  = []string{"biomes", "sectors", "planets"}
	factionOrder = []string{"id", "name", "kind", "aggression", "color", "description"}
)

func encodeInfo(info object) []byte {
	var b bytes.Buffer
	b.WriteString("{\n")
	keys := orderedKeys(info, infoOrder)
	for i, k := range keys {
		fmt.Fprintf(&b, "  %s: %s", mustJSON(k), compact(info[k]))
		if i < len(keys)-1 {
			b.WriteByte(',')
		}
		b.WriteByte('\n')
	}
	b.WriteString("}\n")
	return b.Bytes()
}

// encodeGalaxy writes galaxy.json with one entry per line, which keeps
// diffs between versions readable.
func (d *Doc) encodeGalaxy() []byte {
	var b bytes.Buffer
	b.WriteString("{\n")
	for _, k := range orderedKeys(d.top, nil) {
		fmt.Fprintf(&b, "  %s: %s,\n", mustJSON(k), compact(d.top[k]))
	}
	lists := map[string][]object{"biomes": d.biomes, "sectors": d.sectors, "planets": d.planets}
	for _, name := range galaxyLists {
		fmt.Fprintf(&b, "  %q: [", name)
		for i, e := range lists[name] {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString("\n    ")
			b.Write(encodeObject(e, entryOrder))
		}
		if len(lists[name]) > 0 {
			b.WriteString("\n  ")
		}
		b.WriteString("],\n")
	}
	b.WriteString(`  "supply_lines": [`)
	for i, l := range d.supplyLines {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "\n    [%s, %s]", mustJSON(l[0]), mustJSON(l[1]))
	}
	if len(d.supplyLines) > 0 {
		b.WriteString("\n  ")
	}
	b.WriteString("]\n}\n")
	return b.Bytes()
}

// encodeFactions writes factions.json with one faction per line.
func (d *Doc) encodeFactions() []byte {
	var b bytes.Buffer
	b.WriteString("{\n")
	for _, k := range orderedKeys(d.factionsTop, nil) {
		fmt.Fprintf(&b, "  %s: %s,\n", mustJSON(k), compact(d.factionsTop[k]))
	}
	b.WriteString(`  "factions": [`)
	for i, e := range d.factions {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString("\n    ")
		b.Write(encodeObject(e, factionOrder))
	}
	if len(d.factions) > 0 {
		b.WriteString("\n  ")
	}
	b.WriteString("]\n}\n")
	return b.Bytes()
}

func encodeObject(o object, order []string) []byte {
	var b bytes.Buffer
	b.WriteString("{ ")
	for i, k := range orderedKeys(o, order) {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "%s: %s", mustJSON(k), compactSpaced(o[k]))
	}
	b.WriteString(" }")
	return b.Bytes()
}

func orderedKeys(o object, order []string) []string {
	keys := make([]string, 0, len(o))
	for _, k := range order {
		if _, ok := o[k]; ok {
			keys = append(keys, k)
		}
	}
	var rest []string
	for k := range o {
		if !slices.Contains(order, k) {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	return append(keys, rest...)
}

func compact(raw json.RawMessage) []byte {
	var b bytes.Buffer
	if err := json.Compact(&b, raw); err != nil {
		return raw // already validated JSON; unreachable
	}
	return b.Bytes()
}

// compactSpaced is compact JSON with a space after commas and colons,
// matching how the example ruleset is written.
func compactSpaced(raw json.RawMessage) []byte {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return raw
	}
	switch v.(type) {
	case map[string]any, []any:
	default:
		return compact(raw)
	}
	out := compact(raw)
	var b bytes.Buffer
	inString, escaped := false, false
	for _, c := range out {
		b.WriteByte(c)
		switch {
		case escaped:
			escaped = false
		case inString && c == '\\':
			escaped = true
		case c == '"':
			inString = !inString
		case !inString && (c == ',' || c == ':'):
			b.WriteByte(' ')
		}
	}
	return b.Bytes()
}

func indexOf(list []object, id string) int {
	for i, e := range list {
		if field(e, "id") == id {
			return i
		}
	}
	return -1
}

func field(o object, key string) string {
	var s string
	_ = json.Unmarshal(o[key], &s)
	return s
}

func setOptional(o object, key string, v any, empty bool) {
	if empty {
		delete(o, key)
		return
	}
	o[key] = mustJSON(v)
}

func mustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // only called with plain values
	}
	return b
}
