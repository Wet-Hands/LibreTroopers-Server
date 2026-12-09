package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/roles"
	"github.com/wet-hands/libretroopers-server/internal/ruleset"
)

// backgroundPath is where GMs upload the map's background image. Its
// body may be as large as a ruleset file.
const backgroundPath = "/api/v1/admin/galaxy/map/background"

// backgroundPrefix names the background images the admin panel saves in
// the ruleset, so it only ever replaces or removes its own.
const backgroundPrefix = "map/background."

// GetWarMap implements ServerInterface.
func (s *Server) GetWarMap(w http.ResponseWriter, r *http.Request) {
	m, err := s.encodedMap()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("ETag", m.etag)
	w.Header().Set("Cache-Control", "no-cache")
	if r.Header.Get("If-None-Match") == m.etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(m.body)
}

// encodedMap is the map as GetWarMap sends it. Its ETag is a hash of
// the body itself, not of the ruleset, so a browser never keeps a map
// cached from an older server that sent it in another shape.
type encodedMap struct {
	rs   *ruleset.Ruleset
	body []byte
	etag string
}

// encodedMap encodes the current ruleset's map once, and reuses it until
// the ruleset changes.
func (s *Server) encodedMap() (*encodedMap, error) {
	rs := s.deps.War.Ruleset()
	if m := s.mapCache.Load(); m != nil && m.rs == rs {
		return m, nil
	}
	body, err := json.Marshal(mapLayout(rs))
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(body)
	m := &encodedMap{rs: rs, body: body, etag: `"map-` + hex.EncodeToString(sum[:12]) + `"`}
	s.mapCache.Store(m)
	return m, nil
}

func mapLayout(rs *ruleset.Ruleset) MapLayout {
	l := rs.Layout()
	out := MapLayout{
		RulesetVersion:    rs.Info.Version,
		Bounds:            MapRect{X: l.Bounds.X, Y: l.Bounds.Y, Width: l.Bounds.Width, Height: l.Bounds.Height},
		Background:        MapBackground{Color: optional(l.Background.Color), ImageOpacity: l.Background.ImageOpacity},
		TerritoryOpacity:  l.TerritoryOpacity,
		Style:             MapStyle(l.Style),
		TerritoryRounding: l.TerritoryRounding,
		TerritoryGap:      l.TerritoryGap,
		Colors: MapColors{
			SupplyLines: optional(l.Colors.SupplyLines), Borders: optional(l.Colors.Borders), SectorLabels: optional(l.Colors.SectorLabels),
			Liberation: optional(l.Colors.Liberation), Attack: optional(l.Colors.Attack), Selection: optional(l.Colors.Selection),
		},
		GridSpacing:     l.GridSpacing,
		PlanetScale:     l.PlanetScale,
		TerritoryRadius: l.TerritoryRadius,
		Layers: MapLayers{
			Sectors: l.Layers.Sectors, SectorLabels: l.Layers.SectorLabels, SupplyLines: l.Layers.SupplyLines,
			PlanetLabels: l.Layers.PlanetLabels, Liberation: l.Layers.Liberation, Grid: l.Layers.Grid,
		},
		View:        MapStartView{Center: Position{X: l.View.Center.X, Y: l.View.Center.Y}, Zoom: l.View.Zoom},
		MaxZoom:     l.MaxZoom,
		Sectors:     make([]SectorTerritory, len(l.Sectors)),
		PlanetEdges: make([]PlanetEdge, len(l.PlanetEdges)),
	}
	for i, e := range l.PlanetEdges {
		out.PlanetEdges[i] = PlanetEdge{
			Planets: []string{e.Planets[0], e.Planets[1]},
			Line:    []float64{e.Line[0].X, e.Line[0].Y, e.Line[1].X, e.Line[1].Y},
		}
	}
	if l.Background.Image != "" {
		u := "/api/v1/war/map/background?v=" + rs.SHA256[:16]
		out.Background.ImageUrl = &u
	}
	for i, sec := range l.Sectors {
		t := SectorTerritory{
			Id:            sec.ID,
			LabelPosition: Position{X: sec.Label.X, Y: sec.Label.Y},
			Drawn:         sec.Drawn,
			Cells:         make([][]MapPoint, len(sec.Cells)),
			CellPlanets:   sec.CellPlanets,
			Borders:       make([][]float64, len(sec.Borders)),
			Outline:       mapRings(sec.Outline),
			Areas:         make([]PlanetArea, len(sec.Areas)),
		}
		for j, a := range sec.Areas {
			t.Areas[j] = PlanetArea{Planet: a.Planet, Rings: mapRings(a.Rings)}
		}
		for j, c := range sec.Cells {
			t.Cells[j] = make([]MapPoint, len(c))
			for k, p := range c {
				t.Cells[j][k] = MapPoint{p.X, p.Y}
			}
		}
		for j, b := range sec.Borders {
			t.Borders[j] = []float64{b[0].X, b[0].Y, b[1].X, b[1].Y}
		}
		out.Sectors[i] = t
	}
	return out
}

