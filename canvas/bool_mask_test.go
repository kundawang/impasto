package canvas

import (
	"image"
	"testing"

	"github.com/odevine/impasto/mask"
	"github.com/odevine/impasto/path"
	"github.com/odevine/impasto/raster"
)

// TestBoolMaskAcrossOriginClipAndGroups renders a layer that sits at a
// non-zero origin, extends past the document edge, and is nested in a
// pass-through and an isolated group, masked by a raster-minus-vector Bool.
// Every pixel must match the content scaled by the combined coverage at its
// document coordinates
func TestBoolMaskAcrossOriginClipAndGroups(t *testing.T) {
	const docW, docH = 16, 16
	content := raster.MustNewBuffer(8, 8)
	for i := 0; i < 8; i++ {
		for j := 0; j < 8; j++ {
			content.Set(j, i, 0.4, 0.3, 0.2, 0.5)
		}
	}
	origin := image.Pt(10, 10) // only the 6x6 corner survives the clip

	rasterCov := make([]float32, docW*docH)
	for i := range rasterCov {
		rasterCov[i] = 0.5
	}
	hole := mask.NewVectorMask(path.New().Rect(12, 12, 16, 16), docW, docH, path.NonZero)
	m := mask.Combine(mask.Difference, mask.NewRasterMask(rasterCov, docW, docH), hole)

	layer := &Layer{Content: content, Origin: origin, Mask: m}
	doc := &Document{
		Width: docW, Height: docH,
		Root: Group{PassThrough: true, Layers: []Node{
			&Group{Layers: []Node{layer}}, // isolated
		}},
	}
	out := MustRender(doc)

	for y := 0; y < docH; y++ {
		for x := 0; x < docW; x++ {
			r, g, b, a := out.At(x, y)
			var er, eg, eb, ea float32
			if x >= origin.X && y >= origin.Y {
				c := m.Coverage(x, y)
				er, eg, eb, ea = 0.4*c, 0.3*c, 0.2*c, 0.5*c
			}
			if r != er || g != eg || b != eb || a != ea {
				t.Fatalf("(%d,%d): got %v %v %v %v, want %v %v %v %v",
					x, y, r, g, b, a, er, eg, eb, ea)
			}
		}
	}

	// The dug hole must read darker than the untouched union area
	_, _, _, inHole := out.At(14, 14)
	_, _, _, outside := out.At(10, 10)
	if inHole >= outside {
		t.Errorf("hole alpha %v should be below %v", inHole, outside)
	}

	// Rendering copies the content before masking; the caller's buffer is untouched
	r, _, _, a := content.At(0, 0)
	if r != 0.4 || a != 0.5 {
		t.Errorf("render mutated the layer content: %v %v", r, a)
	}
}
