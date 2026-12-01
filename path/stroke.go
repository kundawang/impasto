package path

import (
	"math"
	"sort"
)

// Cap selects how open subpath ends are terminated
type Cap int

const (
	CapButt Cap = iota
	CapRound
	CapSquare
)

// Join selects how consecutive segments are connected at a vertex
type Join int

const (
	JoinMiter Join = iota
	JoinRound
	JoinBevel
)

// StrokeStyle describes a stroke. The zero value is a hairline-width butt-capped
// miter-joined stroke, so callers only set what they care about
type StrokeStyle struct {
	Width      float32
	Cap        Cap
	Join       Join
	MiterLimit float32
	Dash       []float32
	DashOffset float32
}

// DefaultMiterLimit matches the SVG/PostScript default
const DefaultMiterLimit = 4

// Stroke converts a path into a fillable outline. Fill the result with NonZero
// to paint the stroke. The outline is built from many convex pieces (a quad per
// segment, a shape per join, a shape per cap) all wound the same way, so nonzero
// winding unions them cleanly without any edge stitching.
func Stroke(p *Path, style StrokeStyle) *Path {
	hw := style.Width * 0.5
	if hw <= 0 {
		return New()
	}
	miter := style.MiterLimit
	if miter <= 0 {
		miter = DefaultMiterLimit
	}
	out := New()
	for _, pl := range p.flatten(DefaultTolerance) {
		runs := dashRuns(pl, style)
		for _, run := range runs {
			strokeRun(out, run.pts, run.closed, hw, style, miter)
		}
	}
	return out
}

// run is a contiguous stretch of the stroke to render, either a full closed loop
// or an open dash segment
type run struct {
	pts    []Point
	closed bool
}

// dashRuns splits a polyline into dashed runs, or returns it whole when no dash
// pattern is set. The pattern is measured in arclength along the whole polyline,
// so a closed contour is dashed as one continuous loop rather than restarting at
// every edge. When a dash crosses the start of a closed loop its two pieces are
// returned as one run, which strokeRun then joins at the seam instead of capping
// twice.
func dashRuns(pl polyline, style StrokeStyle) []run {
	if len(style.Dash) == 0 {
		return []run{{pts: pl.pts, closed: pl.closed}}
	}
	pattern, total := sanitizeDash(style.Dash)
	if total <= 0 {
		// Nothing positive to dash with, so the outline is solid
		return []run{{pts: pl.pts, closed: pl.closed}}
	}

	pts := pl.pts
	closed := pl.closed
	// Add the start as an explicit final vertex so the implicit closing edge is
	// walked like any other and the phase spans the full perimeter
	if closed && (pts[0] != pts[len(pts)-1]) {
		pts = append(append([]Point{}, pts...), pts[0])
	}
	cum := cumulativeLengths(pts)
	length := cum[len(cum)-1]
	if !(length > 0) || math.IsInf(length, 0) {
		// Degenerate or non-finite geometry, fall back to an undashed run
		return []run{{pts: pts, closed: closed}}
	}

	spans, ok := dashSpans(pattern, total, style.DashOffset, length)
	if !ok {
		// The pattern would place an absurd number of dashes; draw solid
		return []run{{pts: pts, closed: closed}}
	}
	spans = coalesceSpans(spans)
	if len(spans) == 0 {
		return nil
	}

	if closed {
		firstAtSeam := spans[0].start <= 0
		lastAtSeam := spans[len(spans)-1].end >= length
		if firstAtSeam && lastAtSeam {
			if len(spans) == 1 {
				// The whole loop is on, so it stays closed and needs no caps
				loop := spanPolyline(pts, cum, 0, length)
				if len(loop) >= 2 && loop[0] == loop[len(loop)-1] {
					loop = loop[:len(loop)-1]
				}
				if len(loop) >= 2 {
					return []run{{pts: loop, closed: true}}
				}
				return nil
			}
			// The dash at the end and the dash at the start are physically
			// adjacent across the seam, so stitch them into one run. The seam
			// becomes an interior vertex and is joined, not capped.
			tail := spanPolyline(pts, cum, spans[len(spans)-1].start, length)
			head := spanPolyline(pts, cum, 0, spans[0].end)
			runs := make([]run, 0, len(spans)-1)
			if len(tail) > 0 && len(head) > 0 {
				runs = append(runs, run{pts: dedup(append(tail, head[1:]...))})
			}
			for _, sp := range spans[1 : len(spans)-1] {
				if poly := spanPolyline(pts, cum, sp.start, sp.end); len(poly) >= 2 {
					runs = append(runs, run{pts: poly})
				}
			}
			return runs
		}
	}

	runs := make([]run, 0, len(spans))
	for _, sp := range spans {
		poly := spanPolyline(pts, cum, sp.start, sp.end)
		if len(poly) >= 2 {
			runs = append(runs, run{pts: poly})
		}
	}
	return runs
}

