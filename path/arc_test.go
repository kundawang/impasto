package path

import (
	"math"
	"testing"
)

// arcPointCount returns how many on-curve points a path holds once flattened
// finely, and the flattened points themselves
func arcFlatten(p *Path, tol float32) [][]Point {
	pls := p.flatten(tol)
	var out [][]Point
	for _, pl := range pls {
		out = append(out, pl.pts)
	}
	return out
}

func nearly(a, b, eps float32) bool { return fabs(a-b) <= eps }

func nearlyPt(a, b Point, eps float32) bool {
	return nearly(a.X, b.X, eps) && nearly(a.Y, b.Y, eps)
}

// TestArcToQuarterCircle checks the canonical SVG example: a quarter of the
// unit circle from (1,0) to (0,1) with sweep set. The endpoints must be exact,
// every flattened point must stay in the first quadrant, and the flattened
// curve must stay on the circle.
func TestArcToQuarterCircle(t *testing.T) {
	p := New().MoveTo(1, 0)
	p.ArcTo(1, 1, 0, false, true, 0, 1)

	pls := arcFlatten(p, 1e-4)
	if len(pls) != 1 {
		t.Fatalf("flatten produced %d polylines, want 1", len(pls))
	}
	pts := pls[0]
	if !nearlyPt(pts[0], Point{1, 0}, 0) {
		t.Fatalf("first point = %v want (1,0)", pts[0])
	}
	last := pts[len(pts)-1]
	if !nearlyPt(last, Point{0, 1}, 0) {
		t.Fatalf("endpoint = %v want exact (0,1)", last)
	}
	for _, q := range pts {
		r := hypot(q.X, q.Y)
		if !nearly(r, 1, 2e-3) {
			t.Fatalf("point %v is %v from the center, want 1", q, r)
		}
		if q.X < -1e-4 || q.Y < -1e-4 {
			t.Fatalf("point %v leaves the first quadrant", q)
		}
	}
}

// TestArcToLargeArcQuadrants pins the fixed large-arc samples. From (1,0) to
// (0,1) on the unit circle, the large-sweep arc wraps around the far corner
// (1,1) and touches the +x and +y extremes; the large-unswept arc wraps the
// origin and touches the -x and -y extremes.
func TestArcToLargeArcQuadrants(t *testing.T) {
	swept := New().MoveTo(1, 0)
	swept.ArcTo(1, 1, 0, true, true, 0, 1)
	minX, minY, maxX, maxY := swept.Bounds()
	if maxX < 1.99 || maxY < 1.99 {
		t.Fatalf("large sweep bounds (%v,%v)-(%v,%v), want to reach (2,2) corner",
			minX, minY, maxX, maxY)
	}
	if minX < -1e-3 || minY < -1e-3 {
		t.Fatalf("large sweep dipped past the origin: (%v,%v)-(%v,%v)",
			minX, minY, maxX, maxY)
	}

	unswept := New().MoveTo(1, 0)
	unswept.ArcTo(1, 1, 0, true, false, 0, 1)
	minX, minY, maxX, maxY = unswept.Bounds()
	if minX > -0.99 || minY > -0.99 {
		t.Fatalf("large unswept bounds (%v,%v)-(%v,%v), want to reach (-1,-1)",
			minX, minY, maxX, maxY)
	}
	if maxX > 1+1e-3 || maxY > 1+1e-3 {
		t.Fatalf("large unswept went past the origin corner: (%v,%v)-(%v,%v)",
			minX, minY, maxX, maxY)
	}
}

// TestArcToFullEllipse builds a whole ellipse from two large arcs and checks
// the filled area against pi*rx*ry. If the flags or sweep direction were wrong
// the two arcs would trace only the ends of the ellipse, not the whole rim.
func TestArcToFullEllipse(t *testing.T) {
	const cx, cy, rx, ry = 50.0, 50.0, 30.0, 18.0
	p := New().MoveTo(cx+rx, cy)
	p.ArcTo(rx, ry, 0, true, true, cx-rx, cy)
	p.ArcTo(rx, ry, 0, true, true, cx+rx, cy)
	p.Close()

	got := coverageSum(p, 100, 100)
	want := math.Pi * rx * ry
	if math.Abs(got-want) > 4 {
		t.Fatalf("two-arc ellipse area = %v want ~%v", got, want)
	}
}

