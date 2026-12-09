package ruleset

import (
	"math"
	"sort"
	"strconv"
)

// Layout is the galaxy map with every default filled in and each
// sector's territory worked out. It depends only on the ruleset, so it
// is computed once per ruleset, the first time it's asked for. Hidden
// planets take no part in it.
type Layout struct {
	Bounds          Rect
	Background      LayoutBackground
	GridSpacing     float64 // 0 means no grid
	PlanetScale     float64
	TerritoryRadius float64
	// TerritoryOpacity is how strongly sector colors tint the map.
	TerritoryOpacity float64
	// Style is how the web map draws sectors: one of Styles.
	Style string
	// TerritoryRounding rounds the corners of each sector's Outline, and
	// TerritoryGap is the space left between neighboring sectors, both
	// in map units.
	TerritoryRounding, TerritoryGap float64
	Colors                          MapColors
	Layers                          LayoutLayers
	View                            MapView
	MaxZoom                         float64
	// Sectors are in the ruleset's order.
	Sectors []SectorLayout
	// PlanetEdges are where neighboring planets' cells meet.
	PlanetEdges []PlanetEdge
}

// LayoutBackground is the map's background with defaults filled in.
type LayoutBackground struct {
	Color        string // "" follows the website's background
	Image        string // a path in Files, or ""
	ImageOpacity float64
}

// LayoutLayers says which layers show when the map opens.
type LayoutLayers struct {
	Sectors, SectorLabels, SupplyLines, PlanetLabels, Liberation, Grid bool
}

// SectorLayout is one sector's territory on the map.
type SectorLayout struct {
	ID    string
	Label Position
	// Drawn is true when a GM drew the territory by hand.
	Drawn bool
	// Cells are convex polygons that together make up the territory:
	// one per planet, or the hand-drawn border.
	Cells [][]Position
	// CellPlanets says whose each cell is, in the order of Cells: a
	// planet's ID, or "" for a hand-drawn border.
	CellPlanets []string
	// Borders are the edges of the territory that face another sector or
	// empty space. An edge two sectors share is listed once.
	Borders [][2]Position
	// Outline is the territory with its corners rounded and pulled in
	// from its neighbors' by the gap, as rings to fill with the even-odd
	// rule.
	Outline [][]Position
	// Areas split the outline between the sector's planets.
	Areas []PlanetArea
}

// Map defaults.
const (
	DefaultBackground       = "" // the website's background
	DefaultMaxZoom          = 6
	DefaultTerritoryOpacity = 0.17
	circleSides             = 32
)

// Layout returns the map layout, computing it on first use.
func (rs *Ruleset) Layout() *Layout {
	rs.layoutOnce.Do(func() { rs.layout = computeLayout(rs) })
	return rs.layout
}

type site struct {
	id     string
	pos    Position
	sector int
	name   string
	size   float64
}

