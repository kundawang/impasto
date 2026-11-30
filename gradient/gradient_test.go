package gradient

import (
	"image/color"
	"math"
	"testing"

	"github.com/odevine/impasto/path"
	"github.com/odevine/impasto/raster"
)

func black() color.Color { return color.NRGBA{0, 0, 0, 255} }
func white() color.Color { return color.NRGBA{255, 255, 255, 255} }

func TestLinearEndpoints(t *testing.T) {
	g := New(Linear, Pad, path.Point{X: 0, Y: 0}, path.Point{X: 10, Y: 0}, []Stop{
		{Pos: 0, Color: black(), Opacity: 1},
		{Pos: 1, Color: white(), Opacity: 1},
	})
	// Far left is near black, far right is near white, in linear light
	l0 := g.ColorAt(0, 0)
	l1 := g.ColorAt(9, 0)
	if l0[0] > 0.05 {
		t.Errorf("left end not black: %v", l0)
	}
	// Pixel center 9.5 puts param at 0.95, so linear value is near but not 1
	if l1[0] < 0.85 {
		t.Errorf("right end not white: %v", l1)
	}
	// Alpha is opaque across the ramp
	if l0[3] != 1 || l1[3] != 1 {
		t.Errorf("expected opaque, got %v %v", l0[3], l1[3])
	}
}

func TestLinearMidpointMonotonic(t *testing.T) {
	g := New(Linear, Pad, path.Point{X: 0, Y: 0}, path.Point{X: 100, Y: 0}, []Stop{
		{Pos: 0, Color: black(), Opacity: 1},
		{Pos: 1, Color: white(), Opacity: 1},
	})
	prev := float32(-1)
	for x := 0; x < 100; x++ {
		v := g.ColorAt(x, 0)[0]
		if v < prev-1e-6 {
			t.Fatalf("gradient not monotonic at x=%d: %v < %v", x, v, prev)
		}
		prev = v
	}
}

func TestPerStopOpacity(t *testing.T) {
	g := New(Linear, Pad, path.Point{X: 0, Y: 0}, path.Point{X: 10, Y: 0}, []Stop{
		{Pos: 0, Color: white(), Opacity: 1},
		{Pos: 1, Color: white(), Opacity: 0},
	})
	a0 := g.ColorAt(0, 0)[3]
	a1 := g.ColorAt(9, 0)[3]
	if a0 < 0.9 {
		t.Errorf("start opacity = %v want ~1", a0)
	}
	if a1 > 0.1 {
		t.Errorf("end opacity = %v want ~0", a1)
	}
	// Premultiplied color must track the fading alpha
	c1 := g.ColorAt(9, 0)
	if c1[0] > c1[3]+1e-6 {
		t.Error("premultiplication invariant violated at faded end")
	}
}

func TestRadialConcentric(t *testing.T) {
	g := New(Radial, Pad, path.Point{X: 50, Y: 50}, path.Point{X: 50, Y: 0}, []Stop{
		{Pos: 0, Color: white(), Opacity: 1},
		{Pos: 1, Color: black(), Opacity: 1},
	})
	center := g.ColorAt(50, 50)[0]
	edge := g.ColorAt(50, 5)[0]
	if center < 0.9 {
		t.Errorf("center should be white: %v", center)
	}
	if edge > 0.1 {
		t.Errorf("radius edge should be black: %v", edge)
	}
}

// Fixed canvas for the elliptical tests: 21x11, center (10.5, 5.5), semi-axes
// 10 and 5, focus 5 to the right of center at (15.5, 5.5). The fade is to
// transparent, so the alpha channel alone carries the parameter
func ellipticalTestGradient(spread Spread) *Gradient {
	return NewElliptical(spread, path.Point{X: 10.5, Y: 5.5}, 10, 5, 0,
		path.Point{X: 15.5, Y: 5.5}, []Stop{
			{Pos: 0, Color: white(), Opacity: 1},
			{Pos: 1, Color: white(), Opacity: 0},
		})
}

