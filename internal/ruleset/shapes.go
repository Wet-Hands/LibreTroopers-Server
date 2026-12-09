package ruleset

import (
	"math"
	"sort"
)

// Map styles: how the web map draws sectors.
const (
	StyleClassic  = "classic"  // tinted cells with thin borders
	StyleAtlas    = "atlas"    // each world's ground in its owner's color, with a band in the controller's
	StyleTactical = "tactical" // glowing outlines on a dark grid
	StyleNebula   = "nebula"   // soft clouds of light around each world
)

// StyleDefaults are what a style uses for the settings a GM leaves out.
// Rounding and gap are fractions of the territory radius.
type StyleDefaults struct {
	Rounding, Gap, Opacity float64
	// How the web map writes sector names, which labels are placed to
	// fit: the font size in planet radii, an average letter's width in
	// ems, and the room taken above or below the name, in planet radii.
	LabelFont, LabelCharEm, LabelExtra float64
}

// Styles lists the map styles and their defaults. The web admin page
// mirrors these (STYLE_DEFAULTS in web/src/lib/mapLayout.ts).
var Styles = map[string]StyleDefaults{
	StyleClassic:  {Rounding: 0, Gap: 0, Opacity: DefaultTerritoryOpacity, LabelFont: sectorFontUnits, LabelCharEm: sectorCharEm},
	StyleAtlas:    {Rounding: 0.11, Gap: 0.035, Opacity: 0.16, LabelFont: 1.3, LabelCharEm: 0.95, LabelExtra: 1.1},
	StyleTactical: {Rounding: 0.19, Gap: 0.07, Opacity: 0.07, LabelFont: 1.35, LabelCharEm: 0.8, LabelExtra: 1.4},
	StyleNebula:   {Rounding: 0.22, Gap: 0.09, Opacity: 0.6, LabelFont: 1.6, LabelCharEm: 1.0},
}

// PlanetArea is the part of a sector's rounded territory nearer to one
// of its planets than to the sector's others.
type PlanetArea struct {
	Planet string
	Rings  [][]Position
}

// PlanetEdge is where two planets' cells meet. Whether it is a front
// line depends on who holds the planets, which the war state says.
type PlanetEdge struct {
	Planets [2]string
	Line    [2]Position
}

// shaper works out the rounded territories. Each one is the zero level
// of a field that is negative inside and roughly the distance to the
// edge: smooth minimums and maximums of distances round its corners.
type shaper struct {
	sites    []site
	bounds   Rect
	radius   float64
	rounding float64
	inset    float64 // half the gap between sectors
	step     float64 // the sampling grid's spacing
	own      [][]int // each sector's sites
	rivals   [][]int // for each site, nearby sites of other sectors
	drawn    [][]Position
}

func newShaper(rs *Ruleset, l *Layout, sites []site) *shaper {
	sh := &shaper{
		sites:    sites,
		bounds:   l.Bounds,
		radius:   l.TerritoryRadius,
		rounding: l.TerritoryRounding,
		inset:    l.TerritoryGap / 2,
		step:     math.Max(l.Bounds.Width, l.Bounds.Height) / 600,
		own:      make([][]int, len(rs.Sectors)),
		rivals:   make([][]int, len(sites)),
		drawn:    make([][]Position, len(rs.Sectors)),
	}
	for i, st := range sites {
		sh.own[st.sector] = append(sh.own[st.sector], i)
	}
	// A rival further than this can't come between a planet and any
	// point its territory reaches.
	far := 2*sh.reach() + sh.step
	for i, a := range sites {
		for j, b := range sites {
			if b.sector != a.sector && dist(a.pos, b.pos) <= far {
				sh.rivals[i] = append(sh.rivals[i], j)
			}
		}
	}
	for i, s := range rs.Sectors {
		if len(s.Border) >= 3 {
			sh.drawn[i] = fillet(s.Border, sh.rounding)
		}
	}
	return sh
}

// reach is how far from a planet its sector's field can be below zero.
func (sh *shaper) reach() float64 { return sh.radius + sh.rounding + 2*sh.step }