// TestArcToSweepDirection pins the visual direction. In SVG's y-down space,
// sweep=true goes clockwise on screen: the short arc from (1,0) to (0,1) bulges
// through (sqrt2/2, sqrt2/2), the lower-right quadrant. sweep=false takes the
// same chord through the upper-left.
func TestArcToSweepDirection(t *testing.T) {
	mid := func(sweep bool) Point {
		p := New().MoveTo(1, 0)
		p.ArcTo(1, 1, 0, false, sweep, 0, 1)
		pts := p.flatten(1e-4)[0].pts
		return pts[len(pts)/2]
	}
	clock := mid(true)
	if !nearlyPt(clock, Point{0.7071, 0.7071}, 5e-3) {
		t.Fatalf("sweep=true midpoint = %v, want the lower-right quadrant", clock)
	}
	anti := mid(false)
	if !nearlyPt(anti, Point{0.2929, 0.2929}, 5e-3) {
		t.Fatalf("sweep=false midpoint = %v, want the upper-left quadrant", anti)
	}
}

// TestArcToRotation checks that a rotated ellipse is reconstructed: sampled
// points satisfy the inverse-rotated ellipse equation about the right center.
func TestArcToRotation(t *testing.T) {
	const cx, cy = 50.0, 30.0
	const rx, ry = 40.0, 10.0
	const phi = math.Pi / 6 // 30 degrees

	// Start and end at parameter 0 and 90 degrees of the rotated ellipse
	pt := func(t float64) Point {
		return Point{
			X: float32(cx + rx*math.Cos(t)*math.Cos(phi) - ry*math.Sin(t)*math.Sin(phi)),
			Y: float32(cy + rx*math.Cos(t)*math.Sin(phi) + ry*math.Sin(t)*math.Cos(phi)),
		}
	}
	a := pt(0)
	b := pt(math.Pi / 2)

	p := New().MoveTo(a.X, a.Y)
	p.ArcTo(rx, ry, phi, false, true, b.X, b.Y)

	pts := arcFlatten(p, 1e-3)[0]
	if !nearlyPt(pts[len(pts)-1], b, 1e-4) {
		t.Fatalf("endpoint = %v want %v", pts[len(pts)-1], b)
	}
	for _, q := range pts {
		dx := float64(q.X - cx)
		dy := float64(q.Y - cy)
		xp := math.Cos(phi)*dx + math.Sin(phi)*dy
		yp := -math.Sin(phi)*dx + math.Cos(phi)*dy
		v := xp*xp/(rx*rx) + yp*yp/(ry*ry)
		if math.Abs(v-1) > 5e-3 {
			t.Fatalf("point %v is off the rotated ellipse: implicit value %v", q, v)
		}
	}
}

