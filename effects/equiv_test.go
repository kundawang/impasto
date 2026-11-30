package effects

import (
	"image/color"
	"math"
	"testing"

	"github.com/odevine/impasto/blur"
	"github.com/odevine/impasto/raster"
)

// This file checks the effects that consume morphology against the same
// pipeline driven by the reference O(r) implementation, so the optimized
// passes are verified at the pixel level where DropShadow, InnerShadow, and
// the glows actually use them.

// refDilate/refErode mirror the public contract: a non-positive radius hands
// the input back untouched, otherwise run the reference box filter.
func refDilate(cov []float32, w, h, r int) []float32 {
	if r <= 0 {
		return cov
	}
	return refMorph(cov, w, h, r, true)
}

func refErode(cov []float32, w, h, r int) []float32 {
	if r <= 0 {
		return cov
	}
	return refMorph(cov, w, h, r, false)
}

func inverseAlpha(alpha []float32) []float32 {
	inv := make([]float32, len(alpha))
	for i, a := range alpha {
		inv[i] = 1 - a
	}
	return inv
}

// refDropShadow reproduces DropShadow.Render using the reference morphology.
func refDropShadow(layer *raster.Buffer, d *DropShadow) *raster.Buffer {
	w, h := layer.Width, layer.Height
	alpha := extractAlpha(layer)
	if d.Choke > 0 {
		alpha = refErode(alpha, w, h, int(math.Round(float64(d.Choke))))
	}
	dx := float32(math.Cos(float64(d.Angle))) * d.Distance
	dy := float32(math.Sin(float64(d.Angle))) * d.Distance
	alpha = offsetAlpha(alpha, w, h, dx, dy)
	rgb, _ := linearColor(d.Color)
	buf := colorize(alpha, w, h, rgb, 1)
	blur.Gaussian(buf, d.BlurRadius)
	return buf
}

// refInnerShadow reproduces InnerShadow.Render using the reference morphology.
func refInnerShadow(layer *raster.Buffer, s *InnerShadow) *raster.Buffer {
	w, h := layer.Width, layer.Height
	alpha := extractAlpha(layer)
	inv := inverseAlpha(alpha)
	if s.Choke > 0 {
		inv = refDilate(inv, w, h, int(math.Round(float64(s.Choke))))
	}
	dx := float32(math.Cos(float64(s.Angle))) * s.Distance
	dy := float32(math.Sin(float64(s.Angle))) * s.Distance
	inv = offsetAlpha(inv, w, h, dx, dy)
	rgb, _ := linearColor(s.Color)
	buf := colorize(inv, w, h, rgb, 1)
	blur.Gaussian(buf, s.BlurRadius)
	clipToLayer(buf, layer)
	return buf
}

// refOuterGlow reproduces OuterGlow.Render using the reference morphology.
func refOuterGlow(layer *raster.Buffer, g *OuterGlow) *raster.Buffer {
	w, h := layer.Width, layer.Height
	alpha := extractAlpha(layer)
	if g.Spread > 0 {
		alpha = refDilate(alpha, w, h, int(math.Round(float64(g.Spread))))
	}
	rgb, _ := linearColor(g.Color)
	buf := colorize(alpha, w, h, rgb, 1)
	blur.Gaussian(buf, g.BlurRadius)
	return buf
}

// refInnerGlow reproduces InnerGlow.Render using the reference morphology.
func refInnerGlow(layer *raster.Buffer, g *InnerGlow) *raster.Buffer {
	w, h := layer.Width, layer.Height
	alpha := extractAlpha(layer)
	inv := inverseAlpha(alpha)
	if g.Spread > 0 {
		inv = refDilate(inv, w, h, int(math.Round(float64(g.Spread))))
	}
	rgb, _ := linearColor(g.Color)
	buf := colorize(inv, w, h, rgb, 1)
	blur.Gaussian(buf, g.BlurRadius)
	clipToLayer(buf, layer)
	return buf
}

