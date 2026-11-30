package effects

import (
	"math/rand"
	"testing"
)

// refMinmaxH and refMinmaxV are verbatim copies of the original O(r) per-pixel
// implementation, kept as the oracle for the fast passes.
func refMinmaxH(src []float32, w, h, r int, max bool) []float32 {
	dst := make([]float32, len(src))
	for y := 0; y < h; y++ {
		row := y * w
		for x := 0; x < w; x++ {
			v := edgeVal(max)
			for k := -r; k <= r; k++ {
				xx := x + k
				var s float32
				if xx >= 0 && xx < w {
					s = src[row+xx]
				}
				v = pick(v, s, max)
			}
			dst[row+x] = v
		}
	}
	return dst
}

func refMinmaxV(src []float32, w, h, r int, max bool) []float32 {
	dst := make([]float32, len(src))
	for x := 0; x < w; x++ {
		for y := 0; y < h; y++ {
			v := edgeVal(max)
			for k := -r; k <= r; k++ {
				yy := y + k
				var s float32
				if yy >= 0 && yy < h {
					s = src[yy*w+x]
				}
				v = pick(v, s, max)
			}
			dst[y*w+x] = v
		}
	}
	return dst
}

func refMorph(src []float32, w, h, r int, max bool) []float32 {
	return refMinmaxV(refMinmaxH(src, w, h, r, max), w, h, r, max)
}

func edgeVal(max bool) float32 {
	if max {
		return 0
	}
	return 1
}

// testCov builds a coverage field mixing opaque, clear, and semi-transparent
// pixels, including values just outside [0,1] to exercise the seed handling.
func testCov(w, h int, seed int64) []float32 {
	rng := rand.New(rand.NewSource(seed))
	cov := make([]float32, w*h)
	for i := range cov {
		switch rng.Intn(5) {
		case 0:
			cov[i] = 0
		case 1:
			cov[i] = 1
		case 2:
			cov[i] = -0.25
		case 3:
			cov[i] = 1.25
		default:
			cov[i] = rng.Float32()
		}
	}
	return cov
}

func sameFloat32(t *testing.T, got, want []float32, what string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: length %d want %d", what, len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s: index %d = %v want %v", what, i, got[i], want[i])
		}
	}
}

// TestMorphMatchesReference exercises the fast passes against the original on
// a grid of shapes and radii: square, wide, tall, tiny, and radii from zero
// through larger-than-canvas.
func TestMorphMatchesReference(t *testing.T) {
	sizes := [][2]int{
		{1, 1}, {1, 7}, {7, 1}, {2, 2}, {3, 5}, {5, 3},
		{16, 9}, {9, 16}, {17, 17}, {33, 20}, {64, 64}, {60, 60},
	}
	for _, sz := range sizes {
		w, h := sz[0], sz[1]
		src := testCov(w, h, int64(w*131+h))
		for r := 0; r <= maxInt(w, h)+3; r++ {
			for _, max := range []bool{true, false} {
				got := func() []float32 {
					if max {
						return dilate(src, w, h, r)
					}
					return erode(src, w, h, r)
				}()
				want := refMorph(src, w, h, r, max)
				// dilate/erode return the input slice itself at r<=0
				if r <= 0 {
					if &got[0] != &src[0] {
						t.Fatalf("%dx%d r=%d max=%v: r<=0 should return input unchanged", w, h, r, max)
					}
					continue
				}
				sameFloat32(t, got, want, "morph")
			}
		}
	}
}

// TestMorphReferenceSmallWindows walks every window alignment on a fixed small
// mask so every block boundary and both padding edges are hit.
func TestMorphReferenceSmallWindows(t *testing.T) {
	const w, h = 11, 9
	// A fixed, structured mask: a diagonal plus a solid corner.
	src := make([]float32, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := float32(0)
			if x == y {
				v = 1
			}
			if x >= 7 && y >= 6 {
				v = 0.5
			}
			src[y*w+x] = v
		}
	}
	for r := 0; r <= 12; r++ {
		for _, max := range []bool{true, false} {
			var got []float32
			if max {
				got = dilate(src, w, h, r)
			} else {
				got = erode(src, w, h, r)
			}
			sameFloat32(t, got, refMorph(src, w, h, r, max), "small window")
		}
	}
}

// TestMorphDoesNotMutateInput verifies the input field is untouched.
func TestMorphDoesNotMutateInput(t *testing.T) {
	const w, h = 23, 19
	src := testCov(w, h, 7)
	orig := append([]float32(nil), src...)
	dilate(src, w, h, 5)
	erode(src, w, h, 5)
	sameFloat32(t, src, orig, "input after morph")
}

// TestMorphZeroRadiusAliasesInput documents the existing contract that a
// non-positive radius hands the same slice back rather than a copy, so a
// caller that mutates the result also mutates its input. That is unchanged.
func TestMorphZeroRadiusAliasesInput(t *testing.T) {
	src := []float32{0.1, 0.2, 0.3, 0.4}
	if got := dilate(src, 2, 2, 0); &got[0] != &src[0] {
		t.Fatal("dilate r=0 should return the input slice")
	}
	if got := erode(src, 2, 2, 0); &got[0] != &src[0] {
		t.Fatal("erode r=0 should return the input slice")
	}
}

// TestMorphRadiusLargerThanCanvas covers both dimensions where the window
// spans the entire line, and where it spans one axis but not the other.
func TestMorphRadiusLargerThanCanvas(t *testing.T) {
	for _, sz := range [][2]int{{1, 1}, {4, 1}, {1, 4}, {5, 3}} {
		w, h := sz[0], sz[1]
		src := []float32{0, 0.25, 0.5, 0.75, 1, 0.9, 0.1, 0.6, 0.3, 0.8, 0.4, 0.2, 0.7, 0.55, 0.45}
		src = src[:w*h]
		for _, r := range []int{maxInt(w, h), maxInt(w, h) + 1, 100} {
			for _, max := range []bool{true, false} {
				var got []float32
				if max {
					got = dilate(src, w, h, r)
				} else {
					got = erode(src, w, h, r)
				}
				sameFloat32(t, got, refMorph(src, w, h, r, max), "radius > canvas")
			}
		}
	}
}

// TestMorphSemiTransparentSpot checks a hand-computed case so the oracle is
// not the only guard: a single 0.5 pixel dilated by r=1 spreads exact max to
// its 4-neighbours and diagonals, eroded by r=1 pulls a surrounded 0.5 down to
// zero at the centre.
func TestMorphSemiTransparentSpot(t *testing.T) {
	src := make([]float32, 9)
	src[4] = 0.5
	got := dilate(src, 3, 3, 1)
	for i, v := range got {
		if v != 0.5 {
			t.Fatalf("dilate r=1 index %d = %v want 0.5", i, v)
		}
	}
	got = erode(src, 3, 3, 1)
	for i, v := range got {
		if v != 0 {
			t.Fatalf("erode r=1 index %d = %v want 0", i, v)
		}
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