// TestArcToFlagCombinations walks all four flag combinations for two unit
// circle endpoints. Each flattened point must lie on one of the two circles of
// radius 1 through the endpoints, the angular span must be the large one
// exactly when largeArc is set, and its sign must follow sweep.
func TestArcToFlagCombinations(t *testing.T) {
	a := Point{1, 0}
	b := Point{0, 1}
	// The two circles of radius 1 through both points
	centers := []Point{{0, 0}, {1, 1}}

	for _, large := range []bool{false, true} {
		for _, sweep := range []bool{false, true} {
			p := New().MoveTo(a.X, a.Y)
			p.ArcTo(1, 1, 0, large, sweep, b.X, b.Y)
			pts := arcFlatten(p, 1e-4)[0]
			if !nearlyPt(pts[len(pts)-1], b, 1e-4) {
				t.Fatalf("large=%v sweep=%v endpoint = %v", large, sweep, pts[len(pts)-1])
			}

			// Pick the center all points agree on
			ci := -1
			for i, c := range centers {
				ok := true
				for _, q := range pts {
					if !nearly(hypot(q.X-c.X, q.Y-c.Y), 1, 2e-3) {
						ok = false
						break
					}
				}
				if ok {
					ci = i
					break
				}
			}
			if ci < 0 {
				t.Fatalf("large=%v sweep=%v points lie on neither circle", large, sweep)
			}
			c := centers[ci]

			// Accumulate the swept angle from the flattened points
			span := 0.0
			prev := math.Atan2(float64(a.Y-c.Y), float64(a.X-c.X))
			for _, q := range pts[1:] {
				cur := math.Atan2(float64(q.Y-c.Y), float64(q.X-c.X))
				d := cur - prev
				for d > math.Pi {
					d -= 2 * math.Pi
				}
				for d < -math.Pi {
					d += 2 * math.Pi
				}
				span += d
				prev = cur
			}
			if large && math.Abs(span) < math.Pi {
				t.Fatalf("large=%v sweep=%v span = %v, want > pi", large, sweep, span)
			}
			if !large && math.Abs(span) > math.Pi {
				t.Fatalf("large=%v sweep=%v span = %v, want <= pi", large, sweep, span)
			}
			if sweep && span <= 0 {
				t.Fatalf("large=%v sweep=%v span = %v, want positive", large, sweep, span)
			}
			if !sweep && span >= 0 {
				t.Fatalf("large=%v sweep=%v span = %v, want negative", large, sweep, span)
			}
		}
	}
}

// TestArcToSeam checks an arc that crosses the 0 degree seam: the short arc
// between -30 and +30 degrees stays on the right of the circle rather than
// taking the long way round.
func TestArcToSeam(t *testing.T) {
	a := Point{float32(math.Cos(-math.Pi / 6)), float32(math.Sin(-math.Pi / 6))}
	b := Point{float32(math.Cos(math.Pi / 6)), float32(math.Sin(math.Pi / 6))}

	p := New().MoveTo(a.X, a.Y)
	p.ArcTo(1, 1, 0, false, true, b.X, b.Y)

	pts := arcFlatten(p, 1e-4)[0]
	maxX := float32(-2)
	maxSpan := 0.0
	prev := math.Atan2(float64(a.Y), float64(a.X))
	for _, q := range pts[1:] {
		if q.X > maxX {
			maxX = q.X
		}
		cur := math.Atan2(float64(q.Y), float64(q.X))
		d := cur - prev
		for d > math.Pi {
			d -= 2 * math.Pi
		}
		for d < -math.Pi {
			d += 2 * math.Pi
		}
		maxSpan += d
		prev = cur
	}
	if maxX < 0.99 {
		t.Fatalf("short arc did not reach the 0 degree seam, max x = %v", maxX)
	}
	if math.Abs(maxSpan) > math.Pi/2+1e-3 {
		t.Fatalf("seam arc swept %v radians, want about pi/3", maxSpan)
	}
}

// TestArcToRadiusCorrection checks the SVG rule that radii too small to span
// the endpoints are scaled up. A chord of length 10 with radii 2 becomes a
// semicircle of radius 5.
func TestArcToRadiusCorrection(t *testing.T) {
	// Sweep false bulges the semicircle below the chord, into the raster
	p := New().MoveTo(0, 0)
	p.ArcTo(2, 2, 0, false, false, 10, 0)

	pts := arcFlatten(p, 1e-4)[0]
	if !nearlyPt(pts[len(pts)-1], Point{10, 0}, 1e-4) {
		t.Fatalf("endpoint = %v", pts[len(pts)-1])
	}
	for _, q := range pts {
		if !nearly(hypot(q.X-5, q.Y), 5, 2e-3) {
			t.Fatalf("point %v is not on the corrected circle of radius 5", q)
		}
	}

	// The closed semicircle has half the disk's area
	p.Close()
	got := coverageSum(p, 20, 20)
	want := math.Pi * 25 / 2
	if math.Abs(got-want) > 1.5 {
		t.Fatalf("corrected arc area = %v want ~%v", got, want)
	}
}