func alphaAt(t *testing.T, g *Gradient, x, y int, want float32) {
	t.Helper()
	c := g.ColorAt(x, y)
	if math.IsNaN(float64(c[3])) {
		t.Fatalf("alpha is NaN at (%d,%d)", x, y)
	}
	if math.Abs(float64(c[3]-want)) > 1e-3 {
		t.Errorf("alpha at (%d,%d) = %v, want ~%v", x, y, c[3], want)
	}
	// White fading to transparent: premultiplied color tracks alpha
	if math.Abs(float64(c[0]-c[3])) > 1e-6 {
		t.Errorf("premultiplication invariant violated at (%d,%d): %v", x, y, c)
	}
}

func TestEllipticalCenterline(t *testing.T) {
	g := ellipticalTestGradient(Pad)
	// The focus itself is the start stop, fully opaque
	alphaAt(t, g, 15, 5, 1)
	// Both ends of the major axis are the boundary, fully transparent
	alphaAt(t, g, 20, 5, 0) // right vertex, ray length 5 from the focus
	alphaAt(t, g, 0, 5, 0)  // left vertex, ray length 15 from the focus
	// 3 of the 5 pixels from focus to right vertex: param 0.6
	alphaAt(t, g, 18, 5, 0.4)
	// Center is 5 of the 15 pixels from focus to left vertex: param 1/3
	alphaAt(t, g, 10, 5, 2.0/3.0)
}

func TestEllipticalOffAxis(t *testing.T) {
	g := ellipticalTestGradient(Pad)
	// (15.5, 3.5): straight up from the focus, the ray meets the ellipse at
	// t = sqrt(4.6875), so param = 1/t
	alphaAt(t, g, 15, 3, 1-1/float32(math.Sqrt(4.6875)))
	// (20.5, 0.5): the ray crosses the boundary at t = 0.6, so param = 5/3,
	// beyond the ellipse, and Pad clamps to the transparent end stop
	alphaAt(t, g, 20, 0, 0)
}

func TestEllipticalSpreads(t *testing.T) {
	// (25.5, 5.5): param is exactly 2, past the boundary
	pad := ellipticalTestGradient(Pad)
	alphaAt(t, pad, 25, 5, 0) // Pad clamps to the end stop
	repeat := ellipticalTestGradient(Repeat)
	alphaAt(t, repeat, 25, 5, 1) // Repeat wraps 2 to 0, the start stop
	reflect := ellipticalTestGradient(Reflect)
	alphaAt(t, reflect, 25, 5, 1) // Reflect folds 2 back to 0
}

func TestEllipticalRotated(t *testing.T) {
	// Quarter turn: the long axis points down, the focus sits 5 below center
	g := NewElliptical(Pad, path.Point{X: 10.5, Y: 10.5}, 10, 5, float32(math.Pi/2),
		path.Point{X: 10.5, Y: 15.5}, []Stop{
			{Pos: 0, Color: white(), Opacity: 1},
			{Pos: 1, Color: white(), Opacity: 0},
		})
	alphaAt(t, g, 10, 15, 1) // the focus
	alphaAt(t, g, 10, 20, 0) // bottom vertex of the rotated ellipse
	alphaAt(t, g, 10, 0, 0)  // top vertex
	alphaAt(t, g, 15, 10, 0) // side vertex, on the boundary
}

func TestEllipticalMatchesRadial(t *testing.T) {
	// A circle with a centered focus must reproduce Radial per pixel, even
	// rotated (a circle's rotation is a no-op)
	center := path.Point{X: 30.5, Y: 30.5}
	ell := NewElliptical(Pad, center, 20, 20, 0.7, center, []Stop{
		{Pos: 0, Color: white(), Opacity: 1},
		{Pos: 0.7, Color: color.NRGBA{0, 128, 255, 255}, Opacity: 0.5},
		{Pos: 1, Color: black(), Opacity: 0},
	})
	rad := New(Radial, Pad, center, path.Point{X: 30.5, Y: 10.5}, []Stop{
		{Pos: 0, Color: white(), Opacity: 1},
		{Pos: 0.7, Color: color.NRGBA{0, 128, 255, 255}, Opacity: 0.5},
		{Pos: 1, Color: black(), Opacity: 0},
	})
	for y := 0; y < 61; y++ {
		for x := 0; x < 61; x++ {
			ec, rc := ell.ColorAt(x, y), rad.ColorAt(x, y)
			for ch := 0; ch < 4; ch++ {
				if math.Abs(float64(ec[ch]-rc[ch])) > 1e-4 {
					t.Fatalf("mismatch at (%d,%d) channel %d: elliptical %v vs radial %v", x, y, ch, ec, rc)
				}
			}
		}
	}
}

