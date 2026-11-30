package mask

import (
	"image"
	"testing"

	"github.com/odevine/impasto/path"
	"github.com/odevine/impasto/raster"
)

// TestBoolGrayValues pins the four operations against two fixed grayscale
// masks, 0.5 and 0.25, combined as alpha rather than binarized
func TestBoolGrayValues(t *testing.T) {
	a := NewRasterMask([]float32{0.5}, 1, 1)
	b := NewRasterMask([]float32{0.25}, 1, 1)
	cases := []struct {
		op   BoolOp
		want float32
	}{
		{Union, 0.625},      // 0.5 + 0.25 − 0.125
		{Intersect, 0.125},  // 0.5 · 0.25
		{Difference, 0.375}, // 0.5 · (1 − 0.25)
		{XOR, 0.5},          // 0.5·0.75 + 0.25·0.5
	}
	for _, c := range cases {
		got := Combine(c.op, a, b).Coverage(0, 0)
		if !eq(got, c.want) {
			t.Errorf("op %d: coverage = %v want %v", c.op, got, c.want)
		}
	}
}

// TestBoolNestsMaskKinds combines a raster, a vector, and a func mask, with a
// Bool inside a Bool, and checks the value against the same expression
// computed by hand
func TestBoolNestsMaskKinds(t *testing.T) {
	r := NewRasterMask([]float32{0.5}, 1, 1)
	v := NewVectorMask(path.New().Rect(0, 0, 1, 1), 1, 1, path.NonZero)
	f := FuncMask(func(x, y int) float32 { return 0.25 })
	inner := Combine(Difference, r, f)   // 0.5 · 0.75 = 0.375
	outer := Combine(Union, inner, v, f) // union(0.375, 1, 0.25)
	got := outer.Coverage(0, 0)
	want := float32(1) // union with the fully covered rect is 1
	if !eq(got, want) {
		t.Fatalf("nested coverage = %v want %v", got, want)
	}

	// Same nest without the vector member: union(0.375, 0.25) = 0.53125
	got = Combine(Union, inner, f).Coverage(0, 0)
	if !eq(got, 0.53125) {
		t.Fatalf("nested coverage = %v want 0.53125", got)
	}
}

// TestBoolReadsOnlyItsInputs requires combining to leave the member masks
// untouched
func TestBoolReadsOnlyItsInputs(t *testing.T) {
	covA := []float32{0.5, 0.75, 0.25, 1}
	covB := []float32{0.25, 0.5, 0.5, 0.75}
	a := NewRasterMask(covA, 2, 2)
	b := NewRasterMask(covB, 2, 2)
	m := Combine(XOR, a, b)
	for y := 0; y < 2; y++ {
		for x := 0; x < 2; x++ {
			m.Coverage(x, y)
		}
	}
	for i := range covA {
		if a.Cov[i] != covA[i] || b.Cov[i] != covB[i] {
			t.Fatalf("input coverage mutated at %d", i)
		}
	}
}

// TestBoolIntersectMatchesMulti pins Intersect to the established Multi
// product so the old semantics stay available unchanged
func TestBoolIntersectMatchesMulti(t *testing.T) {
	a := FuncMask(func(x, y int) float32 { return float32((x+y)%5) / 4 })
	b := FuncMask(func(x, y int) float32 { return float32((x*7+y*3)%9) / 8 })
	bo := Combine(Intersect, a, b)
	mu := Multi{a, b}
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			if bo.Coverage(x, y) != mu.Coverage(x, y) {
				t.Fatalf("(%d,%d): intersect %v != multi %v", x, y, bo.Coverage(x, y), mu.Coverage(x, y))
			}
		}
	}
}

// TestBoolApplyAtConsistent applies a combined mask to a tall buffer outright
// and to a window of it through ApplyAt with a non-zero origin, and requires
// identical pixels. The height forces ApplyAt down its parallel path
func TestBoolApplyAtConsistent(t *testing.T) {
	r := FuncMask(func(x, y int) float32 { return float32((x*5+y*3)%11) / 10 })
	v := FuncMask(func(x, y int) float32 { return float32((x*x+y)%7) / 6 })
	m := Combine(Union, Combine(Difference, r, v), v)

	const w, h = 24, 128
	full := raster.MustNewBuffer(w, h)
	for i := range full.Pix {
		full.Pix[i] = 0.5
	}
	want := full.Clone()
	Apply(want, m)

	const ox, oy, ww, hh = 7, 30, 13, 64
	part := raster.MustNewBuffer(ww, hh)
	for i := range part.Pix {
		part.Pix[i] = 0.5
	}
	ApplyAt(part, m, image.Pt(ox, oy))
	for y := 0; y < hh; y++ {
		for x := 0; x < ww; x++ {
			wr, wg, wb, wa := want.At(x+ox, y+oy)
			gr, gg, gb, ga := part.At(x, y)
			if wr != gr || wg != gg || wb != gb || wa != ga {
				t.Fatalf("(%d,%d): got %v %v %v %v, want %v %v %v %v",
					x, y, gr, gg, gb, ga, wr, wg, wb, wa)
			}
		}
	}
}

// TestBoolApplyKeepsPremultiplied runs a combined mask over a semi-transparent
// layer and checks the premultiplied result channel by channel
func TestBoolApplyKeepsPremultiplied(t *testing.T) {
	buf := raster.MustNewBuffer(2, 1)
	// Straight color 0.8/0.6/0.4 at alpha 0.5, stored premultiplied
	buf.Set(0, 0, 0.4, 0.3, 0.2, 0.5)
	buf.Set(1, 0, 0.4, 0.3, 0.2, 0.5)
	a := NewRasterMask([]float32{0.5, 0.5}, 2, 1)
	b := NewRasterMask([]float32{0.25, 0}, 2, 1)
	Apply(buf, Combine(Union, a, b))

	// Coverage 0.625: every channel scales by it
	r, g, bl, al := buf.At(0, 0)
	if !eq(r, 0.25) || !eq(g, 0.1875) || !eq(bl, 0.125) || !eq(al, 0.3125) {
		t.Errorf("union over translucent pixel = %v,%v,%v,%v", r, g, bl, al)
	}
	if r > al+1e-6 || g > al+1e-6 || bl > al+1e-6 {
		t.Error("combination broke the premultiplication invariant")
	}
	// Coverage 0.5 · 1 = 0.5 where the second mask is empty
	_, _, _, al2 := buf.At(1, 0)
	if !eq(al2, 0.25) {
		t.Errorf("second pixel alpha = %v want 0.25", al2)
	}
}