func computeLayout(rs *Ruleset) *Layout {
	m := rs.Map
	sectorIndex := make(map[string]int, len(rs.Sectors))
	for i, s := range rs.Sectors {
		sectorIndex[s.ID] = i
	}
	var sites []site
	for _, p := range rs.Planets {
		if !p.Hidden {
			size := p.Size
			if size == 0 {
				size = 1
			}
			sites = append(sites, site{p.ID, p.Position, sectorIndex[p.Sector], p.Name, size})
		}
	}

	l := &Layout{
		Background:  LayoutBackground{Color: DefaultBackground, ImageOpacity: 1},
		PlanetScale: 1,
		MaxZoom:     DefaultMaxZoom,
		Layers:      LayoutLayers{Sectors: true, SectorLabels: true, SupplyLines: true, PlanetLabels: true, Liberation: true},
	}
	if m.PlanetScale > 0 {
		l.PlanetScale = m.PlanetScale
	}
	if m.MaxZoom > 0 {
		l.MaxZoom = m.MaxZoom
	}
	l.Style = m.Style
	style, ok := Styles[l.Style]
	if !ok {
		l.Style, style = StyleClassic, Styles[StyleClassic]
	}
	l.TerritoryOpacity = style.Opacity
	if m.TerritoryOpacity != nil {
		l.TerritoryOpacity = *m.TerritoryOpacity
	}
	if m.Colors != nil {
		l.Colors = *m.Colors
	}
	if bg := m.Background; bg != nil {
		if bg.Color != "" {
			l.Background.Color = bg.Color
		}
		l.Background.Image = bg.Image
		if bg.ImageOpacity != nil {
			l.Background.ImageOpacity = *bg.ImageOpacity
		}
	}
	if m.Grid != nil {
		l.GridSpacing = m.Grid.Spacing
		l.Layers.Grid = true
	}
	if ly := m.Layers; ly != nil {
		set := func(dst *bool, v *bool) {
			if v != nil {
				*dst = *v
			}
		}
		set(&l.Layers.Sectors, ly.Sectors)
		set(&l.Layers.SectorLabels, ly.SectorLabels)
		set(&l.Layers.SupplyLines, ly.SupplyLines)
		set(&l.Layers.PlanetLabels, ly.PlanetLabels)
		set(&l.Layers.Liberation, ly.Liberation)
		set(&l.Layers.Grid, ly.Grid)
	}

	l.TerritoryRadius = m.TerritoryRadius
	if l.TerritoryRadius <= 0 {
		l.TerritoryRadius = defaultRadius(sites)
	}
	if m.Bounds != nil {
		l.Bounds = *m.Bounds
	} else {
		l.Bounds = fitBounds(rs, sites, l.TerritoryRadius)
	}
	l.View = MapView{Center: Position{X: l.Bounds.X + l.Bounds.Width/2, Y: l.Bounds.Y + l.Bounds.Height/2}, Zoom: 1}
	if m.View != nil {
		l.View = *m.View
		l.View.Zoom = math.Min(math.Max(l.View.Zoom, 1), l.MaxZoom)
	}

	// Coordinates keep about five significant digits of the map's size.
	q := math.Pow(10, math.Floor(math.Log10(math.Max(l.Bounds.Width, l.Bounds.Height)/1e4)))
	l.TerritoryRounding = style.Rounding * l.TerritoryRadius
	if m.TerritoryRounding != nil {
		l.TerritoryRounding = *m.TerritoryRounding
	}
	l.TerritoryGap = style.Gap * l.TerritoryRadius
	if m.TerritoryGap != nil {
		l.TerritoryGap = *m.TerritoryGap
	}
	var halves map[[2]int][2]Position
	l.Sectors, halves = territories(rs, sites, l.Bounds, l.TerritoryRadius, q)
	l.PlanetEdges = planetEdges(halves, sites, q)
	placeLabels(rs, l, sites, q)
	shapeSectors(rs, l, sites, q)
	return l
}

// defaultRadius is a little less than the usual distance between
// neighboring planets, so neighbors' territories meet and planets at
// the edge get a margin of about the same size.
func defaultRadius(sites []site) float64 {
	if len(sites) < 2 {
		return 50
	}
	nearest := make([]float64, 0, len(sites))
	for i, a := range sites {
		best := math.Inf(1)
		for j, b := range sites {
			if d := dist(a.pos, b.pos); i != j && d > 0 && d < best {
				best = d
			}
		}
		if !math.IsInf(best, 1) {
			nearest = append(nearest, best)
		}
	}
	if len(nearest) == 0 {
		return 50
	}
	sort.Float64s(nearest)
	return 0.85 * nearest[len(nearest)/2]
}

// fitBounds is the area around the planets and hand-drawn borders, with
// room for the territories.
func fitBounds(rs *Ruleset, sites []site, radius float64) Rect {
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	add := func(p Position) {
		minX, minY = math.Min(minX, p.X), math.Min(minY, p.Y)
		maxX, maxY = math.Max(maxX, p.X), math.Max(maxY, p.Y)
	}
	for _, s := range sites {
		add(s.pos)
	}
	for _, sec := range rs.Sectors {
		for _, p := range sec.Border {
			add(p)
		}
	}
	if math.IsInf(minX, 1) {
		return Rect{X: -100, Y: -100, Width: 200, Height: 200}
	}
	pad := math.Max(radius*1.1, 0.04*math.Max(maxX-minX, maxY-minY))
	return Rect{X: minX - pad, Y: minY - pad, Width: maxX - minX + 2*pad, Height: maxY - minY + 2*pad}
}