// smin is a minimum that blends a and b where they are within k of each
// other, which rounds the inside corners of a union by about k.
func smin(a, b, k float64) float64 {
	if k <= 0 {
		return math.Min(a, b)
	}
	h := math.Max(k-math.Abs(a-b), 0) / k
	return math.Min(a, b) - h*h*k/4
}

// smax rounds the outside corners of an intersection.
func smax(a, b, k float64) float64 { return -smin(-a, -b, k) }

// bisect is how far p is past the line halfway between a and b, toward
// b: negative on a's side.
func bisect(a, b, p Position) float64 {
	d := dist(a, b)
	if d == 0 {
		return math.Inf(-1)
	}
	return ((p.X-a.X)*(p.X-a.X) + (p.Y-a.Y)*(p.Y-a.Y) - (p.X-b.X)*(p.X-b.X) - (p.Y-b.Y)*(p.Y-b.Y)) / (2 * d)
}

func (sh *shaper) outsideBounds(p Position) float64 {
	b := sh.bounds
	return math.Max(math.Max(b.X-p.X, p.X-b.X-b.Width), math.Max(b.Y-p.Y, p.Y-b.Y-b.Height))
}

// field is sector s's rounded, inset territory at p.
func (sh *shaper) field(s int, p Position) float64 {
	var t float64
	if poly := sh.drawn[s]; poly != nil {
		t = polygonDist(p, poly)
	} else {
		k := sh.rounding
		disc, vor := math.Inf(1), math.Inf(1)
		for _, a := range sh.own[s] {
			ap := sh.sites[a].pos
			d := dist(p, ap)
			disc = smin(disc, d-sh.radius, k)
			// Only planets within reach decide whose p is; for those, the
			// rivals list holds every planet that could be nearer.
			if d > sh.reach() {
				continue
			}
			// Nearer to a than to any other sector's planet.
			m := math.Inf(-1)
			for _, b := range sh.rivals[a] {
				m = math.Max(m, bisect(ap, sh.sites[b].pos, p))
			}
			vor = math.Min(vor, m)
		}
		if math.IsInf(vor, 1) {
			t = disc
		} else {
			t = smax(disc, vor, k)
		}
	}
	return math.Max(t, sh.outsideBounds(p)) + sh.inset
}

// polygonDist is the signed distance from p to a polygon's edge.
func polygonDist(p Position, poly []Position) float64 {
	d := math.Inf(1)
	for i, j := 0, len(poly)-1; i < len(poly); j, i = i, i+1 {
		d = math.Min(d, segmentDist(p, poly[j], poly[i]))
	}
	if inside(p, poly) {
		return -d
	}
	return d
}

// fillet rounds each corner of a polygon with an arc of radius r, or
// less where the edges beside it are too short.
func fillet(poly []Position, r float64) []Position {
	if r <= 0 {
		return poly
	}
	n := len(poly)
	out := make([]Position, 0, n*4)
	for i, v := range poly {
		prev, next := poly[(i+n-1)%n], poly[(i+1)%n]
		lp, ln := dist(v, prev), dist(v, next)
		if lp == 0 || ln == 0 {
			continue
		}
		u1 := Position{(prev.X - v.X) / lp, (prev.Y - v.Y) / lp}
		u2 := Position{(next.X - v.X) / ln, (next.Y - v.Y) / ln}
		theta := math.Acos(math.Max(-1, math.Min(1, u1.X*u2.X+u1.Y*u2.Y)))
		if theta < 1e-3 || math.Pi-theta < 1e-3 {
			out = append(out, v)
			continue
		}
		// The arc touches each edge this far from the corner.
		t := math.Min(r/math.Tan(theta/2), math.Min(lp, ln)/2)
		rr := t * math.Tan(theta/2)
		bis := Position{u1.X + u2.X, u1.Y + u2.Y}
		bl := math.Hypot(bis.X, bis.Y)
		c := Position{v.X + bis.X/bl*rr/math.Sin(theta/2), v.Y + bis.Y/bl*rr/math.Sin(theta/2)}
		t1 := Position{v.X + u1.X*t, v.Y + u1.Y*t}
		t2 := Position{v.X + u2.X*t, v.Y + u2.Y*t}
		a1 := math.Atan2(t1.Y-c.Y, t1.X-c.X)
		da := math.Atan2(t2.Y-c.Y, t2.X-c.X) - a1
		for da > math.Pi {
			da -= 2 * math.Pi
		}
		for da < -math.Pi {
			da += 2 * math.Pi
		}
		steps := max(1, int(math.Ceil(math.Abs(da)/(math.Pi/16))))
		for k := 0; k <= steps; k++ {
			a := a1 + da*float64(k)/float64(steps)
			out = append(out, Position{c.X + rr*math.Cos(a), c.Y + rr*math.Sin(a)})
		}
	}
	return out
}

