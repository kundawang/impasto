package path

import (
	"math"
	"testing"
)

func coverageSum(p *Path, w, h int) float64 {
	cov := p.Coverage(w, h, NonZero, DefaultTolerance)
	var s float64
	for _, c := range cov {
		s += float64(c)
	}
	return s
}

func TestStrokeButtLineArea(t *testing.T) {
	p := New().MoveTo(10, 20).LineTo(30, 20)
	out := Stroke(p, StrokeStyle{Width: 4, Cap: CapButt})
	got := coverageSum(out, 40, 40)
	want := 20.0 * 4.0
	if math.Abs(got-want) > 2 {
		t.Fatalf("butt line area = %v want ~%v", got, want)
	}
}

func TestStrokeRoundCapArea(t *testing.T) {
	p := New().MoveTo(10, 20).LineTo(30, 20)
	out := Stroke(p, StrokeStyle{Width: 4, Cap: CapRound})
	got := coverageSum(out, 40, 40)
	// Body plus one full disc from the two half-disc caps
	want := 20.0*4.0 + math.Pi*4.0
	if math.Abs(got-want) > 3 {
		t.Fatalf("round cap area = %v want ~%v", got, want)
	}
}

func TestStrokeSquareCapArea(t *testing.T) {
	p := New().MoveTo(10, 20).LineTo(30, 20)
	out := Stroke(p, StrokeStyle{Width: 4, Cap: CapSquare})
	got := coverageSum(out, 40, 40)
	// Each square cap extends the body by half-width
	want := (20.0 + 4.0) * 4.0
	if math.Abs(got-want) > 3 {
		t.Fatalf("square cap area = %v want ~%v", got, want)
	}
}

func TestStrokeClosedRectFrame(t *testing.T) {
	p := New().Rect(10, 10, 30, 30)
	out := Stroke(p, StrokeStyle{Width: 4, Join: JoinMiter})
	cov := out.Coverage(40, 40, NonZero, DefaultTolerance)
	// A point on the frame line is painted
	if covAt(cov, 40, 10, 20) < 0.9 {
		t.Errorf("frame edge not painted: %v", covAt(cov, 40, 10, 20))
	}
	// The interior of the frame is empty
	if covAt(cov, 40, 20, 20) > 0.05 {
		t.Errorf("frame interior should be empty: %v", covAt(cov, 40, 20, 20))
	}
	// Outside the frame is empty
	if covAt(cov, 40, 2, 2) > 0.05 {
		t.Errorf("outside frame should be empty: %v", covAt(cov, 40, 2, 2))
	}
}

func TestStrokeMiterVsBevelCorner(t *testing.T) {
	// A right-angle corner, the miter tip adds area a bevel does not
	mk := func(j Join) float64 {
		p := New().MoveTo(10, 10).LineTo(30, 10).LineTo(30, 30)
		return coverageSum(Stroke(p, StrokeStyle{Width: 6, Join: j, Cap: CapButt, MiterLimit: 10}), 50, 50)
	}
	miter := mk(JoinMiter)
	bevel := mk(JoinBevel)
	if miter <= bevel {
		t.Fatalf("miter area %v should exceed bevel area %v at a sharp corner", miter, bevel)
	}
}

func TestStrokeDashCoverage(t *testing.T) {
	// A 40-long line dashed 4 on 4 off leaves roughly half painted
	p := New().MoveTo(5, 20).LineTo(45, 20)
	solid := coverageSum(Stroke(p, StrokeStyle{Width: 2, Cap: CapButt}), 50, 40)
	dashed := coverageSum(Stroke(p, StrokeStyle{Width: 2, Cap: CapButt, Dash: []float32{4, 4}}), 50, 40)
	ratio := dashed / solid
	if ratio < 0.4 || ratio > 0.65 {
		t.Fatalf("dashed/solid ratio = %v want ~0.5", ratio)
	}
}

// dashSquare is the fixed sample the seam tests use: a 10x10 square, so a
// perimeter of 40, started at the given vertex so the closing seam moves.
func dashSquare(start int) *Path {
	v := [4][2]float32{{10, 10}, {20, 10}, {20, 20}, {10, 20}}
	p := New().MoveTo(v[start][0], v[start][1])
	for i := 1; i < 4; i++ {
		n := (start + i) % 4
		p.LineTo(v[n][0], v[n][1])
	}
	return p.Close()
}

// squareArc returns the points along the perimeter of the 10x10 square from
// arclength s to e, walking A(10,10) -> B(20,10) -> C(20,20) -> D(10,20). It is
// used by the seam oracle, which places dash boundaries by arclength without
// going through the code under test.
func squareArc(s, e float64) []Point {
	v := []Point{{10, 10}, {20, 10}, {20, 20}, {10, 20}}
	at := func(t float64) Point {
		if t <= 0 {
			return v[0]
		}
		if t >= 40 {
			return v[0]
		}
		i := int(t / 10)
		f := t - float64(i)*10
		a := v[i]
		b := v[(i+1)%4]
		return Point{a.X + float32(f*(float64(b.X)-float64(a.X))/10), a.Y + float32(f*(float64(b.Y)-float64(a.Y))/10)}
	}
	out := []Point{at(s)}
	for i := 1; i < 4; i++ {
		corner := float64(i) * 10
		if corner > s && corner < e {
			out = append(out, v[i])
		}
	}
	out = append(out, at(e))
	return out
}

