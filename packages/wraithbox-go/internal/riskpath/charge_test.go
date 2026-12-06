package riskpath

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// belowShape is the input of code finding F23 of #966: n changes that
// each delete a link at a case variant of one directory, which holds k
// links of the tree. When into is set, each of the k links also has a
// link of the tree outside the directory that points to it, so the
// walk below the directory meets a link into each kid.
func belowShape(n, k int, into bool) Input {
	const dir = "dddddddddddddddd"
	in := Input{Tree: []Entry{}, Read: blobs{"t": "../zzz"}.read}
	for i := range k {
		at := fmt.Sprintf("%s/l%d", dir, i)
		in.Tree = append(in.Tree, Entry{Path: at, Mode: ModeLink, ID: "t"})
		if into {
			in.Tree = append(in.Tree, Entry{Path: fmt.Sprintf("x%d", i), Mode: ModeLink, ID: "to:" + at})
		}
	}
	for _, v := range caseVariants(dir, n) {
		in.Changes = append(in.Changes, Change{Path: v, OldMode: ModeLink, OldID: "t"})
	}
	read := in.Read
	in.Read = func(id string, limit int) ([]byte, error) {
		if to, ok := strings.CutPrefix(id, "to:"); ok {
			return []byte(to), nil
		}
		return read(id, limit)
	}
	return in
}

// Code finding F23 of #966: the walk below a changed link charged only
// the kids that a link points below, so changes times links cost
// almost no steps. Every kid and link it looks at is paid for now, and
// a budget bounds the work: the walk looks at no more than the budget
// pays for, whatever the budget is.
func TestWalkBelowLinkIsPaidFor(t *testing.T) {
	const n, k = 2048, 500
	for _, into := range []bool{false, true} {
		t.Run(fmt.Sprintf("links into the kids %v", into), func(t *testing.T) {
			in := belowShape(n, k, into)
			_, full := bounded(t, in, defaultLimits)
			if full.walked < int64(n*k) {
				t.Fatalf("%d kids and links walked for %d changed links at a directory of %d links: the walk is to visit each kid for each change", full.walked, n, k)
			}
			if full.link < stepsPerName*full.walked {
				t.Fatalf("%d link steps for %d kids and links walked", full.link, full.walked)
			}
			for budget := int64(0); budget <= full.link; budget += full.link / 13 {
				lim := defaultLimits
				lim.linkSteps = budget
				_, st := bounded(t, in, lim)
				if stepsPerName*st.walked > budget {
					t.Errorf("link budget of %d steps: %d kids and links walked, which cost %d", budget, st.walked, stepsPerName*st.walked)
				}
			}
		})
	}
}

// Code finding F24 and security finding F26 of #966: the first spelling
// of a node was free and each other one cost its bytes, so the
// collision steps, and the result at the edge of the budget, depended
// on which spelling came first. Both orders of each input now take the
// same steps and give the same result for every budget around them.
func TestCollisionStepsSameForOrder(t *testing.T) {
	tests := []struct {
		name string
		a, b string
	}{
		{"a dot more", "a", "a."},
		{"NFD and NFC", "É/a", "é/b"},
		{"case", "Makefile", "makefile"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			one := Input{Changes: []Change{added(tt.a), added(tt.b)}, Tree: []Entry{}}
			other := Input{Changes: []Change{added(tt.b), added(tt.a)}, Tree: []Entry{}}
			_, st1 := check(one, defaultLimits)
			_, st2 := check(other, defaultLimits)
			if st1.collision != st2.collision {
				t.Fatalf("collision steps %d in one order and %d in the other", st1.collision, st2.collision)
			}
			budgets := []int64{1236}
			for d := int64(-3); d <= 3; d++ {
				budgets = append(budgets, st1.collision+d)
			}
			for _, budget := range budgets {
				lim := defaultLimits
				lim.collisionSteps = max(budget, 0)
				g1, _ := check(one, lim)
				g2, _ := check(other, lim)
				if !reflect.DeepEqual(g1, g2) {
					t.Errorf("collision budget of %d steps: order changed the result:\n%v\n%v", budget, g1, g2)
				}
			}
		})
	}
}

// Security finding F21 of #966: group sorts by rule, then by path,
// then by detail, and drops a flag that is in the list twice.
func TestGroupRanksOnce(t *testing.T) {
	flags := []Flag{
		{Path: "b", Rule: RuleCollision, Detail: "y"},
		{Path: "a", Rule: RuleCollision, Detail: "z"},
		{Path: "b", Rule: RuleCollision, Detail: "x"},
		{Path: "b", Rule: RuleCollision, Detail: "y"},
		{Path: "c", Rule: RuleAgentConfig, Detail: "x"},
		{Path: "", Rule: RuleUnchecked, Detail: "x"},
	}
	got := group(slices.Clone(flags))
	var order []Flag
	for _, g := range got {
		order = append(order, g.Flags...)
	}
	want := []Flag{
		{Path: "c", Rule: RuleAgentConfig, Detail: "x"},
		{Path: "a", Rule: RuleCollision, Detail: "z"},
		{Path: "b", Rule: RuleCollision, Detail: "x"},
		{Path: "b", Rule: RuleCollision, Detail: "y"},
		{Path: "", Rule: RuleUnchecked, Detail: "x"},
	}
	slices.SortStableFunc(want, func(a, b Flag) int {
		return slices.Index(Rules, a.Rule) - slices.Index(Rules, b.Rule)
	})
	if !reflect.DeepEqual(order, want) {
		t.Errorf("group gave\n%v\nwant\n%v", order, want)
	}
}