// grid samples a field over part of the map. Its outermost samples are
// always outside, so every contour closes.
type grid struct {
	x0, y0, h float64
	nx, ny    int
	v         []float64
}

func (sh *shaper) newGrid(area Rect) *grid {
	h := sh.step
	b := sh.bounds
	// Keep samples on one lattice across sectors, inside the bounds.
	x0 := math.Max(area.X, b.X)
	y0 := math.Max(area.Y, b.Y)
	x1 := math.Min(area.X+area.Width, b.X+b.Width)
	y1 := math.Min(area.Y+area.Height, b.Y+b.Height)
	x0 = b.X + math.Floor((x0-b.X)/h)*h - 2*h
	y0 = b.Y + math.Floor((y0-b.Y)/h)*h - 2*h
	nx := int(math.Ceil((x1-x0)/h)) + 3
	ny := int(math.Ceil((y1-y0)/h)) + 3
	if nx < 3 || ny < 3 {
		return nil
	}
	return &grid{x0: x0, y0: y0, h: h, nx: nx, ny: ny, v: make([]float64, nx*ny)}
}

// clampX and clampY are the sample columns and rows nearest x and y,
// short of the rim.
func (g *grid) clampX(x float64) int { return min(max(int((x-g.x0)/g.h), 1), g.nx-2) }
func (g *grid) clampY(y float64) int { return min(max(int((y-g.y0)/g.h), 1), g.ny-2) }

func (g *grid) at(i, j int) Position {
	return Position{g.x0 + float64(i)*g.h, g.y0 + float64(j)*g.h}
}

// fill samples f, keeping the rim outside.
func (g *grid) fill(f func(p Position) float64) {
	for j := 0; j < g.ny; j++ {
		for i := 0; i < g.nx; i++ {
			v := f(g.at(i, j))
			if i == 0 || j == 0 || i == g.nx-1 || j == g.ny-1 {
				v = math.Max(v, g.h)
			}
			g.v[j*g.nx+i] = v
		}
	}
}

