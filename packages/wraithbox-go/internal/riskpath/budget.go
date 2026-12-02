package riskpath

// The budgets of one Check, in steps (SEC13-bounded-resources;
// S08-09-risky-changes, "Limits"). A step is one byte hashed, compared,
// copied or read. The costs below are what the flagger charges for work
// that isn't a byte, so that the steps follow the time whatever the
// shape of the input.
const (
	// MaxFoldSteps is the budget for folding the components of the
	// changed paths that aren't ASCII. Over it, the changes with such a
	// path are flagged with RuleUnchecked, and the tree part is dropped.
	MaxFoldSteps = 1 << 28
	// MaxTreeSteps is the budget of the part of a Check that looks at
	// the tip's tree and its links. Over it, that part is dropped as a
	// whole and flagged with RuleUnchecked.
	MaxTreeSteps = 1 << 29
	// MaxManifestSteps is the budget of the package.json and go.mod
	// reads, in bytes read. Over it, every manifest is flagged as not
	// compared.
	MaxManifestSteps = 64 << 20
)

const (
	// stepsPerFoldByte is the cost of a byte of a path component that
	// isn't ASCII: it is decomposed, case folded and composed again.
	stepsPerFoldByte = 64
	// stepsPerName is the fixed cost of a lookup of one name, on top of
	// its bytes.
	stepsPerName = 16
	// stepsPerItem is the cost of a flag, an alias or a spelling that
	// is kept.
	stepsPerItem = 64
	// stepsPerNode is the cost of a new node of the index.
	stepsPerNode = 256
)

// steps are the steps a check took, by part.
type steps struct {
	// own is the part that checks each change on its own. It is at
	// most MaxFoldSteps and a fixed number of steps for each byte of the
	// changed paths and for each change.
	own int64
	// tree is at most MaxTreeSteps.
	tree int64
	// manifest is over MaxManifestSteps by less than two blobs of
	// MaxManifest.
	manifest int64
}

// budget is the steps the tree part may still take.
type budget struct {
	limit int64
	spent *int64
}

// overBudget is the panic value of a budget that ran out.
type overBudget struct{}

// spend takes n steps. When that is more than the budget has left, it
// panics with overBudget, which run recovers, and the count stays at the
// limit: the steps that didn't fit aren't worked. Every loop of the
// tree part spends before it works, so none of them needs its own way
// out. The one cost charged after its work is the read of a link
// target, which is MaxLinkTarget bytes at most.
func (b *budget) spend(n int) {
	if int64(n) > b.limit-*b.spent {
		*b.spent = b.limit
		panic(overBudget{})
	}
	*b.spent += int64(n)
}

// run calls f and reports whether it finished within the budget. Any
// other panic is passed on.
func (b *budget) run(f func()) (ok bool) {
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		if _, over := r.(overBudget); !over {
			panic(r)
		}
		ok = false
	}()
	f()
	return true
}
