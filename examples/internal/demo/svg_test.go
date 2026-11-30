package demo

import "testing"

// TestSVGPathArc checks that the arc command is parsed with its radii,
// rotation, and flags, and that the resulting path reaches the endpoint.
func TestSVGPathArc(t *testing.T) {
	// A quarter of the unit circle from (1,0) to (0,1) in SVG user units,
	// scaled by 20 and offset by (5,5)
	p, err := SVGPath("M1 0 A1 1 0 0 1 0 1", 20, 5, 5)
	if err != nil {
		t.Fatalf("SVGPath arc: %v", err)
	}
	minX, minY, maxX, maxY := p.Bounds()
	if minX < 5-0.01 || minY < 5-0.01 || maxX > 25+0.01 || maxY > 25+0.01 {
		t.Fatalf("arc bounds (%v,%v)-(%v,%v) outside the expected quarter box",
			minX, minY, maxX, maxY)
	}
	if maxX < 24.99 || maxY < 24.99 {
		t.Fatalf("arc did not span the quarter: bounds (%v,%v)-(%v,%v)",
			minX, minY, maxX, maxY)
	}
}

// TestSVGPathArcFlagsTogether checks the compressed flag form where a flag is
// run together with the following number, and that the large arc reaches past
// the chord.
func TestSVGPathArcFlagsTogether(t *testing.T) {
	p, err := SVGPath("M1 0A1 1 0 11 0 1", 10, 0, 0)
	if err != nil {
		t.Fatalf("SVGPath compressed arc flags: %v", err)
	}
	_, _, maxX, maxY := p.Bounds()
	if maxX < 19.9 || maxY < 19.9 {
		t.Fatalf("large arc bounds reach (%v,%v), want near (20,20)", maxX, maxY)
	}
}

// TestSVGPathArcRelative checks a lowercase relative arc lands at the offset
// endpoint.
func TestSVGPathArcRelative(t *testing.T) {
	p, err := SVGPath("M0 0m10 10a5 5 0 0 1 0 10", 1, 0, 0)
	if err != nil {
		t.Fatalf("SVGPath relative arc: %v", err)
	}
	minX, _, maxX, maxY := p.Bounds()
	// The arc ends at y 20, sweeping to the +x side of the chord; the initial
	// move at the origin keeps the lower-left corner at (0,0).
	if maxY < 20-0.01 || maxY > 20+0.01 {
		t.Fatalf("relative arc max y = %v, want 20", maxY)
	}
	if maxX < 15-0.01 || maxX > 15+0.01 {
		t.Fatalf("relative arc max x = %v, want 15", maxX)
	}
	if minX != 0 {
		t.Fatalf("relative arc min x = %v, want the initial move at 0", minX)
	}
}

// TestSVGPathArcBadFlag checks that a malformed flag is reported rather than
// silently accepted.
func TestSVGPathArcBadFlag(t *testing.T) {
	if _, err := SVGPath("M0 0 A5 5 0 2 0 10 10", 1, 0, 0); err == nil {
		t.Fatal("SVGPath accepted an out-of-range arc flag")
	}
}
