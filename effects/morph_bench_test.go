package effects

import (
	"fmt"
	"math/rand"
	"testing"
)

// benchCoverage builds a deterministic mixed coverage field on a 256x256
// canvas: fully opaque, fully transparent, and semi-transparent pixels.
func benchCoverage(n int) []float32 {
	rng := rand.New(rand.NewSource(1))
	cov := make([]float32, n)
	for i := range cov {
		switch rng.Intn(4) {
		case 0:
			cov[i] = 0
		case 1:
			cov[i] = 1
		default:
			cov[i] = rng.Float32()
		}
	}
	return cov
}

// BenchmarkMorphCurrent measures the constant-work Choke/Spread passes on the
// same 256x256 field at radii 4, 16, and 32. Runtime should be flat across r.
func BenchmarkMorphCurrent(b *testing.B) {
	const w, h = 256, 256
	cov := benchCoverage(w * h)
	for _, r := range []int{4, 16, 32} {
		b.Run(fmt.Sprintf("dilate/r=%d", r), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				_ = dilate(cov, w, h, r)
			}
		})
		b.Run(fmt.Sprintf("erode/r=%d", r), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				_ = erode(cov, w, h, r)
			}
		})
	}
}

// BenchmarkMorphReference measures the original O(r) per-pixel rescan on the
// same field and radii, so the two can be compared under one `go test -bench`.
func BenchmarkMorphReference(b *testing.B) {
	const w, h = 256, 256
	cov := benchCoverage(w * h)
	for _, r := range []int{4, 16, 32} {
		b.Run(fmt.Sprintf("dilate/r=%d", r), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				_ = refMorph(cov, w, h, r, true)
			}
		})
		b.Run(fmt.Sprintf("erode/r=%d", r), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				_ = refMorph(cov, w, h, r, false)
			}
		})
	}
}
