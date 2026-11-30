// Package gradient generates linear, radial, elliptical, angle, reflected, and
// diamond gradients with multi-stop color and independent per-stop opacity. A
// Gradient satisfies path.Paint, so it can fill a shape directly, and it can
// fill a whole buffer as a color field for overlay effects. Stops are
// interpolated in sRGB to match Photoshop, then converted to the linear
// working space, so results carry no 8-bit banding of their own, dithering
// happens only at final quantization.
package gradient

import (
	"image/color"
	"math"
	"sort"

	"github.com/odevine/impasto/internal/parallel"
	"github.com/odevine/impasto/path"
	"github.com/odevine/impasto/raster"
)

// Kind selects the gradient geometry
type Kind int

const (
	Linear Kind = iota
	Radial
	Angle
	Reflected
	Diamond
	// Elliptical radiates from a focus point to an ellipse boundary, built
	// with NewElliptical rather than New
	Elliptical
)

// Spread selects what happens outside the [0,1] gradient parameter range
type Spread int

const (
	// Pad clamps to the end stops
	Pad Spread = iota
	// Repeat tiles the gradient
	Repeat
	// Reflect mirrors the gradient on each repeat
	Reflect
)

// Stop is one color and opacity at a normalized position along the gradient.
// Opacity is authoritative and in [0,1], set it explicitly, the stop color's own
// alpha channel is ignored
type Stop struct {
	Pos     float32
	Color   color.Color
	Opacity float32
}

// Gradient is an immutable gradient description. Build one with New so the stops
// are sorted and precomputed, or with NewElliptical for a focused ellipse. P0 is
// the start point or center, P1 is the end point or a point on the defining
// radius or axis
type Gradient struct {
	kind   Kind
	spread Spread
	p0, p1 path.Point

	pos []float32
	r   []float32
	g   []float32
	b   []float32
	op  []float32

	// Precomputed geometry
	dx, dy  float32
	len2    float32
	radius  float32
	ax, ay  float32 // unit axis for diamond
	baseAng float64
	ell     *ellipse // non-nil only for Elliptical
}

// ellipse is the precomputed geometry of an Elliptical gradient, in the
// ellipse's local frame: origin at the center, axes aligned, unit rotation
type ellipse struct {
	cos, sin     float32 // rotation from canvas to local frame
	invA2, invB2 float32 // 1/semi-axis^2 along local x and y
	fu, fv       float32 // focus in local coordinates
	ok           bool    // false when a semi-axis is degenerate
}

// New builds a gradient from stops, sorting them and decoding stop colors to
// straight sRGB for interpolation
func New(kind Kind, spread Spread, p0, p1 path.Point, stops []Stop) *Gradient {
	grad := newWithStops(kind, spread, stops)
	grad.p0, grad.p1 = p0, p1

	grad.dx = p1.X - p0.X
	grad.dy = p1.Y - p0.Y
	grad.len2 = grad.dx*grad.dx + grad.dy*grad.dy
	grad.radius = float32(math.Sqrt(float64(grad.len2)))
	if grad.radius > 0 {
		grad.ax = grad.dx / grad.radius
		grad.ay = grad.dy / grad.radius
	}
	grad.baseAng = math.Atan2(float64(grad.dy), float64(grad.dx))
	return grad
}

// NewElliptical builds a radial gradient on an ellipse: center, semi-axis
// lengths rx and ry, a rotation in radians (clockwise on screen, y grows
// downward), and a focus point the gradient radiates from. The parameter is 0
// at the focus and 1 where the ray from the focus through the pixel meets the
// ellipse boundary, so the start stop sits at the focus and the end stop on
// the boundary, and contours are ellipses sharing the focus, not confocal
// ones. A focus outside the ellipse is clamped to the boundary along the line
// from the center. Degenerate semi-axes (rx or ry <= 0) sample at parameter 0
// everywhere, a flat fill of the first stop. With rx == ry and the focus at
// the center it matches Radial pixel for pixel.
func NewElliptical(spread Spread, center path.Point, rx, ry, rotation float32, focus path.Point, stops []Stop) *Gradient {
	grad := newWithStops(Elliptical, spread, stops)
	grad.p0 = center

	e := &ellipse{}
	if rx > 0 && ry > 0 {
		e.cos = float32(math.Cos(float64(rotation)))
		e.sin = float32(math.Sin(float64(rotation)))
		e.invA2 = 1 / (rx * rx)
		e.invB2 = 1 / (ry * ry)
		// Focus into the local frame
		fx := focus.X - center.X
		fy := focus.Y - center.Y
		fu := fx*e.cos + fy*e.sin
		fv := -fx*e.sin + fy*e.cos
		// A focus outside the ellipse lands on the boundary, along the ray
		// from the center through it
		if s := fu*fu*e.invA2 + fv*fv*e.invB2; s > 1 {
			scale := float32(1 / math.Sqrt(float64(s)))
			fu *= scale
			fv *= scale
		}
		e.fu, e.fv = fu, fv
		e.ok = true
	}
	grad.ell = e
	return grad
}

// newWithStops builds a gradient from stops, sorting them and decoding stop
// colors to straight sRGB for interpolation
func newWithStops(kind Kind, spread Spread, stops []Stop) *Gradient {
	s := append([]Stop(nil), stops...)
	sort.SliceStable(s, func(i, j int) bool { return s[i].Pos < s[j].Pos })

	grad := &Gradient{kind: kind, spread: spread}
	for _, st := range s {
		var nc color.NRGBA
		if st.Color != nil {
			nc = color.NRGBAModel.Convert(st.Color).(color.NRGBA)
		}
		grad.pos = append(grad.pos, st.Pos)
		grad.r = append(grad.r, float32(nc.R)/255.0)
		grad.g = append(grad.g, float32(nc.G)/255.0)
		grad.b = append(grad.b, float32(nc.B)/255.0)
		grad.op = append(grad.op, clamp01(st.Opacity))
	}
	return grad
}