// contours traces where the samples cross zero (marching squares), as
// closed rings. Inside is below zero; holes are rings too, so fill them
// with the even-odd rule.
func (g *grid) contours() [][]Position {
	nx := g.nx
	hEdge := func(i, j int) int { return 2 * (j*nx + i) } // (i,j)-(i+1,j)
	vEdge := func(i, j int) int { return 2*(j*nx+i) + 1 } // (i,j)-(i,j+1)
	points := map[int]Position{}
	links := map[int][]int{}
	cross := func(e int) {
		if _, ok := points[e]; ok {
			return
		}
		k := e / 2
		i, j := k%nx, k/nx
		i2, j2 := i+1, j
		if e%2 == 1 {
			i2, j2 = i, j+1
		}
		va, vb := g.v[j*nx+i], g.v[j2*nx+i2]
		t := va / (va - vb)
		a, b := g.at(i, j), g.at(i2, j2)
		points[e] = Position{a.X + t*(b.X-a.X), a.Y + t*(b.Y-a.Y)}
	}
	link := func(a, b int) {
		cross(a)
		cross(b)
		links[a] = append(links[a], b)
		links[b] = append(links[b], a)
	}
	for j := 0; j < g.ny-1; j++ {
		for i := 0; i < nx-1; i++ {
			c0, c1 := g.v[j*nx+i], g.v[j*nx+i+1]
			c2, c3 := g.v[(j+1)*nx+i+1], g.v[(j+1)*nx+i]
			idx := 0
			for bit, c := range [4]float64{c0, c1, c2, c3} {
				if c < 0 {
					idx |= 1 << bit
				}
			}
			top, right, bottom, left := hEdge(i, j), vEdge(i+1, j), hEdge(i, j+1), vEdge(i, j)
			center := (c0 + c1 + c2 + c3) / 4
			switch idx {
			case 1, 14:
				link(left, top)
			case 2, 13:
				link(top, right)
			case 3, 12:
				link(left, right)
			case 4, 11:
				link(right, bottom)
			case 6, 9:
				link(top, bottom)
			case 7, 8:
				link(bottom, left)
			case 5: // top-left and bottom-right inside
				if center < 0 {
					link(top, right)
					link(bottom, left)
				} else {
					link(left, top)
					link(right, bottom)
				}
			case 10: // top-right and bottom-left inside
				if center < 0 {
					link(left, top)
					link(right, bottom)
				} else {
					link(top, right)
					link(bottom, left)
				}
			}
		}
	}

	// Walk the links into rings, in a fixed order so the output is stable.
	starts := make([]int, 0, len(links))
	for e := range links {
		starts = append(starts, e)
	}
	sort.Ints(starts)
	seen := map[int]bool{}
	var rings [][]Position
	for _, start := range starts {
		if seen[start] {
			continue
		}
		var ring []Position
		prev, cur := -1, start
		for {
			seen[cur] = true
			ring = append(ring, points[cur])
			next := -1
			for _, n := range links[cur] {
				if n != prev && !seen[n] {
					next = n
					break
				}
			}
			if next < 0 {
				break
			}
			prev, cur = cur, next
		}
		if len(ring) >= 3 {
			rings = append(rings, ring)
		}
	}
	return rings
}

// tidy simplifies rings, drops specks and rounds the corners to q.
func tidy(rings [][]Position, h, q float64) [][]Position {
	out := [][]Position{}
	for _, r := range rings {
		r = simplifyRing(r, h*0.3)
		if math.Abs(ringArea(r)) < 4*h*h {
			continue
		}
		rounded := make([]Position, 0, len(r))
		for _, p := range r {
			p = round(p, q)
			if n := len(rounded); n == 0 || rounded[n-1] != p {
				rounded = append(rounded, p)
			}
		}
		if len(rounded) > 1 && rounded[0] == rounded[len(rounded)-1] {
			rounded = rounded[:len(rounded)-1]
		}
		if len(rounded) >= 3 {
			out = append(out, rounded)
		}
	}
	return out
}

func ringArea(r []Position) float64 {
	a := 0.0
	for i, j := 0, len(r)-1; i < len(r); j, i = i, i+1 {
		a += r[j].X*r[i].Y - r[i].X*r[j].Y
	}
	return a / 2
}

// simplifyRing is Douglas-Peucker on a closed ring, split at the point
// furthest from the first.
func simplifyRing(r []Position, tol float64) []Position {
	if len(r) < 4 {
		return append([]Position(nil), r...)
	}
	far, best := 0, -1.0
	for i, p := range r {
		if d := dist(p, r[0]); d > best {
			far, best = i, d
		}
	}
	a := simplifyLine(r[:far+1], tol)
	b := simplifyLine(append(append([]Position{}, r[far:]...), r[0]), tol)
	return append(a[:len(a)-1], b[:len(b)-1]...)
}

// simplifyLine returns a new slice: callers append to it.
func simplifyLine(pts []Position, tol float64) []Position {
	if len(pts) < 3 {
		return append([]Position(nil), pts...)
	}
	idx, best := 0, -1.0
	for i := 1; i < len(pts)-1; i++ {
		if d := segmentDist(pts[i], pts[0], pts[len(pts)-1]); d > best {
			idx, best = i, d
		}
	}
	if best <= tol {
		return []Position{pts[0], pts[len(pts)-1]}
	}
	a := simplifyLine(pts[:idx+1], tol)
	b := simplifyLine(pts[idx:], tol)
	return append(a[:len(a)-1], b...)
}