// territories gives each planet the part of the map nearer to it than to
// any other planet (its Voronoi cell), cut off at radius from the planet
// and at the bounds. A sector's territory is its planets' cells. It also
// gives, for each pair of sites whose cells touch, the edge of the
// first's cell that faces the second.
func territories(rs *Ruleset, sites []site, bounds Rect, radius, q float64) ([]SectorLayout, map[[2]int][2]Position) {
	out := make([]SectorLayout, len(rs.Sectors))
	halves := map[[2]int][2]Position{}
	for i, s := range rs.Sectors {
		out[i] = SectorLayout{ID: s.ID, Cells: [][]Position{}, CellPlanets: []string{}, Borders: [][2]Position{}}
		if len(s.Border) >= 3 {
			out[i].Drawn = true
			ring := roundAll(s.Border, q)
			out[i].Cells = append(out[i].Cells, ring)
			out[i].CellPlanets = append(out[i].CellPlanets, "")
			for k := range ring {
				out[i].Borders = append(out[i].Borders, [2]Position{ring[k], ring[(k+1)%len(ring)]})
			}
		}
	}

	for i, a := range sites {
		if out[a.sector].Drawn {
			continue
		}
		cell := cellOf(i, sites, bounds, radius)
		if len(cell) < 3 {
			continue
		}
		pts := make([]Position, len(cell))
		for k, v := range cell {
			pts[k] = round(v.p, q)
		}
		out[a.sector].Cells = append(out[a.sector].Cells, pts)
		out[a.sector].CellPlanets = append(out[a.sector].CellPlanets, a.id)
		for k, v := range cell {
			next := pts[(k+1)%len(pts)]
			if v.edge >= 0 && !out[sites[v.edge].sector].Drawn {
				halves[[2]int{i, v.edge}] = [2]Position{v.p, cell[(k+1)%len(cell)].p}
			}
			switch {
			case v.edge < 0:
				// Facing empty space.
			case sites[v.edge].sector == a.sector:
				continue // inside the sector
			case i > v.edge && !out[sites[v.edge].sector].Drawn:
				continue // the other planet's cell lists this edge
			}
			if pts[k] != next {
				out[a.sector].Borders = append(out[a.sector].Borders, [2]Position{pts[k], next})
			}
		}
	}

	return out, halves
}

// vertex is a polygon corner; edge names what the edge from it to the
// next corner lies on: a site's index for the line halfway to that site,
// or -1 for the bounds or the radius limit.
type vertex struct {
	p    Position
	edge int
}

func cellOf(i int, sites []site, bounds Rect, radius float64) []vertex {
	c := sites[i].pos
	poly := []vertex{
		{Position{bounds.X, bounds.Y}, -1},
		{Position{bounds.X + bounds.Width, bounds.Y}, -1},
		{Position{bounds.X + bounds.Width, bounds.Y + bounds.Height}, -1},
		{Position{bounds.X, bounds.Y + bounds.Height}, -1},
	}
	// The radius limit: a polygon drawn around the circle.
	for k := 0; k < circleSides && len(poly) >= 3; k++ {
		a := 2 * math.Pi * float64(k) / circleSides
		n := Position{math.Cos(a), math.Sin(a)}
		poly = clip(poly, n, n.X*c.X+n.Y*c.Y+radius, -1)
	}
	reach := 2 * radius / math.Cos(math.Pi/circleSides)
	for j, o := range sites {
		if len(poly) < 3 {
			break
		}
		if j == i {
			continue
		}
		d := Position{o.pos.X - c.X, o.pos.Y - c.Y}
		dd := math.Hypot(d.X, d.Y)
		if dd == 0 || dd > reach {
			continue
		}
		// Points nearer to c than to o: d·p <= (|o|² - |c|²) / 2.
		limit := (o.pos.X*o.pos.X + o.pos.Y*o.pos.Y - c.X*c.X - c.Y*c.Y) / 2
		poly = clip(poly, d, limit, j)
	}
	return poly
}