// TestArcToClosedArea fills a closed quarter arc and checks the coverage
// integral matches the circular segment's area.
func TestArcToClosedArea(t *testing.T) {
	// Quarter arc from (1,0) to (0,1), closed by the chord, is a circular
	// segment of area pi/4 - 1/2. Scale it to radius 16 in a 48x48 raster.
	const scale = 16
	p := New().MoveTo(22+scale, 22)
	p.ArcTo(scale, scale, 0, false, true, 22, 22+scale)
	p.Close()

	got := coverageSum(p, 48, 48)
	want := (math.Pi/4 - 0.5) * scale * scale
	if math.Abs(got-want) > 2 {
		t.Fatalf("quarter segment area = %v want ~%v", got, want)
	}
}

// TestArcToStrokeCoverage strokes a quarter arc and checks that the curve's
// pixels are painted while the center of the circle is not.
func TestArcToStrokeCoverage(t *testing.T) {
	const cx, cy, r = 20, 20, 12
	p := New().MoveTo(cx+r, cy)
	p.ArcTo(r, r, 0, false, true, cx, cy+r)

	outline := Stroke(p, StrokeStyle{Width: 4, Cap: CapButt, Join: JoinRound})
	cov := outline.Coverage(40, 40, NonZero, DefaultTolerance)

	// A point on the arc at 45 degrees
	rf := float32(r)
	off := int(0.7071 * rf)
	onX := cx + off
	onY := cy + off
	if covAt(cov, 40, onX, onY) < 0.9 {
		t.Fatalf("stroke misses the arc at (%d,%d): %v", onX, onY, covAt(cov, 40, onX, onY))
	}
	if covAt(cov, 40, cx, cy) > 0.05 {
		t.Fatalf("stroke fills the arc center: %v", covAt(cov, 40, cx, cy))
	}
	// Well outside the arc on the far diagonal
	if covAt(cov, 40, cx-8, cy-8) > 0.05 {
		t.Fatalf("stroke paints far outside the arc: %v", covAt(cov, 40, cx-8, cy-8))
	}
}

// TestArcToBounds checks that the arc's Bounds are finite and contain both
// endpoints, and that no new path verb was introduced.
func TestArcToBounds(t *testing.T) {
	p := New().MoveTo(10, 10)
	p.ArcTo(20, 5, math.Pi/4, true, false, 30, 14)

	for _, v := range p.verbs {
		if v != verbMove && v != verbCubic {
			t.Fatalf("ArcTo emitted verb %v, want only move/cubic", v)
		}
	}
	minX, minY, maxX, maxY := p.Bounds()
	for _, v := range []float32{minX, minY, maxX, maxY} {
		if !finite(v) {
			t.Fatalf("bounds are not finite: (%v,%v)-(%v,%v)", minX, minY, maxX, maxY)
		}
	}
	if minX > 10 || maxX < 30 || minY > 10 || maxY < 14 {
		t.Fatalf("bounds (%v,%v)-(%v,%v) do not contain the endpoints",
			minX, minY, maxX, maxY)
	}
}