func sameBuffer(t *testing.T, got, want *raster.Buffer, what string) {
	t.Helper()
	if got.Width != want.Width || got.Height != want.Height {
		t.Fatalf("%s: size %dx%d want %dx%d", what, got.Width, got.Height, want.Width, want.Height)
	}
	for i := range want.Pix {
		if got.Pix[i] != want.Pix[i] {
			t.Fatalf("%s: pix[%d] = %v want %v", what, i, got.Pix[i], want.Pix[i])
		}
	}
}

// effectSamples covers a small non-square canvas with a semi-transparent,
// partially off-edge shape, so Choke/Spread hit padding and fractional coverage.
func effectSamples() []*raster.Buffer {
	bufs := []*raster.Buffer{}

	// 60x60: opaque square, as the package's own tests use.
	sq := raster.MustNewBuffer(60, 60)
	for y := 20; y < 40; y++ {
		for x := 20; x < 40; x++ {
			sq.Set(x, y, 1, 1, 1, 1)
		}
	}
	bufs = append(bufs, sq)

	// 37x23 non-square canvas with graded coverage and a hole.
	ns := raster.MustNewBuffer(37, 23)
	for y := 0; y < 23; y++ {
		for x := 0; x < 37; x++ {
			var a float32
			if x >= 4 && x < 33 && y >= 3 && y < 20 {
				a = float32(x+y) / 60
				if x >= 16 && x < 22 && y >= 9 && y < 14 {
					a = 0
				}
			}
			ns.Set(x, y, a, a, a, a)
		}
	}
	bufs = append(bufs, ns)

	// 9x13: a blob touching the top-left edge so edge padding dominates.
	ed := raster.MustNewBuffer(9, 13)
	for y := 0; y < 7; y++ {
		for x := 0; x < 6; x++ {
			a := float32(1) - float32(x+y)/12
			ed.Set(x, y, a, a, a, a)
		}
	}
	bufs = append(bufs, ed)

	return bufs
}

// TestEffectsMatchReferenceMorph compares each morphology-using effect's pixel
// output against the reference pipeline, across radii from zero to larger than
// the canvas and with offsets on and off.
func TestEffectsMatchReferenceMorph(t *testing.T) {
	for _, layer := range effectSamples() {
		w, h := layer.Width, layer.Height
		radii := []float32{0, 0.4, 1, 2, 3, 4, 8, 16, float32(w + 5), float32(h + 5)}
		for _, r := range radii {
			for _, dist := range []float32{0, 2.5} {
				d := &DropShadow{Color: color.Black, Opacity: 1, Angle: 0.6, Distance: dist, BlurRadius: 2, Choke: r}
				sameBuffer(t, d.Render(layer)[0].Pixels, refDropShadow(layer, d), "DropShadow")

				is := &InnerShadow{Color: color.Black, Opacity: 1, Angle: 0.6, Distance: dist, BlurRadius: 2, Choke: r}
				sameBuffer(t, is.Render(layer)[0].Pixels, refInnerShadow(layer, is), "InnerShadow")

				og := &OuterGlow{Color: color.White, Opacity: 1, BlurRadius: 2, Spread: r}
				sameBuffer(t, og.Render(layer)[0].Pixels, refOuterGlow(layer, og), "OuterGlow")

				ig := &InnerGlow{Color: color.White, Opacity: 1, BlurRadius: 2, Spread: r}
				sameBuffer(t, ig.Render(layer)[0].Pixels, refInnerGlow(layer, ig), "InnerGlow")
			}
		}
	}
}

// TestEffectsDoNotMutateLayer verifies every morphology effect leaves the
// input layer buffer byte-for-byte intact.
func TestEffectsDoNotMutateLayer(t *testing.T) {
	effects := []Effect{
		&DropShadow{Color: color.Black, Choke: 4, BlurRadius: 3, Distance: 2, Angle: 0.3},
		&InnerShadow{Color: color.Black, Choke: 4, BlurRadius: 3, Distance: 2, Angle: 0.3},
		&OuterGlow{Color: color.White, Spread: 4, BlurRadius: 3},
		&InnerGlow{Color: color.White, Spread: 4, BlurRadius: 3},
	}
	for _, layer := range effectSamples() {
		orig := append([]float32(nil), layer.Pix...)
		for _, e := range effects {
			e.Render(layer)
			sameFloat32(t, layer.Pix, orig, "layer after render")
		}
	}
}