// dashSpan is one on-interval of a dash pattern, measured in arclength from the
// start of the polyline
type dashSpan struct {
	start, end float64
}

// maxDashSteps bounds how much work a single subpath's dash walk may do. A path
// whose length dwarfs the pattern period, such as one spanning 1e30 units with a
// two-unit dash, would otherwise need an unbounded number of steps and intervals.
// One million entries is far beyond any pattern that renders distinctly, so past
// it the caller draws the outline solid instead of dashing.
const maxDashSteps = 1 << 20

// dashSpans walks the dash pattern along [0, length] and returns its on-intervals
// in order. It reports false if the pattern would demand more than maxDashSteps
// steps or on-intervals. Zero-length entries are skipped without breaking on/off
// parity, but each skip still counts against the step budget so a pattern made
// mostly of zeros cannot be walked forever.
func dashSpans(pattern []float32, total float64, offset float32, length float64) ([]dashSpan, bool) {
	di, rem := dashPhase(pattern, total, offset)
	on := di%2 == 0
	steps := 0

	// nextEntry advances to the following entry with positive length. It always
	// terminates because the pattern total is positive, but it may visit several
	// zero-length entries first; steps bounds that across the whole walk.
	nextEntry := func() bool {
		for {
			di = (di + 1) % len(pattern)
			rem = float64(pattern[di])
			steps++
			if steps > maxDashSteps {
				return false
			}
			if rem > 0 {
				return true
			}
		}
	}

	var spans []dashSpan
	start := 0.0
	d := 0.0
	for d < length {
		step := rem
		if rest := length - d; rest < step {
			step = rest
		}
		// A step that does not advance d means d is within one ulp of length,
		// where a longer dash cannot be distinguished. Finish the path here
		// instead of spinning.
		if d+step <= d {
			d = length
			break
		}
		d += step
		rem -= step
		if rem > 0 {
			// Still inside this entry, the interval (if any) stays open
			continue
		}

		// Reached this entry's end at d
		if on {
			spans = append(spans, dashSpan{start: start, end: d})
			if len(spans) > maxDashSteps {
				return nil, false
			}
		}
		if !nextEntry() {
			return nil, false
		}
		on = di%2 == 0
		if on {
			start = d
		}
	}
	if on && length > start {
		spans = append(spans, dashSpan{start: start, end: length})
		if len(spans) > maxDashSteps {
			return nil, false
		}
	}
	return spans, true
}

// coalesceSpans merges on-intervals that touch, which happens when a zero-length
// off entry puts two dashes back to back, so they render as one continuous run
func coalesceSpans(spans []dashSpan) []dashSpan {
	if len(spans) < 2 {
		return spans
	}
	out := spans[:1]
	for _, sp := range spans[1:] {
		last := &out[len(out)-1]
		if sp.start <= last.end {
			if sp.end > last.end {
				last.end = sp.end
			}
			continue
		}
		out = append(out, sp)
	}
	return out
}

// cumulativeLengths returns the arclength at each vertex, with zero for the first
// point. Non-finite segment lengths are treated as zero so later points still map
// to a usable position.
func cumulativeLengths(pts []Point) []float64 {
	cum := make([]float64, len(pts))
	for i := 1; i < len(pts); i++ {
		d := math.Hypot(float64(pts[i].X)-float64(pts[i-1].X), float64(pts[i].Y)-float64(pts[i-1].Y))
		if math.IsNaN(d) || math.IsInf(d, 0) {
			d = 0
		}
		cum[i] = cum[i-1] + d
	}
	return cum
}

// pointAt returns the point at arclength s along the polyline
func pointAt(pts []Point, cum []float64, s float64) Point {
	n := len(pts)
	if n == 0 {
		return Point{}
	}
	if s <= 0 {
		return pts[0]
	}
	if s >= cum[n-1] {
		return pts[n-1]
	}
	i := sort.Search(n, func(i int) bool { return cum[i] >= s })
	if i <= 0 {
		return pts[0]
	}
	if i >= n {
		return pts[n-1]
	}
	if cum[i] == s {
		return pts[i]
	}
	seg := cum[i] - cum[i-1]
	if !(seg > 0) {
		return pts[i]
	}
	t := (s - cum[i-1]) / seg
	a, b := pts[i-1], pts[i]
	return Point{
		X: a.X + float32(t*(float64(b.X)-float64(a.X))),
		Y: a.Y + float32(t*(float64(b.Y)-float64(a.Y))),
	}
}