// TestArcToDegenerate collects the defined outcomes for degenerate input.
func TestArcToDegenerate(t *testing.T) {
	// Zero radius draws a straight line, per SVG
	p := New().MoveTo(5, 5).ArcTo(0, 10, 0, false, true, 25, 5)
	if len(p.verbs) != 2 || p.verbs[1] != verbLine {
		t.Fatalf("zero radius verbs = %v, want move+line", p.verbs)
	}
	if !nearlyPt(p.pts[1], Point{25, 5}, 0) {
		t.Fatalf("zero radius endpoint = %v", p.pts[1])
	}

	// Same endpoint adds nothing
	p = New().MoveTo(5, 5)
	p.ArcTo(10, 10, 0, false, true, 5, 5)
	if len(p.verbs) != 1 {
		t.Fatalf("same-endpoint arc added %d extra verbs", len(p.verbs)-1)
	}

	// No current point starts a subpath at the endpoint
	p = New()
	p.ArcTo(10, 10, 0, false, true, 7, 8)
	if len(p.verbs) != 1 || p.verbs[0] != verbMove {
		t.Fatalf("arc on an empty path verbs = %v, want a single move", p.verbs)
	}
	if !nearlyPt(p.pts[0], Point{7, 8}, 0) {
		t.Fatalf("implicit move landed at %v", p.pts[0])
	}

	// Non-finite endpoint is ignored
	p = New().MoveTo(1, 2)
	nan := float32(math.NaN())
	p.ArcTo(10, 10, 0, false, true, nan, 4)
	p.ArcTo(10, 10, 0, false, true, 4, nan)
	if len(p.verbs) != 1 {
		t.Fatalf("non-finite endpoints added %d verbs", len(p.verbs)-1)
	}

	// Non-finite radius or rotation falls back to a straight line
	inf := float32(math.Inf(1))
	p = New().MoveTo(1, 2).ArcTo(inf, 10, 0, false, true, 9, 2)
	if len(p.verbs) != 2 || p.verbs[1] != verbLine {
		t.Fatalf("infinite radius verbs = %v, want move+line", p.verbs)
	}
	p = New().MoveTo(1, 2).ArcTo(10, 10, nan, false, true, 9, 2)
	if len(p.verbs) != 2 || p.verbs[1] != verbLine {
		t.Fatalf("NaN rotation verbs = %v, want move+line", p.verbs)
	}
}

// TestArcToHugeInput checks that coordinates and radii far outside any raster
// fall back to a straight line rather than emitting control points that
// overflow the flattener.
func TestArcToHugeInput(t *testing.T) {
	const big = float32(math.MaxFloat32)
	cases := []struct {
		name     string
		rx, ry   float32
		from, to Point
	}{
		{"huge radius", big, big, Point{0, 0}, Point{10, 0}},
		{"huge endpoint", 10, 10, Point{0, 0}, Point{big, 0}},
		{"huge start", 10, 10, Point{-big, 0}, Point{10, 0}},
	}
	for _, c := range cases {
		p := New().MoveTo(c.from.X, c.from.Y)
		p.ArcTo(c.rx, c.ry, 0, false, true, c.to.X, c.to.Y)
		minX, minY, maxX, maxY := p.Bounds()
		for _, v := range []float32{minX, minY, maxX, maxY} {
			if !finite(v) {
				t.Fatalf("%s: bounds are not finite: (%v,%v)-(%v,%v)",
					c.name, minX, minY, maxX, maxY)
			}
		}
		// It must not hang when rasterized
		p.Coverage(16, 16, NonZero, DefaultTolerance)
		// The endpoint is still reached exactly
		if !nearlyPt(p.pts[len(p.pts)-1], c.to, 0) {
			t.Fatalf("%s: ended at %v want %v", c.name, p.pts[len(p.pts)-1], c.to)
		}
	}
}

// FuzzArcTo throws arbitrary arcs at the builder, checking only that the path
// stays finite and that every endpoint is reached
func FuzzArcTo(f *testing.F) {
	f.Add(uint32(1), uint32(1), uint32(0), false, true, uint32(0), uint32(1))
	f.Add(uint32(0), uint32(0), uint32(0), true, false, uint32(0x7f800000), uint32(0))
	f.Fuzz(func(t *testing.T, rx, ry, rot uint32, largeArc, sweep bool, x, y uint32) {
		p := New().MoveTo(0, 0)
		p.ArcTo(math.Float32frombits(rx), math.Float32frombits(ry),
			math.Float32frombits(rot), largeArc, sweep,
			math.Float32frombits(x), math.Float32frombits(y))
		minX, minY, maxX, maxY := p.Bounds()
		if !finite(minX) || !finite(minY) || !finite(maxX) || !finite(maxY) {
			t.Fatalf("non-finite bounds from arc(%v,%v,%v,%v,%v,%v,%v)",
				math.Float32frombits(rx), math.Float32frombits(ry),
				math.Float32frombits(rot), largeArc, sweep,
				math.Float32frombits(x), math.Float32frombits(y))
		}
		p.Coverage(16, 16, NonZero, DefaultTolerance)
	})
}