// clip keeps the part of a convex polygon where n·p <= limit. The new
// edge along the cut is tagged edge.
func clip(poly []vertex, n Position, limit float64, edge int) []vertex {
	scale := math.Hypot(n.X, n.Y)
	f := func(p Position) float64 { return (n.X*p.X + n.Y*p.Y - limit) / scale }
	const eps = 1e-9
	out := make([]vertex, 0, len(poly)+1)
	for k, a := range poly {
		b := poly[(k+1)%len(poly)]
		fa, fb := f(a.p), f(b.p)
		ain, bin := fa <= eps, fb <= eps
		if ain {
			out = append(out, a)
		}
		if ain != bin {
			t := fa / (fa - fb)
			cut := Position{a.p.X + t*(b.p.X-a.p.X), a.p.Y + t*(b.p.Y-a.p.Y)}
			if ain {
				out = append(out, vertex{cut, edge})
			} else {
				out = append(out, vertex{cut, a.edge})
			}
		}
	}
	// A corner that coincides with the one before it adds a zero-length
	// edge: drop it, keeping the tag of the edge that follows it.
	tol := 1e-9 * (1 + math.Abs(limit))
	same := func(a, b Position) bool { return math.Abs(a.X-b.X) <= tol && math.Abs(a.Y-b.Y) <= tol }
	kept := out[:0]
	for _, v := range out {
		if n := len(kept); n > 0 && same(kept[n-1].p, v.p) {
			kept[n-1].edge = v.edge
			continue
		}
		kept = append(kept, v)
	}
	for len(kept) > 1 && same(kept[len(kept)-1].p, kept[0].p) {
		kept = kept[:len(kept)-1]
	}
	return kept
}

// The sizes the web map draws at, as fractions of the larger side of the
// bounds, which labels are placed to fit around. They mirror
// GalaxyMap.svelte at zoom 1.
const (
	unitFrac         = 0.018 // a planet's radius at scale 1
	sectorFontUnits  = 1.25  // sector names' font size, in units
	sectorCharEm     = 0.86  // average uppercase letter plus spacing
	planetFontUnits  = 1.45  // planet names' font size
	planetCharEm     = 0.55  // average letter
	planetLabelUnits = 1.35  // planet names' baseline below the planet's edge
)

// box is an axis-aligned rectangle by its center and half sizes.
type box struct{ cx, cy, hw, hh float64 }

// gap is how far apart two boxes are; negative when they overlap, by how
// deep.
func (a box) gap(b box) float64 {
	gx := math.Abs(a.cx-b.cx) - a.hw - b.hw
	gy := math.Abs(a.cy-b.cy) - a.hh - b.hh
	if gx < 0 && gy < 0 {
		return math.Max(gx, gy)
	}
	return math.Hypot(math.Max(gx, 0), math.Max(gy, 0))
}

// placeLabels puts each sector's name where the GM placed it, or else in
// the open part of its territory that is furthest from planets, their
// names, supply lines and the territory's edges.
func placeLabels(rs *Ruleset, l *Layout, sites []site, q float64) {
	unit := unitFrac * math.Max(l.Bounds.Width, l.Bounds.Height)
	var planets []box
	for _, st := range sites {
		r := unit * l.PlanetScale * st.size
		nameHalf := float64(len([]rune(st.name))) * planetCharEm * planetFontUnits * unit / 2
		top := st.pos.Y - r
		bottom := st.pos.Y + r*1.3 + (planetLabelUnits+0.4)*unit
		planets = append(planets, box{st.pos.X, (top + bottom) / 2, math.Max(r, nameHalf), (bottom - top) / 2})
	}
	var lines [][2]Position
	visible := map[string]Position{}
	for _, p := range rs.Planets {
		if !p.Hidden {
			visible[p.ID] = p.Position
		}
	}
	for _, sl := range rs.SupplyLines {
		a, okA := visible[sl[0]]
		b, okB := visible[sl[1]]
		if okA && okB {
			lines = append(lines, [2]Position{a, b})
		}
	}

	var edges [][2]Position
	for _, sec := range l.Sectors {
		edges = append(edges, sec.Borders...)
	}
	// Beyond this, more room around a label makes no difference.
	clear := 6 * unit
	edgeIndex := newSegIndex(edges, l.Bounds, clear)
	lineIndex := newSegIndex(lines, l.Bounds, clear)
	for i, s := range rs.Sectors {
		if s.LabelPosition != nil {
			l.Sectors[i].Label = *s.LabelPosition
			continue
		}
		st := Styles[l.Style]
		label := box{
			hw: float64(len([]rune(s.Name)))*st.LabelCharEm*st.LabelFont*unit/2 + 0.5*unit,
			hh: (0.8*st.LabelFont/sectorFontUnits + st.LabelExtra/2) * unit,
		}
		l.Sectors[i].Label = round(labelSpot(l.Sectors[i], sites, i, label, planets, edgeIndex, lineIndex, clear, l.Bounds), q)
	}
}