// shapeSectors gives each sector its rounded outline and splits it
// between its planets.
func shapeSectors(rs *Ruleset, l *Layout, sites []site, q float64) {
	sh := newShaper(rs, l, sites)
	for s := range l.Sectors {
		sec := &l.Sectors[s]
		sec.Outline = [][]Position{}
		sec.Areas = []PlanetArea{}
		area, ok := sh.extent(s)
		if !ok {
			continue
		}
		g := sh.newGrid(area)
		if g == nil {
			continue
		}
		g.fill(func(p Position) float64 { return sh.field(s, p) })
		sec.Outline = tidy(g.contours(), g.h, q)
		if len(sh.own[s]) == 0 {
			continue
		}
		sector := append([]float64(nil), g.v...)
		r := sh.reach()
		if sh.drawn[s] != nil {
			r = math.Max(area.Width, area.Height) // a drawn border can reach anywhere
		}
		for _, a := range sh.own[s] {
			ap := sh.sites[a].pos
			// Only samples within reach of a can be in its area.
			for k := range g.v {
				g.v[k] = g.h
			}
			i0, i1 := g.clampX(ap.X-r), g.clampX(ap.X+r)
			j0, j1 := g.clampY(ap.Y-r), g.clampY(ap.Y+r)
			for j := j0; j <= j1; j++ {
				for i := i0; i <= i1; i++ {
					k := j*g.nx + i
					v := sector[k]
					if v < 2*g.h {
						p := g.at(i, j)
						for _, b := range sh.own[s] {
							if b != a {
								v = math.Max(v, bisect(ap, sh.sites[b].pos, p))
							}
						}
					}
					g.v[k] = v
				}
			}
			if rings := tidy(g.contours(), g.h, q); len(rings) > 0 {
				sec.Areas = append(sec.Areas, PlanetArea{Planet: sh.sites[a].id, Rings: rings})
			}
		}
	}
}

// extent is the area sector s's territory can cover.
func (sh *shaper) extent(s int) (Rect, bool) {
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	add := func(p Position, r float64) {
		minX, minY = math.Min(minX, p.X-r), math.Min(minY, p.Y-r)
		maxX, maxY = math.Max(maxX, p.X+r), math.Max(maxY, p.Y+r)
	}
	if poly := sh.drawn[s]; poly != nil {
		for _, p := range poly {
			add(p, 0)
		}
	} else {
		for _, a := range sh.own[s] {
			add(sh.sites[a].pos, sh.reach())
		}
	}
	if math.IsInf(minX, 1) {
		return Rect{}, false
	}
	return Rect{X: minX, Y: minY, Width: maxX - minX, Height: maxY - minY}, true
}

// planetEdges pairs up the cell edges that face each other: each cell
// lists the edge, and the part both list is where the cells meet.
func planetEdges(halves map[[2]int][2]Position, sites []site, q float64) []PlanetEdge {
	keys := make([][2]int, 0, len(halves))
	for k := range halves {
		if k[0] < k[1] {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i][0] != keys[j][0] {
			return keys[i][0] < keys[j][0]
		}
		return keys[i][1] < keys[j][1]
	})
	out := []PlanetEdge{}
	for _, k := range keys {
		a, okA := halves[k]
		b, okB := halves[[2]int{k[1], k[0]}]
		if !okA || !okB {
			continue
		}
		d := Position{a[1].X - a[0].X, a[1].Y - a[0].Y}
		l2 := d.X*d.X + d.Y*d.Y
		if l2 == 0 {
			continue
		}
		t := func(p Position) float64 { return ((p.X-a[0].X)*d.X + (p.Y-a[0].Y)*d.Y) / l2 }
		lo := math.Max(0, math.Min(t(b[0]), t(b[1])))
		hi := math.Min(1, math.Max(t(b[0]), t(b[1])))
		if hi-lo < 1e-6 {
			continue
		}
		from := round(Position{a[0].X + d.X*lo, a[0].Y + d.Y*lo}, q)
		to := round(Position{a[0].X + d.X*hi, a[0].Y + d.Y*hi}, q)
		if from == to {
			continue
		}
		out = append(out, PlanetEdge{Planets: [2]string{sites[k[0]].id, sites[k[1]].id}, Line: [2]Position{from, to}})
	}
	return out
}