// oracleDashes independently computes the dashes of a closed square under a
// two-entry on/off pattern, returned as open polylines with the seam-crossing
// dash stitched through the start point. It derives the intervals from modular
// arithmetic on the phase, not from dashRuns.
func oracleDashes(onLen, offLen, offset, length float64) [][]Point {
	period := onLen + offLen
	off := math.Mod(offset, period)
	if off < 0 {
		off += period
	}
	type iv struct{ s, e float64 }
	var ivs []iv
	kmin := int(math.Floor((0+off-onLen)/period)) - 1
	kmax := int(math.Ceil((length+off)/period)) + 1
	for k := kmin; k <= kmax; k++ {
		s := float64(k)*period - off
		e := s + onLen
		if e <= 0 || s >= length {
			continue
		}
		if s < 0 {
			s = 0
		}
		if e > length {
			e = length
		}
		if e > s {
			ivs = append(ivs, iv{s, e})
		}
	}
	// Merge a dash that wraps the seam: the last interval ends at the closing
	// point and the first starts at the opening point, the same physical place.
	var runs [][]Point
	if len(ivs) >= 2 && ivs[0].s <= 0 && ivs[len(ivs)-1].e >= length {
		tail := squareArc(ivs[len(ivs)-1].s, length)
		head := squareArc(0, ivs[0].e)
		merged := append(tail, head[1:]...)
		runs = append(runs, merged)
		ivs = ivs[1 : len(ivs)-1]
	}
	for _, v := range ivs {
		runs = append(runs, squareArc(v.s, v.e))
	}
	return runs
}

func pathOfRuns(runs [][]Point) *Path {
	p := New()
	for _, r := range runs {
		if len(r) < 2 {
			continue
		}
		p.MoveTo(r[0].X, r[0].Y)
		for _, pt := range r[1:] {
			p.LineTo(pt.X, pt.Y)
		}
	}
	return p
}

// TestStrokeDashClosedSeamCoverage compares the dashed closed square against an
// independent decomposition into open dash polylines. The seam-crossing dash is a
// single polyline through the start vertex in the oracle, so if Stroke capped the
// two seam ends instead of joining them, the round caps would add coverage the
// oracle does not have. This is the fixed sample: perimeter 40, 7 on, 5 off,
// round caps, across several offsets.
func TestStrokeDashClosedSeamCoverage(t *testing.T) {
	const onLen, offLen = 7.0, 5.0
	square := dashSquare(0)
	for _, off := range []float32{0, 1, 2, 2.5, 5, 6, 7, 9, 11, -1, -6} {
		style := StrokeStyle{Width: 4, Cap: CapRound, Join: JoinRound, Dash: []float32{onLen, offLen}, DashOffset: off}
		got := Stroke(square, style).Coverage(40, 40, NonZero, DefaultTolerance)

		wantRuns := oracleDashes(onLen, offLen, float64(off), 40)
		want := Stroke(pathOfRuns(wantRuns), StrokeStyle{Width: 4, Cap: CapRound, Join: JoinRound}).Coverage(40, 40, NonZero, DefaultTolerance)
		if d := maxAbs(got, want); d > 2e-2 {
			t.Errorf("offset %v: seam coverage differs from oracle by %v", off, d)
		}
	}
}

// TestStrokeDashSeamIsJoin asserts the structural fix directly: with the fixed
// sample at offset 0 a dash crosses the start vertex (10,10), so no run may end
// or begin there and the vertex must be interior to exactly one run.
func TestStrokeDashSeamIsJoin(t *testing.T) {
	pl := dashSquare(0).flatten(DefaultTolerance)[0]
	runs := dashRuns(pl, StrokeStyle{Width: 4, Dash: []float32{7, 5}, DashOffset: 0})
	seam := Point{10, 10}
	interior, endpoints := 0, 0
	for _, r := range runs {
		for i, pt := range r.pts {
			if pt != seam {
				continue
			}
			if i == 0 || i == len(r.pts)-1 {
				endpoints++
			} else {
				interior++
			}
		}
	}
	if endpoints != 0 {
		t.Errorf("seam vertex appears as a run endpoint %d times; it should be joined, not capped", endpoints)
	}
	if interior != 1 {
		t.Errorf("seam vertex is interior to %d runs, want exactly 1", interior)
	}
}

// maxAbs returns the largest absolute difference between two equal-length slices
func maxAbs(a, b []float32) float32 {
	if len(a) != len(b) {
		return 1
	}
	m := float32(0)
	for i := range a {
		if d := fabs(a[i] - b[i]); d > m {
			m = d
		}
	}
	return m
}