// segIndex finds the segments near a box quickly: it files each segment
// under the grid cells it passes through.
type segIndex struct {
	x0, y0, cell float64
	nx, ny       int
	cells        [][]int32
	segs         [][2]Position
	seen         []uint32
	gen          uint32
}

func newSegIndex(segs [][2]Position, bounds Rect, cell float64) *segIndex {
	ix := &segIndex{x0: bounds.X, y0: bounds.Y, cell: cell, segs: segs, seen: make([]uint32, len(segs))}
	ix.nx = int(bounds.Width/cell) + 1
	ix.ny = int(bounds.Height/cell) + 1
	ix.cells = make([][]int32, ix.nx*ix.ny)
	for i, sg := range segs {
		n := int(dist(sg[0], sg[1])/(cell/2)) + 1
		last := -1
		for k := 0; k <= n; k++ {
			t := float64(k) / float64(n)
			c := ix.at(sg[0].X+t*(sg[1].X-sg[0].X), sg[0].Y+t*(sg[1].Y-sg[0].Y))
			if c != last {
				ix.cells[c] = append(ix.cells[c], int32(i))
				last = c
			}
		}
	}
	return ix
}

func (ix *segIndex) clamp(v float64, n int) int {
	return min(max(int(v), 0), n-1)
}

func (ix *segIndex) at(x, y float64) int {
	return ix.clamp((y-ix.y0)/ix.cell, ix.ny)*ix.nx + ix.clamp((x-ix.x0)/ix.cell, ix.nx)
}

// near calls fn once for each segment filed near b, grown by margin.
func (ix *segIndex) near(b box, margin float64, fn func([2]Position)) {
	ix.gen++
	x0 := ix.clamp((b.cx-b.hw-margin-ix.x0)/ix.cell, ix.nx)
	x1 := ix.clamp((b.cx+b.hw+margin-ix.x0)/ix.cell, ix.nx)
	y0 := ix.clamp((b.cy-b.hh-margin-ix.y0)/ix.cell, ix.ny)
	y1 := ix.clamp((b.cy+b.hh+margin-ix.y0)/ix.cell, ix.ny)
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			for _, i := range ix.cells[y*ix.nx+x] {
				if ix.seen[i] != ix.gen {
					ix.seen[i] = ix.gen
					fn(ix.segs[i])
				}
			}
		}
	}
}

