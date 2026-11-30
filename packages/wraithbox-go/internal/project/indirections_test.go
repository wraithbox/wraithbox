package project

import "testing"

// TestFindInclude: each header form git reads for an include or
// includeIf section is found on its line, and a section whose name only
// starts with include is not (S05-04-naming, "Which directory").
func TestFindInclude(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
		line    int
		found   bool
	}{
		{"none", "[core]\n\tbare = false\n", 0, false},
		{"include", "[core]\n[include]\n\tpath = x\n", 2, true},
		{"includeIf subsection", "\n\n[includeIf \"gitdir:/\"]\n", 3, true},
		{"upper case", "[INCLUDEIF \"onbranch:x\"]\n", 1, true},
		{"old subsection form", "[include.x]\n", 1, true},
		{"second header on a line", "[core][include]path = x\n", 1, true},
		{"at the end of the file", "[include", 1, true},
		{"in a comment", "# see [include]\n", 1, true},
		{"longer names", "[include-x]\n[includes \"y\"]\n[includeiff]\n", 0, false},
		{"no bracket", "include.path = x\n", 0, false},
		{"space before the name", "[ include]\n", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			line, found := findInclude([]byte(tc.content))
			if line != tc.line || found != tc.found {
				t.Errorf("findInclude(%q) = %d, %v, want %d, %v", tc.content, line, found, tc.line, tc.found)
			}
		})
	}
}