// spanPolyline returns the polyline covering the arclength interval [s, e],
// including every original vertex strictly inside it
func spanPolyline(pts []Point, cum []float64, s, e float64) []Point {
	if e <= s || len(pts) < 2 {
		return nil
	}
	out := make([]Point, 0, 8)
	out = append(out, pointAt(pts, cum, s))
	lo := sort.Search(len(cum), func(i int) bool { return cum[i] > s })
	hi := sort.Search(len(cum), func(i int) bool { return cum[i] >= e })
	for i := lo; i < hi && i < len(pts); i++ {
		out = append(out, pts[i])
	}
	out = append(out, pointAt(pts, cum, e))
	return dedup(out)
}

// sanitizeDash copies a dash pattern into finite, non-negative lengths. Invalid
// entries become zero-length, which draws nothing but preserves the on/off parity
// of the entries around them. The total is accumulated in float64 so a large
// pattern does not overflow into a meaningless phase; a non-positive total means
// the pattern reduces to a solid stroke.
func sanitizeDash(dash []float32) ([]float32, float64) {
	pattern := make([]float32, len(dash))
	var total float64
	for i, d := range dash {
		v := float64(d)
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			v = 0
		}
		pattern[i] = float32(v)
		total += v
	}
	if math.IsNaN(total) || math.IsInf(total, 0) || total <= 0 {
		return pattern, 0
	}
	return pattern, total
}

// dashPhase folds the offset into [0, total) and returns the entry it lands in
// along with that entry's remaining length. Folding by the pattern period makes a
// negative offset exactly equivalent to its positive complement, and an offset
// past the pattern costs a single pass. Consuming the offset's partial length is
// what makes an offset inside a dash cut it short instead of restarting it.
func dashPhase(pattern []float32, total float64, offset float32) (int, float64) {
	off := float64(offset)
	if math.IsNaN(off) || math.IsInf(off, 0) {
		off = 0
	}
	off = math.Mod(off, total)
	if off < 0 {
		off += total
	}
	n := len(pattern)
	di := 0
	rem := float64(pattern[0])
	for off > 0 {
		if off < rem {
			rem -= off
			off = 0
		} else {
			off -= rem
			di = (di + 1) % n
			rem = float64(pattern[di])
		}
	}
	// Land on an entry that has length; the total is positive so this ends
	for rem <= 0 {
		di = (di + 1) % n
		rem = float64(pattern[di])
	}
	return di, rem
}

// strokeRun emits the outline pieces for one run of points
func strokeRun(out *Path, pts []Point, closed bool, hw float32, style StrokeStyle, miter float32) {
	// Drop consecutive duplicate points so directions are well defined
	pts = dedup(pts)
	n := len(pts)
	if n < 2 {
		if n == 1 && style.Cap == CapRound {
			emitDisc(out, pts[0], hw)
		}
		return
	}

	segCount := n - 1
	for i := 0; i < segCount; i++ {
		emitSegmentQuad(out, pts[i], pts[i+1], hw)
	}

	// Interior joins
	for i := 1; i < n-1; i++ {
		emitJoin(out, pts[i-1], pts[i], pts[i+1], hw, style.Join, miter)
	}
	if closed {
		// Join across the closing vertex where last meets first
		emitJoin(out, pts[n-2], pts[0], pts[1], hw, style.Join, miter)
		// The closing segment
		if pts[n-1] != pts[0] {
			emitSegmentQuad(out, pts[n-1], pts[0], hw)
			emitJoin(out, pts[n-2], pts[n-1], pts[0], hw, style.Join, miter)
			emitJoin(out, pts[n-1], pts[0], pts[1], hw, style.Join, miter)
		}
		return
	}

	// Open ends get caps
	emitCap(out, pts[1], pts[0], hw, style.Cap)
	emitCap(out, pts[n-2], pts[n-1], hw, style.Cap)
}

// emitSegmentQuad stamps the rectangle covering one segment offset by half-width
func emitSegmentQuad(out *Path, a, b Point, hw float32) {
	nx, ny, ok := segNormal(a, b)
	if !ok {
		return
	}
	nx, ny = nx*hw, ny*hw
	emitConvex(out, []Point{
		{a.X + nx, a.Y + ny},
		{b.X + nx, b.Y + ny},
		{b.X - nx, b.Y - ny},
		{a.X - nx, a.Y - ny},
	})
}

// emitJoin fills the wedge left open on the outer side of a corner
func emitJoin(out *Path, prev, v, next Point, hw float32, join Join, miter float32) {
	n0x, n0y, ok0 := segNormal(prev, v)
	n1x, n1y, ok1 := segNormal(v, next)
	if !ok0 || !ok1 {
		return
	}
	if join == JoinRound {
		emitDisc(out, v, hw)
		return
	}
	// Outer corners on both sides, one side is the real gap and the other is
	// already covered by the quads, both are harmless to fill under nonzero
	p0a := Point{v.X + n0x*hw, v.Y + n0y*hw}
	p1a := Point{v.X + n1x*hw, v.Y + n1y*hw}
	p0b := Point{v.X - n0x*hw, v.Y - n0y*hw}
	p1b := Point{v.X - n1x*hw, v.Y - n1y*hw}
	emitConvex(out, []Point{v, p0a, p1a})
	emitConvex(out, []Point{v, p0b, p1b})

	if join == JoinMiter {
		emitMiterTip(out, v, p0a, p1a, n0x, n0y, n1x, n1y, hw, miter)
		emitMiterTip(out, v, p0b, p1b, -n0x, -n0y, -n1x, -n1y, hw, miter)
	}
}