func TestEllipticalDegenerateAxes(t *testing.T) {
	// A zero semi-axis samples the first stop everywhere, no NaN
	g := NewElliptical(Pad, path.Point{X: 10.5, Y: 5.5}, 0, 5, 0,
		path.Point{X: 15.5, Y: 5.5}, []Stop{
			{Pos: 0, Color: white(), Opacity: 1},
			{Pos: 1, Color: white(), Opacity: 0},
		})
	for _, xy := range [][2]int{{0, 0}, {10, 5}, {20, 10}} {
		alphaAt(t, g, xy[0], xy[1], 1)
	}
}

func TestEllipticalFocusOutside(t *testing.T) {
	// Focus at (50.5, 5.5) lies far outside the ellipse and is clamped to the
	// boundary at (20.5, 5.5), along the ray from the center
	for _, spread := range []Spread{Pad, Repeat, Reflect} {
		g := NewElliptical(spread, path.Point{X: 10.5, Y: 5.5}, 10, 5, 0,
			path.Point{X: 50.5, Y: 5.5}, []Stop{
				{Pos: 0, Color: white(), Opacity: 1},
				{Pos: 1, Color: white(), Opacity: 0},
			})
		// The whole fixed canvas must sample without NaN, including the
		// outward ray from the clamped focus
		for y := 0; y < 11; y++ {
			for x := 0; x < 21; x++ {
				if c := g.ColorAt(x, y); math.IsNaN(float64(c[3])) {
					t.Fatalf("spread %v: NaN alpha at (%d,%d)", spread, x, y)
				}
			}
		}
		alphaAt(t, g, 20, 5, 1) // the clamped focus is the start stop
		// The far vertex is the boundary, param exactly 1: Pad and Reflect
		// keep the end stop, Repeat wraps 1 back to the start stop
		if spread == Repeat {
			alphaAt(t, g, 0, 5, 1)
		} else {
			alphaAt(t, g, 0, 5, 0)
		}
	}
}

func TestRepeatSpread(t *testing.T) {
	g := New(Linear, Repeat, path.Point{X: 0, Y: 0}, path.Point{X: 10, Y: 0}, []Stop{
		{Pos: 0, Color: black(), Opacity: 1},
		{Pos: 1, Color: white(), Opacity: 1},
	})
	// Parameter wraps, so x=0 and x=10 land on the same phase
	a := g.ColorAt(0, 0)[0]
	b := g.ColorAt(10, 0)[0]
	if math.Abs(float64(a-b)) > 1e-3 {
		t.Errorf("repeat phase mismatch: %v vs %v", a, b)
	}
}

func TestGradientAsPaint(t *testing.T) {
	// A gradient must be usable as a fill paint for a path
	var _ path.Paint = New(Linear, Pad, path.Point{}, path.Point{X: 1}, nil)
	buf := raster.MustNewBuffer(10, 10)
	g := New(Linear, Pad, path.Point{X: 0, Y: 0}, path.Point{X: 10, Y: 0}, []Stop{
		{Pos: 0, Color: black(), Opacity: 1},
		{Pos: 1, Color: white(), Opacity: 1},
	})
	p := path.New().Rect(0, 0, 10, 10)
	path.Fill(buf, p, path.NonZero, g)
	_, _, _, a := buf.At(5, 5)
	if a < 0.9 {
		t.Errorf("gradient fill should be opaque: %v", a)
	}
}