// param returns the raw gradient parameter at a pixel center before spread
func (g *Gradient) param(x, y int) float32 {
	px := float32(x) + 0.5
	py := float32(y) + 0.5
	vx := px - g.p0.X
	vy := py - g.p0.Y
	switch g.kind {
	case Radial:
		if g.radius == 0 {
			return 0
		}
		return float32(math.Sqrt(float64(vx*vx+vy*vy))) / g.radius
	case Elliptical:
		e := g.ell
		if e == nil || !e.ok {
			return 0
		}
		// Pixel in the ellipse's local frame, relative to the focus
		u := vx*e.cos + vy*e.sin
		v := -vx*e.sin + vy*e.cos
		du := u - e.fu
		dv := v - e.fv
		if du == 0 && dv == 0 {
			return 0
		}
		// Intersect the ray focus + t*d with the ellipse. The focus is
		// inside, so the quadratic has one positive root, the boundary
		// crossing; the parameter is the fraction of that distance
		a := du*du*e.invA2 + dv*dv*e.invB2
		b := 2 * (e.fu*du*e.invA2 + e.fv*dv*e.invB2)
		c := e.fu*e.fu*e.invA2 + e.fv*e.fv*e.invB2 - 1
		disc := b*b - 4*a*c
		if disc <= 0 {
			return 0
		}
		return 2 * a / (float32(math.Sqrt(float64(disc))) - b)
	case Angle:
		a := math.Atan2(float64(vy), float64(vx)) - g.baseAng
		t := a / (2 * math.Pi)
		t -= math.Floor(t)
		return float32(t)
	case Reflected:
		if g.len2 == 0 {
			return 0
		}
		proj := (vx*g.dx + vy*g.dy) / g.len2
		if proj < 0 {
			proj = -proj
		}
		return proj
	case Diamond:
		if g.radius == 0 {
			return 0
		}
		u := vx*g.ax + vy*g.ay
		w := -vx*g.ay + vy*g.ax
		return fmax(fabs(u), fabs(w)) / g.radius
	default: // Linear
		if g.len2 == 0 {
			return 0
		}
		return (vx*g.dx + vy*g.dy) / g.len2
	}
}

// applySpread folds the raw parameter into [0,1]
func (g *Gradient) applySpread(t float32) float32 {
	// Degenerate geometry can produce a non-finite parameter (an elliptical
	// focus clamped to the boundary, sampled along the outward ray, or
	// float32 overflow on extreme coordinates); sample the first stop
	// rather than let a NaN reach the stop search
	if math.IsNaN(float64(t)) || math.IsInf(float64(t), 0) {
		return 0
	}
	switch g.spread {
	case Repeat:
		return t - float32(math.Floor(float64(t)))
	case Reflect:
		tt := t - 2*float32(math.Floor(float64(t)*0.5))
		if tt > 1 {
			tt = 2 - tt
		}
		return tt
	default:
		return clamp01(t)
	}
}

// ColorAt returns the premultiplied linear RGBA of the gradient at pixel (x,y),
// satisfying path.Paint
func (g *Gradient) ColorAt(x, y int) [4]float32 {
	if len(g.pos) == 0 {
		return [4]float32{}
	}
	t := g.applySpread(g.param(x, y))
	sr, sg, sb, op := g.sample(t)
	// Interpolated color is straight sRGB, convert to linear then premultiply
	lr := raster.SRGBToLinear(sr)
	lg := raster.SRGBToLinear(sg)
	lb := raster.SRGBToLinear(sb)
	return [4]float32{lr * op, lg * op, lb * op, op}
}

// sample interpolates straight sRGB color and opacity at parameter t
func (g *Gradient) sample(t float32) (r, gg, b, op float32) {
	n := len(g.pos)
	if t <= g.pos[0] {
		return g.r[0], g.g[0], g.b[0], g.op[0]
	}
	if t >= g.pos[n-1] {
		return g.r[n-1], g.g[n-1], g.b[n-1], g.op[n-1]
	}
	// Binary search for the interval containing t
	i := sort.Search(n, func(i int) bool { return g.pos[i] > t })
	lo := i - 1
	hi := i
	span := g.pos[hi] - g.pos[lo]
	f := float32(0)
	if span > 0 {
		f = (t - g.pos[lo]) / span
	}
	return lerp(g.r[lo], g.r[hi], f),
		lerp(g.g[lo], g.g[hi], f),
		lerp(g.b[lo], g.b[hi], f),
		lerp(g.op[lo], g.op[hi], f)
}

// Render overwrites dst with the gradient field, ignoring dst's prior contents.
// Use this to build a color field, compositing and masking are the caller's job
func (g *Gradient) Render(dst *raster.Buffer) {
	w := dst.Width
	parallel.Rows(dst.Height, func(lo, hi int) {
		for y := lo; y < hi; y++ {
			i := y * w * 4
			for x := 0; x < w; x++ {
				c := g.ColorAt(x, y)
				dst.Pix[i] = c[0]
				dst.Pix[i+1] = c[1]
				dst.Pix[i+2] = c[2]
				dst.Pix[i+3] = c[3]
				i += 4
			}
		}
	})
}

func lerp(a, b, t float32) float32 { return a + (b-a)*t }

func clamp01(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func fmax(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

func fabs(a float32) float32 {
	if a < 0 {
		return -a
	}
	return a
}