// TestStrokeDashOffsetPeriod checks that offsets are folded by the pattern
// period. A negative offset and one beyond the period must give the same result
// as the equivalent positive phase, for both a closed and an open path.
func TestStrokeDashOffsetPeriod(t *testing.T) {
	style := func(off float32) StrokeStyle {
		return StrokeStyle{Width: 4, Cap: CapRound, Join: JoinRound, Dash: []float32{7, 5}, DashOffset: off}
	}
	paths := map[string]*Path{
		"closed": dashSquare(0),
		"open":   New().MoveTo(5, 20).LineTo(35, 20).LineTo(35, 5),
	}
	for name, p := range paths {
		for _, base := range []float32{0, 2.5, 7, 11} {
			want := Stroke(p, style(base)).Coverage(40, 40, NonZero, DefaultTolerance)
			for _, other := range []float32{base + 12, base + 24, base - 12, base - 60, base + 120} {
				got := Stroke(p, style(other)).Coverage(40, 40, NonZero, DefaultTolerance)
				if d := maxAbs(want, got); d > 1e-4 {
					t.Errorf("%s: offset %v differs from equivalent %v by %v", name, other, base, d)
				}
			}
		}
	}
}

// TestStrokeDashClosedBoundarySeam covers the seam falling exactly on a dash
// boundary. The dashes on either side are separate and must be capped, and the
// seam itself is painted because a dash begins there.
func TestStrokeDashClosedBoundarySeam(t *testing.T) {
	// Perimeter 40 with a 5 on / 5 off pattern puts dash starts at arc 0, 10,
	// 20, 30 and ends at 5, 15, 25, 35, so the seam at arc 0 begins a dash.
	out := Stroke(dashSquare(0), StrokeStyle{Width: 4, Cap: CapButt, Join: JoinMiter, Dash: []float32{5, 5}})
	cov := out.Coverage(40, 40, NonZero, DefaultTolerance)
	if got := covAt(cov, 40, 10, 10); got < 0.5 {
		t.Errorf("seam vertex coverage = %v, want the dash starting there to paint it", got)
	}
	// Arc 33, on the left edge, is inside the dash from arc 30 to 35
	if got := covAt(cov, 40, 10, 17); got < 0.5 {
		t.Errorf("left edge dash missing at (10,17): %v", got)
	}
	// Arc 38, on the left edge, is in the off gap from arc 35 to 40
	if got := covAt(cov, 40, 10, 12); got > 0.5 {
		t.Errorf("left edge gap painted at (10,12): %v", got)
	}
}

// TestStrokeDashDegenerateInputs ensures zero-length segments and invalid dash
// lengths neither hang nor emit non-finite geometry, including when the pattern
// or the offset is far outside the geometry's scale.
func TestStrokeDashDegenerateInputs(t *testing.T) {
	paths := map[string]*Path{
		"closed":   dashSquare(0),
		"open":     New().MoveTo(5, 20).LineTo(45, 20),
		"zero-seg": New().MoveTo(10, 10).LineTo(10, 10).LineTo(20, 10).LineTo(20, 10).LineTo(20, 20),
		"big":      New().Rect(0, 0, 3e30, 3e30),
	}
	dashes := [][]float32{
		{0, 5},
		{0, 0},
		{-3, 5},
		{float32(math.NaN()), 5},
		{float32(math.Inf(1)), 5},
		{1e-9, 1e-9},
		{1e-6, 1e-6},
	}
	offsets := []float32{0, 1, -7, float32(math.NaN()), 3e38}
	for pname, p := range paths {
		for _, dash := range dashes {
			for _, off := range offsets {
				style := StrokeStyle{Width: 2, Cap: CapRound, Dash: dash, DashOffset: off}
				out := Stroke(p, style)
				for _, pt := range out.pts {
					if math.IsNaN(float64(pt.X)) || math.IsInf(float64(pt.X), 0) ||
						math.IsNaN(float64(pt.Y)) || math.IsInf(float64(pt.Y), 0) {
						t.Fatalf("%s dash %v offset %v produced non-finite point %v", pname, dash, off, pt)
					}
				}
				// Rasterizing must terminate too
				out.Coverage(48, 48, NonZero, DefaultTolerance)
			}
		}
	}
}

// TestStrokeNoDashUnchanged pins the undashed path to its previous rendering:
// a solid closed loop stays a single closed run with no caps at the seam.
func TestStrokeNoDashUnchanged(t *testing.T) {
	pl := dashSquare(0).flatten(DefaultTolerance)[0]
	runs := dashRuns(pl, StrokeStyle{Width: 2})
	if len(runs) != 1 || !runs[0].closed {
		t.Fatalf("undashed closed loop should stay one closed run, got %d runs (closed=%v)", len(runs), runs[0].closed)
	}
}

// TestStrokeDashOpenUnchanged checks that dashing an open path still yields open
// runs terminated by caps, as before.
func TestStrokeDashOpenUnchanged(t *testing.T) {
	pl := New().MoveTo(5, 20).LineTo(45, 20).flatten(DefaultTolerance)[0]
	runs := dashRuns(pl, StrokeStyle{Width: 2, Dash: []float32{4, 4}})
	if len(runs) == 0 {
		t.Fatal("open dashed path produced no runs")
	}
	for i, r := range runs {
		if r.closed {
			t.Errorf("run %d on an open path is marked closed", i)
		}
	}
}
