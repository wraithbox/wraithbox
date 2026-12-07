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

// intoOneShape is n changes that each delete a link at a case variant
// of one directory, which holds one file, and k links of the tree
// outside the directory that point to that file. The walk below the
// directory meets one kid with k links into it.
func intoOneShape(n, k int) Input {
	const dir = "dddddddddddddddd"
	in := Input{Tree: []Entry{{Path: dir + "/f", Mode: ModeFile, ID: "f"}}, Read: blobs{"t": dir + "/f"}.read}
	for i := range k {
		in.Tree = append(in.Tree, Entry{Path: fmt.Sprintf("x%d", i), Mode: ModeLink, ID: "t"})
	}
	for _, v := range caseVariants(dir, n) {
		in.Changes = append(in.Changes, Change{Path: v, OldMode: ModeLink, OldID: "t"})
	}
	return in
}

// Code finding F23 of #966: the walk below a changed link charged only
// the kids that a link points below, so changes times links cost
// almost no steps. Every kid and link it looks at is paid for now, and
// a budget bounds the work: the walk looks at no more than the budget
// pays for, whatever the budget is.
func TestWalkBelowLinkIsPaidFor(t *testing.T) {
	const n = 2048
	tests := []struct {
		name string
		in   Input
		// looks is how many kids and links the walk looks at for each
		// change.
		looks int
	}{
		{"500 kids", belowShape(n, 500, false), 500},
		// The walk stops at the alias cap, after a kid and a link for each alias.
		{"500 kids, a link into each", belowShape(n, 500, true), 2 * maxAliases},
		{"one kid, 2000 links into it", intoOneShape(n, 2000), 2000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, full := bounded(t, tt.in, defaultLimits)
			if full.walked < int64(n*tt.looks) {
				t.Fatalf("%d kids and links walked for %d changed links: the walk is to look at %d for each change", full.walked, n, tt.looks)
			}
			for budget := int64(0); budget <= full.link; budget += full.link / 13 {
				lim := defaultLimits
				lim.linkSteps = budget
				_, st := bounded(t, tt.in, lim)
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
			// 1,236 is the budget at which the review of F24 measured
			// two results.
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
