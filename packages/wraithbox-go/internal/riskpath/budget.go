package riskpath

import "strings"

// The budgets of one Check, in steps (SEC13-bounded-resources;
// S08-09-risky-changes, "Limits"). The flagger does two kinds of work.
// Work that reads each byte of the input a fixed number of times, such
// as matching a name or looking one up, has no budget: its cost is in
// proportion to the input, which the caller caps. Work that can cost
// more than that is counted in steps and has a budget: folding a
// component that isn't ASCII, following links, and what the flagger
// keeps in memory.
const (
	// MaxLinkSteps is the budget of the part of a Check that follows
	// the links. Only the links spend it, and the changed paths where
	// they walk the index of the links. Over it, the links aren't
	// followed, and each link at a name of a rule is flagged instead.
	MaxLinkSteps = 1 << 28
	// MaxCollisionSteps is the budget of the collision check. Over it,
	// collisions aren't checked, and nothing else is lost.
	MaxCollisionSteps = 1 << 29
	// MaxManifestSteps is the budget of the package.json and go.mod
	// reads. Over it, every manifest is flagged by its rule as not
	// compared.
	MaxManifestSteps = 64 << 20
)

// The costs in steps. A step is about the time of one byte hashed,
// compared or copied.
const (
	// stepsPerFoldByte is the cost of a byte that foldComp folds: it is
	// decomposed, case folded and composed again.
	stepsPerFoldByte = 64
	// stepsPerName is the fixed cost of a lookup of one name, on top of
	// its bytes.
	stepsPerName = 16
	// stepsPerItem is the cost of a flag, a link, an alias, a spelling
	// or a folded component that is kept.
	stepsPerItem = 64
	// stepsPerNode is the cost of a new node of an index, which is
	// more than the few hundred bytes it takes with its map.
	stepsPerNode = 1024
	// stepsPerRead is the fixed cost of a read of a blob, on top of its
	// bytes.
	stepsPerRead = 1024
)

// steps are the steps a check took, by part.
type steps struct {
	// link is at most MaxLinkSteps, and collision at most
	// MaxCollisionSteps.
	link, collision int64
	// manifest is over MaxManifestSteps by less than two reads of
	// MaxManifest bytes and their fixed cost.
	manifest int64
	// folded is the bytes that foldComp folded. Each of them was paid
	// for before it was folded, so stepsPerFoldByte times folded is at
	// most the steps of the two parts that fold.
	folded int64
	// walked is the kids and links that the walk below a changed link
	// looked at, counted at each look, and belowPaid the link steps
	// that walk paid. Each look was paid for before it was made, so
	// stepsPerName times walked is at most belowPaid.
	walked, belowPaid int64
}

// budget is the steps a part may still take.
type budget struct {
	limit int64
	spent *int64
}

// overBudget is the panic value of a budget that ran out.
type overBudget struct{}

// spend takes n steps. When that is more than the budget has left, it
// panics with overBudget, which run recovers, and the count stays at the
// limit: the steps that didn't fit aren't worked. Every piece of counted
// work spends before it works.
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

// folder returns keys of components and paths within a budget. It keeps
// the key of each component it folded, so a directory name that many
// paths share is folded once.
type folder struct {
	b      *budget
	memo   map[string]string
	folded *int64
}

func newFolder(b *budget, folded *int64) *folder {
	return &folder{b: b, memo: map[string]string{}, folded: folded}
}

// comp returns the key of component c, which the caller has checked
// with longName. A component that folds to ASCII costs no steps.
func (f *folder) comp(c string) string {
	if k, exact := nameComp(c); exact {
		return k
	}
	if k, ok := f.memo[c]; ok {
		return k
	}
	f.b.spend(stepsPerFoldByte*len(c) + stepsPerItem)
	k := f.fold(c)
	f.memo[c] = k
	return k
}

// fold is foldComp, and counts the bytes it folds. It is the one caller
// of foldComp, so the count is of every fold of a check, paid for or
// not (TestFoldsArePaidFor).
func (f *folder) fold(c string) string {
	*f.folded += int64(len(c))
	return foldComp(c)
}

// path returns the key of p, which has no longName.
func (f *folder) path(p string) string {
	if isPlain(p) {
		return p
	}
	comps := strings.Split(p, "/")
	for i, c := range comps {
		comps[i] = f.comp(c)
	}
	return strings.Join(comps, "/")
}