func mapRings(rings [][]ruleset.Position) [][]MapPoint {
	out := make([][]MapPoint, len(rings))
	for i, r := range rings {
		out[i] = make([]MapPoint, len(r))
		for j, p := range r {
			out[i][j] = MapPoint{p.X, p.Y}
		}
	}
	return out
}

// GetWarMapBackground implements ServerInterface.
func (s *Server) GetWarMapBackground(w http.ResponseWriter, r *http.Request) {
	rs := s.deps.War.Ruleset()
	img := rs.BackgroundImage()
	if img == "" {
		writeError(w, http.StatusNotFound, "not_found", "the map has no background image")
		return
	}
	w.Header().Set("Content-Type", ruleset.ImageTypes[strings.ToLower(path.Ext(img))])
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("ETag", `"bg-`+rs.SHA256+`"`)
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, path.Base(img), time.Time{}, bytes.NewReader(rs.Files[img]))
}

// AdminPutMap implements ServerInterface.
func (s *Server) AdminPutMap(w http.ResponseWriter, r *http.Request) {
	p, _, ok := s.require(w, r, roles.ManageGalaxy)
	if !ok {
		return
	}
	var req MapSettings
	if !s.decode(w, r, &req) {
		return
	}
	var settings ruleset.MapSettings
	if err := convertJSON(req, &settings); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	s.editGalaxy(w, r, p, "ruleset.map.put", nil, func(d *ruleset.Doc) error {
		current, err := d.Map()
		if err != nil {
			return err
		}
		// The image only changes through the background endpoint.
		image := ""
		if current.Background != nil {
			image = current.Background.Image
		}
		if settings.Background == nil && image != "" {
			settings.Background = &ruleset.MapBackground{}
		}
		if settings.Background != nil {
			settings.Background.Image = image
		}
		d.SetMap(settings)
		return nil
	})
}

// AdminPutMapBackground implements ServerInterface.
func (s *Server) AdminPutMapBackground(w http.ResponseWriter, r *http.Request) {
	p, _, ok := s.require(w, r, roles.ManageGalaxy)
	if !ok {
		return
	}
	data, err := io.ReadAll(r.Body)
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		writeError(w, http.StatusRequestEntityTooLarge, "too_large", "the image is larger than 8 MiB")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "can't read the image: "+err.Error())
		return
	}
	ext := imageExtension(data)
	if ext == "" {
		writeError(w, http.StatusBadRequest, "invalid_image", "the image must be a PNG, JPEG or WebP file")
		return
	}
	name := backgroundPrefix + ext
	details := map[string]any{"file": name, "bytes": len(data)}
	s.editGalaxy(w, r, p, "ruleset.map.background.put", details, func(d *ruleset.Doc) error {
		m, err := d.Map()
		if err != nil {
			return err
		}
		if m.Background == nil {
			m.Background = &ruleset.MapBackground{}
		}
		if old := m.Background.Image; strings.HasPrefix(old, backgroundPrefix) && old != name {
			d.RemoveFile(old)
		}
		m.Background.Image = name
		d.SetFile(name, data)
		d.SetMap(m)
		return nil
	})
}

// AdminDeleteMapBackground implements ServerInterface.
func (s *Server) AdminDeleteMapBackground(w http.ResponseWriter, r *http.Request) {
	p, _, ok := s.require(w, r, roles.ManageGalaxy)
	if !ok {
		return
	}
	s.editGalaxy(w, r, p, "ruleset.map.background.delete", nil, func(d *ruleset.Doc) error {
		m, err := d.Map()
		if err != nil {
			return err
		}
		if m.Background == nil || m.Background.Image == "" {
			return nil
		}
		if strings.HasPrefix(m.Background.Image, backgroundPrefix) {
			d.RemoveFile(m.Background.Image)
		}
		m.Background.Image = ""
		if *m.Background == (ruleset.MapBackground{}) {
			m.Background = nil
		}
		d.SetMap(m)
		return nil
	})
}

// imageExtension names the image type of data, or "" if it isn't a
// PNG, JPEG or WebP image.
func imageExtension(data []byte) string {
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return "png"
	case bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}):
		return "jpg"
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return "webp"
	}
	return ""
}

// convertJSON copies src into dst through JSON, for types that share a
// JSON shape, such as an API type and the ruleset's.
func convertJSON(src, dst any) error {
	raw, err := json.Marshal(src)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}

// mapSettings is the ruleset's map section in the API's shape.
func mapSettings(m ruleset.MapSettings) MapSettings {
	var out MapSettings
	_ = convertJSON(m, &out) // same JSON shape; can't fail
	return out
}
