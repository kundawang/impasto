package path

import "math"

// arcMaxCoord bounds the coordinates of an arc. Coordinates this large are far
// outside any real raster, and the flattening recursion computes products and
// midpoints that can overflow float32 at extreme magnitudes, which would leave
// a curve that never subdivides to within tolerance. Beyond this bound ArcTo
// falls back to a straight line, which is stable and still reaches the endpoint.
const arcMaxCoord = 1e6

// ArcTo appends an elliptical arc from the current point to (x,y). The arc is
// described the way SVG's "A" command describes one: by its two radii, the
// rotation of the ellipse's x axis in radians, and the large-arc and sweep
// flags, which together select one of the four arcs with those endpoints.
//
// The arc is emitted as cubic beziers, at most one per quarter turn, and lands
// exactly on (x,y). It therefore connects to the current subpath and takes part
// in Fill, Stroke, Coverage, and Bounds exactly like a path built from CubicTo;
// the path is stored as ordinary cubic segments and no new path state is
// introduced.
//
// Radii too small to reach between the endpoints are scaled up per the SVG
// rules, which never changes the endpoints, only the ellipse. Degenerate input
// has defined behavior rather than producing non-finite geometry:
//
//   - A zero radius draws a straight line to the endpoint, as SVG specifies.
//   - An endpoint equal to the current point adds no segment.
//   - A non-finite endpoint adds nothing, and a non-finite radius or rotation
//     falls back to a straight line.
//   - Coordinates or radii beyond a million pixels fall back to a straight
//     line. That is far outside any raster, and the guard keeps huge inputs
//     from overflowing the flattening arithmetic.
//   - With no current point the arc cannot be placed, so it starts a subpath at
//     the endpoint, matching the implicit move of the other segment builders.
func (p *Path) ArcTo(rx, ry, rotation float32, largeArc, sweep bool, x, y float32) *Path {
	if !finite(x) || !finite(y) {
		return p
	}
	if !p.hasCur || !finite(p.cur.X) || !finite(p.cur.Y) {
		return p.MoveTo(x, y)
	}
	if p.cur.X == x && p.cur.Y == y {
		return p
	}
	if !finite(rx) || !finite(ry) || !finite(rotation) {
		return p.LineTo(x, y)
	}
	rx = fabs(rx)
	ry = fabs(ry)
	if rx == 0 || ry == 0 {
		return p.LineTo(x, y)
	}
	if rx > arcMaxCoord || ry > arcMaxCoord ||
		fabs(p.cur.X) > arcMaxCoord || fabs(p.cur.Y) > arcMaxCoord ||
		fabs(x) > arcMaxCoord || fabs(y) > arcMaxCoord {
		return p.LineTo(x, y)
	}

	sx, sy := float64(p.cur.X), float64(p.cur.Y)
	ex, ey := float64(x), float64(y)
	rrx, rry := float64(rx), float64(ry)
	cosPhi, sinPhi := math.Cos(float64(rotation)), math.Sin(float64(rotation))

	// Endpoint to center parameterization, SVG 1.1 appendix F.6.5. Everything
	// is computed in float64 so the seam and radius corrections stay accurate
	// for the full float32 input range.
	dx2 := (sx - ex) / 2
	dy2 := (sy - ey) / 2
	x1p := cosPhi*dx2 + sinPhi*dy2
	y1p := -sinPhi*dx2 + cosPhi*dy2

	// Grow radii that cannot span the endpoints, the SVG correction
	lambda := x1p*x1p/(rrx*rrx) + y1p*y1p/(rry*rry)
	if lambda > 1 {
		s := math.Sqrt(lambda)
		rrx *= s
		rry *= s
	}

	// The two candidate centers lie on a line through the chord midpoint. The
	// flags pick a side: the + root when they differ, the - root when equal.
	num := rrx*rrx*rry*rry - rrx*rrx*y1p*y1p - rry*rry*x1p*x1p
	den := rrx*rrx*y1p*y1p + rry*rry*x1p*x1p
	coef := float64(0)
	if den > 0 {
		ratio := num / den
		if ratio < 0 {
			ratio = 0
		}
		coef = math.Sqrt(ratio)
		if largeArc == sweep {
			coef = -coef
		}
	}
	cxp := coef * (rrx * y1p / rry)
	cyp := coef * (-rry * x1p / rrx)
	cx := cosPhi*cxp - sinPhi*cyp + (sx+ex)/2
	cy := sinPhi*cxp + cosPhi*cyp + (sy+ey)/2

	// Start angle and sweep. atan2 keeps the angles in (-pi,pi], so an arc
	// crossing the 0 degree seam keeps its short direction; only a mismatch
	// with the sweep flag promotes it to the complementary turn.
	ux := (x1p - cxp) / rrx
	uy := (y1p - cyp) / rry
	vx := (-x1p - cxp) / rrx
	vy := (-y1p - cyp) / rry
	theta1 := vectorAngle(1, 0, ux, uy)
	delta := vectorAngle(ux, uy, vx, vy)
	if !sweep && delta > 0 {
		delta -= 2 * math.Pi
	}
	if sweep && delta < 0 {
		delta += 2 * math.Pi
	}

	// At most a quarter turn per cubic keeps the radial error negligible, and
	// larger sweeps were already reduced to a single turn by the flags.
	n := int(math.Ceil(math.Abs(delta) / (math.Pi / 2)))
	if n < 1 {
		n = 1
	}
	step := delta / float64(n)
	alpha := 4.0 / 3.0 * math.Tan(step/4)

	t0 := theta1
	for i := 0; i < n; i++ {
		t1 := t0 + step
		cos0, sin0 := math.Cos(t0), math.Sin(t0)
		cos1, sin1 := math.Cos(t1), math.Sin(t1)

		p0x := cx + rrx*cos0*cosPhi - rry*sin0*sinPhi
		p0y := cy + rrx*cos0*sinPhi + rry*sin0*cosPhi
		p1x := cx + rrx*cos1*cosPhi - rry*sin1*sinPhi
		p1y := cy + rrx*cos1*sinPhi + rry*sin1*cosPhi

		// Tangents of the parametric ellipse at each end set the control points
		d0x := -rrx*sin0*cosPhi - rry*cos0*sinPhi
		d0y := -rrx*sin0*sinPhi + rry*cos0*cosPhi
		d1x := -rrx*sin1*cosPhi - rry*cos1*sinPhi
		d1y := -rrx*sin1*sinPhi + rry*cos1*cosPhi

		c1x := p0x + alpha*d0x
		c1y := p0y + alpha*d0y
		c2x := p1x - alpha*d1x
		c2y := p1y - alpha*d1y
		endx, endy := p1x, p1y
		if i == n-1 {
			// Land exactly on the requested endpoint
			endx, endy = ex, ey
		}

		if !finite64(c1x) || !finite64(c1y) || !finite64(c2x) || !finite64(c2y) ||
			!finite64(endx) || !finite64(endy) ||
			!finite(float32(c1x)) || !finite(float32(c1y)) ||
			!finite(float32(c2x)) || !finite(float32(c2y)) ||
			!finite(float32(endx)) || !finite(float32(endy)) {
			// Overflow would poison Bounds and the rasterizer
			return p.LineTo(x, y)
		}
		p.CubicTo(float32(c1x), float32(c1y), float32(c2x), float32(c2y), float32(endx), float32(endy))
		t0 = t1
	}
	return p
}

// vectorAngle returns the signed angle from vector u to vector v, in (-pi,pi]
func vectorAngle(ux, uy, vx, vy float64) float64 {
	return math.Atan2(ux*vy-uy*vx, ux*vx+uy*vy)
}

// finite reports whether v is neither NaN nor an infinity
func finite(v float32) bool {
	return !math.IsNaN(float64(v)) && !math.IsInf(float64(v), 0)
}

// finite64 is finite for float64 values
func finite64(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}
