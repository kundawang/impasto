// Package parallel splits row-oriented pixel work across goroutines. Every
// split partitions the output into disjoint, fixed row bands so results never
// depend on goroutine scheduling order, which is what keeps rendering
// deterministic across runs.
package parallel

import (
	"runtime"
	"sync"
)

// MinRowsPerGoroutine is the smallest band worth spawning a goroutine for.
// Below this the coordination overhead outweighs the parallelism
const MinRowsPerGoroutine = 16

// Workers returns how many bands [Rows] splits a height into. Callers that
// need one scratch buffer per band can size a pool by this and derive a band's
// index as lo/BandSize; both match Rows' partition exactly.
func Workers(height int) int {
	if height <= 0 {
		return 0
	}
	workers := runtime.GOMAXPROCS(0)
	if workers < 1 {
		workers = 1
	}
	if workers > height/MinRowsPerGoroutine {
		workers = height / MinRowsPerGoroutine
	}
	if workers < 1 {
		workers = 1
	}
	return workers
}

// BandSize returns the row count of each band [Rows] hands to fn, except that
// the final band may be shorter.
func BandSize(height int) (workers, band int) {
	workers = Workers(height)
	if workers <= 0 {
		return 0, 0
	}
	return workers, (height + workers - 1) / workers
}

// Rows runs fn over contiguous row bands covering [0,height), in parallel when
// the work is large enough. fn receives a half-open range [lo,hi) and must only
// write rows inside that range so the bands stay independent.
func Rows(height int, fn func(lo, hi int)) {
	if height <= 0 {
		return
	}
	workers, band := BandSize(height)
	if workers == 1 {
		fn(0, height)
		return
	}

	var wg sync.WaitGroup
	for lo := 0; lo < height; lo += band {
		hi := lo + band
		if hi > height {
			hi = height
		}
		wg.Add(1)
		go func(lo, hi int) {
			defer wg.Done()
			fn(lo, hi)
		}(lo, hi)
	}
	wg.Wait()
}
