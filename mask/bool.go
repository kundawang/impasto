package mask

// BoolOp selects how a Bool combines two coverages. Every operation is the
// boolean set operation lifted to [0,1] by treating coverage as alpha, so
// grayscale edges blend instead of snapping to 0 or 1
type BoolOp int

const (
	// Union reveals where either mask reveals: a + b − a·b
	Union BoolOp = iota
	// Intersect reveals only where both masks reveal: a·b, the same value
	// Multi computes for two members
	Intersect
	// Difference cuts the second mask out of the first: a·(1 − b)
	Difference
	// XOR reveals where exactly one mask reveals: a·(1 − b) + b·(1 − a)
	XOR
)

// Bool combines masks with a boolean set operation on their coverage, the
// grayscale-preserving counterpart to Multi's product. Members may be any
// Mask, including another Bool, so combinations nest. Members are only read,
// never written. With more than two members the operation folds left, which
// for Union and Intersect is order-independent
type Bool struct {
	Op    BoolOp
	Masks []Mask
}

// Combine builds a Bool from the given masks. The slice is copied so later
// caller edits cannot change the combination
func Combine(op BoolOp, masks ...Mask) *Bool {
	return &Bool{Op: op, Masks: append([]Mask(nil), masks...)}
}

// Coverage returns the combined coverage at (x,y). An empty Bool reveals
// nothing for Union, Difference, and XOR, and everything for Intersect,
// matching each operation's identity element
func (b *Bool) Coverage(x, y int) float32 {
	if len(b.Masks) == 0 {
		if b.Op == Intersect {
			return 1
		}
		return 0
	}
	cov := b.Masks[0].Coverage(x, y)
	for _, m := range b.Masks[1:] {
		cov = combine(b.Op, cov, m.Coverage(x, y))
	}
	return cov
}

// combine merges two coverages by op, keeping the result in [0,1] whenever
// the inputs are
func combine(op BoolOp, a, b float32) float32 {
	switch op {
	case Union:
		return a + b - a*b
	case Intersect:
		return a * b
	case Difference:
		return a * (1 - b)
	case XOR:
		return a*(1-b) + b*(1-a)
	}
	return 0
}