// labelSpot scores candidate spots on a grid over the territory, then on
// a finer grid around the best one. A spot's score is its clearance from
// planets, their names, supply lines and territory edges, up to clear.
func labelSpot(s SectorLayout, sites []site, sector int, label box, planets []box, edges, lines *segIndex, clear float64, bounds Rect) Position {
	var centroid Position
	n := 0
	for _, st := range sites {
		if st.sector == sector {
			centroid.X += st.pos.X
			centroid.Y += st.pos.Y
			n++
		}
	}
	if n > 0 {
		centroid.X /= float64(n)
		centroid.Y /= float64(n)
	}
	if len(s.Cells) == 0 {
		return centroid
	}
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, c := range s.Cells {
		for _, p := range c {
			minX, minY = math.Min(minX, p.X), math.Min(minY, p.Y)
			maxX, maxY = math.Max(maxX, p.X), math.Max(maxY, p.Y)
		}
	}
	if n == 0 {
		centroid = Position{(minX + maxX) / 2, (minY + maxY) / 2}
	}
	reach := box{(minX + maxX) / 2, (minY + maxY) / 2, (maxX-minX)/2 + label.hw + clear, (maxY-minY)/2 + label.hh + clear}
	var nearPlanets []box
	for _, p := range planets {
		if reach.gap(p) < 0 {
			nearPlanets = append(nearPlanets, p)
		}
	}

	best, bestScore := centroid, math.Inf(-1)
	try := func(c Position) {
		if !insideAny(c, s.Cells) {
			return
		}
		lb := label
		lb.cx, lb.cy = c.X, c.Y
		// A name that runs off the map can't be read.
		if lb.cx-lb.hw < bounds.X || lb.cx+lb.hw > bounds.X+bounds.Width || lb.cy-lb.hh < bounds.Y || lb.cy+lb.hh > bounds.Y+bounds.Height {
			return
		}
		// Prefer the middle of the sector's planets, a little.
		bias := 0.05 * dist(c, centroid)
		score := clear
		for _, p := range nearPlanets {
			score = math.Min(score, lb.gap(p))
		}
		samples := [9]Position{
			{c.X - lb.hw, c.Y}, {c.X - lb.hw/2, c.Y}, c, {c.X + lb.hw/2, c.Y}, {c.X + lb.hw, c.Y},
			{c.X - lb.hw, c.Y - lb.hh}, {c.X + lb.hw, c.Y - lb.hh}, {c.X - lb.hw, c.Y + lb.hh}, {c.X + lb.hw, c.Y + lb.hh},
		}
		for k := 5; k < 9; k++ {
			if !insideAny(samples[k], s.Cells) {
				score -= lb.hh
			}
		}
		if score-bias <= bestScore {
			return
		}
		edges.near(lb, clear, func(e [2]Position) {
			for _, p := range samples {
				score = math.Min(score, segmentDist(p, e[0], e[1]))
			}
		})
		if score-bias <= bestScore {
			return
		}
		// Crossing a supply line is less bad than covering a planet.
		lines.near(lb, clear, func(ln [2]Position) {
			for _, p := range samples[:5] {
				score = math.Min(score, 2*(segmentDist(p, ln[0], ln[1])-lb.hh))
			}
		})
		if score-bias > bestScore {
			best, bestScore = c, score-bias
		}
	}

	const coarse, fine = 24, 8
	stepX, stepY := (maxX-minX)/coarse, (maxY-minY)/coarse
	for ix := 0; ix <= coarse; ix++ {
		for iy := 0; iy <= coarse; iy++ {
			try(Position{minX + stepX*float64(ix), minY + stepY*float64(iy)})
		}
	}
	around := best
	for ix := -fine; ix <= fine; ix++ {
		for iy := -fine; iy <= fine; iy++ {
			try(Position{around.X + stepX*float64(ix)/fine, around.Y + stepY*float64(iy)/fine})
		}
	}
	return best
}

func insideAny(p Position, cells [][]Position) bool {
	for _, c := range cells {
		if inside(p, c) {
			return true
		}
	}
	return false
}

// inside is the even-odd rule, so it works for hand-drawn borders that
// aren't convex.
func inside(p Position, poly []Position) bool {
	in := false
	for i, j := 0, len(poly)-1; i < len(poly); j, i = i, i+1 {
		a, b := poly[i], poly[j]
		if (a.Y > p.Y) != (b.Y > p.Y) && p.X < (b.X-a.X)*(p.Y-a.Y)/(b.Y-a.Y)+a.X {
			in = !in
		}
	}
	return in
}

func segmentDist(p, a, b Position) float64 {
	dx, dy := b.X-a.X, b.Y-a.Y
	l2 := dx*dx + dy*dy
	if l2 == 0 {
		return dist(p, a)
	}
	t := math.Max(0, math.Min(1, ((p.X-a.X)*dx+(p.Y-a.Y)*dy)/l2))
	return dist(p, Position{a.X + t*dx, a.Y + t*dy})
}

func dist(a, b Position) float64 { return math.Hypot(a.X-b.X, a.Y-b.Y) }

// round snaps p to multiples of q, which keeps the JSON short.
func round(p Position, q float64) Position {
	digits := max(0, int(-math.Floor(math.Log10(q))))
	r := func(v float64) float64 {
		// Formatting drops float noise such as 12.300000000000001.
		v, _ = strconv.ParseFloat(strconv.FormatFloat(math.Round(v/q)*q, 'f', digits, 64), 64)
		return v
	}
	return Position{r(p.X), r(p.Y)}
}

func roundAll(ps []Position, q float64) []Position {
	out := make([]Position, len(ps))
	for i, p := range ps {
		out[i] = round(p, q)
	}
	return out
}
