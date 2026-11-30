package effects

import "github.com/odevine/impasto/internal/parallel"

// Morphology on a coverage field. Choke tightens a shadow (erode) and spread
// fattens a glow (dilate) before the softening blur, matching Photoshop's model.
// Both are separable min/max box filters, run horizontally then vertically.
//
// A direct filter rescans the whole (2r+1) window for every pixel, so its cost
// grows with the radius. These passes use van Herk/Gil-Werman instead: each line
// is split into blocks the width of the window, suffix extrema are taken within
// a block and prefix extrema forward into the next, and the two are combined.
// The window is never walked, so each element is touched a constant number of
// times regardless of r.
//
// Edges pad with zero for both operators, exactly as the direct version did: an
// out-of-line sample contributes 0. So eroding shrinks toward transparent and
// dilating grows into transparent. The padding is implicit—the line is indexed
// as if r zero samples sat on each side—and no padded copy is allocated.

// dilate expands coverage by taking the maximum over a (2r+1) window
func dilate(cov []float32, w, h, r int) []float32 {
	if r <= 0 {
		return cov
	}
	tmp := minmaxH(cov, w, h, r, true)
	return minmaxV(tmp, w, h, r, true)
}

// erode contracts coverage by taking the minimum over a (2r+1) window
func erode(cov []float32, w, h, r int) []float32 {
	if r <= 0 {
		return cov
	}
	tmp := minmaxH(cov, w, h, r, false)
	return minmaxV(tmp, w, h, r, false)
}

// minmaxH runs a horizontal min or max box filter with zero padding at edges,
// so eroding shrinks toward transparent and dilating grows into transparent
func minmaxH(src []float32, w, h, r int, max bool) []float32 {
	dst := make([]float32, len(src))
	if r <= 0 {
		copy(dst, src)
		return dst
	}
	if h <= 0 || w <= 0 {
		return dst
	}
	// A window-sized scratch line per row band, allocated once and addressed by
	// band index, so extra memory is O(workers*(2r+1)) and every line reuses it.
	scratch := bandScratch(h, w, r)
	_, band := parallel.BandSize(h)
	parallel.Rows(h, func(lo, hi int) {
		line := scratch[lo/band]
		for y := lo; y < hi; y++ {
			base := y * w
			minmaxLine(src, base, 1, w, r, max, dst, base, 1, line)
		}
	})
	return dst
}

// minmaxV runs the vertical pass
func minmaxV(src []float32, w, h, r int, max bool) []float32 {
	dst := make([]float32, len(src))
	if r <= 0 {
		copy(dst, src)
		return dst
	}
	if h <= 0 || w <= 0 {
		return dst
	}
	scratch := bandScratch(w, h, r)
	_, band := parallel.BandSize(w)
	parallel.Rows(w, func(lo, hi int) {
		line := scratch[lo/band]
		for x := lo; x < hi; x++ {
			minmaxLine(src, x, w, h, r, max, dst, x, w, line)
		}
	})
	return dst
}

// bandScratch preallocates one line scratch per row band of extent n with line
// length limit. When the radius reaches the line length the whole line reduces
// in one pass and needs no scratch, so the slices are left nil.
func bandScratch(bands, n, r int) [][]float32 {
	workers := parallel.Workers(bands)
	out := make([][]float32, workers)
	if r < n-1 {
		for i := range out {
			out[i] = make([]float32, 2*r+1)
		}
	}
	return out
}

// minmaxLine filters one line of n elements read from src[base+i*stride] and
// writes dst[dstBase+i*dstStride]. Out-of-line samples read as zero, so out[i]
// is the op over the (2r+1) samples centered at i, zero where that window
// extends past either end.
//
// Both extrema are seeded with the operator's neutral element (0 for max, 1
// for min) exactly as the direct implementation was. Because min and max are
// associative, commutative, and idempotent, seeding each accumulator and then
// combining them yields the same value as seeding once, for arbitrary coverage
// including values outside [0,1].
//
// scratch holds at least 2r+1 values unless r >= n-1, in which case every
// window covers a zero pad and a single value is written for the whole line.
func minmaxLine(src []float32, base, stride, n, r int, max bool, dst []float32, dstBase, dstStride int, scratch []float32) {
	seed := seedVal(max)

	// A window at least as wide as the line always reaches a zero pad, so the
	// whole line reduces to one value.
	if r >= n-1 {
		v := seed
		for i := 0; i < n; i++ {
			v = pick(v, src[base+i*stride], max)
		}
		v = pick(v, 0, max)
		for i := 0; i < n; i++ {
			dst[dstBase+i*dstStride] = v
		}
		return
	}

	window := 2*r + 1
	length := n + 2*r // implicit padded length; source index = padded-r
	blocks := (length + window - 1) / window

	for b := 0; b < blocks; b++ {
		start := b * window
		end := start + window
		if end > length {
			end = length
		}
		size := end - start

		// Suffix extrema within the block: scratch[p] is the op over the
		// virtual samples [start+p, end).
		suf := seed
		for p := size - 1; p >= 0; p-- {
			v := lineAt(src, base, stride, n, start+p-r)
			suf = pick(suf, v, max)
			scratch[p] = suf
		}

		// The window starting exactly at the block boundary lies inside it.
		if start < n {
			dst[dstBase+start*dstStride] = scratch[0]
		}

		// Windows starting inside the block reach into the next one: combine
		// this block's suffix with the next block's running prefix.
		pre := seed
		for q := 0; q < size-1; q++ {
			var v float32
			if end+q < length {
				v = lineAt(src, base, stride, n, end+q-r)
			}
			pre = pick(pre, v, max)
			x := start + q + 1
			if x < n {
				dst[dstBase+x*dstStride] = pick(scratch[q+1], pre, max)
			}
		}
	}
}

// lineAt reads the virtual sample at padded index i, treating positions outside
// [0,n) as zero padding
func lineAt(src []float32, base, stride, n, i int) float32 {
	if uint(i) < uint(n) {
		return src[base+i*stride]
	}
	return 0
}

// seedVal is the neutral element the direct implementation initialized its
// accumulator with: 0 for max, 1 for min
func seedVal(max bool) float32 {
	if max {
		return 0
	}
	return 1
}

func pick(a, b float32, max bool) float32 {
	if max {
		if b > a {
			return b
		}
		return a
	}
	if b < a {
		return b
	}
	return a
}