// emitMiterTip extends two offset edges to their intersection, when the sharp
// tip stays within the miter limit
func emitMiterTip(out *Path, v, pa, pb Point, n0x, n0y, n1x, n1y, hw, miter float32) {
	// Edge directions are perpendicular to the normals
	d0 := Point{n0y, -n0x}
	d1 := Point{n1y, -n1x}
	m, ok := intersect(pa, d0, pb, d1)
	if !ok {
		return
	}
	dist := hypot(m.X-v.X, m.Y-v.Y)
	if dist > miter*hw {
		return
	}
	emitConvex(out, []Point{pa, m, pb})
}

// emitCap terminates an open end. from is the neighbor point, end is the tip
func emitCap(out *Path, from, end Point, hw float32, cap Cap) {
	switch cap {
	case CapRound:
		emitDisc(out, end, hw)
	case CapSquare:
		dx := end.X - from.X
		dy := end.Y - from.Y
		l := hypot(dx, dy)
		if l == 0 {
			return
		}
		ex, ey := dx/l*hw, dy/l*hw
		nx, ny := -ey, ex
		emitConvex(out, []Point{
			{end.X + nx, end.Y + ny},
			{end.X + nx + ex, end.Y + ny + ey},
			{end.X - nx + ex, end.Y - ny + ey},
			{end.X - nx, end.Y - ny},
		})
	}
}

// emitDisc approximates a filled circle with a polygon dense enough that its
// facets stay under about a tenth of a pixel for typical radii
func emitDisc(out *Path, c Point, r float32) {
	if r <= 0 {
		return
	}
	// Chord error for a regular n-gon is roughly r*(pi/n)^2/2, solve for 0.1px
	steps := int(math.Ceil(math.Pi * math.Sqrt(5*float64(r))))
	if steps < 8 {
		steps = 8
	}
	if steps > 256 {
		steps = 256
	}
	pts := make([]Point, steps)
	for i := 0; i < steps; i++ {
		a := 2 * math.Pi * float64(i) / float64(steps)
		pts[i] = Point{c.X + r*float32(math.Cos(a)), c.Y + r*float32(math.Sin(a))}
	}
	emitConvex(out, pts)
}

// emitConvex appends a closed subpath, forcing counter-clockwise winding so
// every emitted piece adds rather than cancels under nonzero fill
func emitConvex(out *Path, pts []Point) {
	if len(pts) < 3 {
		return
	}
	if signedArea(pts) < 0 {
		for i, j := 0, len(pts)-1; i < j; i, j = i+1, j-1 {
			pts[i], pts[j] = pts[j], pts[i]
		}
	}
	out.MoveTo(pts[0].X, pts[0].Y)
	for _, p := range pts[1:] {
		out.LineTo(p.X, p.Y)
	}
	out.Close()
}

// segNormal returns the unit left normal of segment a to b
func segNormal(a, b Point) (nx, ny float32, ok bool) {
	dx := b.X - a.X
	dy := b.Y - a.Y
	l := hypot(dx, dy)
	if l == 0 {
		return 0, 0, false
	}
	return -dy / l, dx / l, true
}

// intersect returns the crossing of line (p0,dir0) with line (p1,dir1)
func intersect(p0, dir0, p1, dir1 Point) (Point, bool) {
	denom := dir0.X*dir1.Y - dir0.Y*dir1.X
	if fabs(denom) < 1e-6 {
		return Point{}, false
	}
	t := ((p1.X-p0.X)*dir1.Y - (p1.Y-p0.Y)*dir1.X) / denom
	return Point{p0.X + dir0.X*t, p0.Y + dir0.Y*t}, true
}

// signedArea is twice the signed area of a polygon, positive for CCW
func signedArea(pts []Point) float32 {
	var a float32
	for i := 0; i < len(pts); i++ {
		j := (i + 1) % len(pts)
		a += pts[i].X*pts[j].Y - pts[j].X*pts[i].Y
	}
	return a
}

// dedup removes consecutive identical points
func dedup(pts []Point) []Point {
	if len(pts) == 0 {
		return pts
	}
	out := pts[:1]
	for _, p := range pts[1:] {
		if p != out[len(out)-1] {
			out = append(out, p)
		}
	}
	return out
}
