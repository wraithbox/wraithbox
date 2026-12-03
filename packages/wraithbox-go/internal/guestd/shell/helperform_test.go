package shell

import (
	"slices"
	"strings"
	"testing"
)

// TestParseHelperArgs: the helper takes exactly its two forms after
// session-helper, and refuses everything else (S06-09-session-lifecycle,
// "The helper's form").
func TestParseHelperArgs(t *testing.T) {
	ok := []struct {
		args []string
		want HelperForm
	}{
		{[]string{"shell"}, HelperForm{}},
		{[]string{"agent", "claude", "--"}, HelperForm{Agent: "claude", AgentArgs: []string{}}},
		{
			[]string{"agent", "claude", "--", "--", "-p", "", "a b", "shell", "\xff\x01"},
			HelperForm{Agent: "claude", AgentArgs: []string{"--", "-p", "", "a b", "shell", "\xff\x01"}},
		},
		{[]string{"agent", "a-1", "--", "x"}, HelperForm{Agent: "a-1", AgentArgs: []string{"x"}}},
	}
	for _, tt := range ok {
		got, err := ParseHelperArgs(tt.args)
		if err != nil || got.Agent != tt.want.Agent || !slices.Equal(got.AgentArgs, tt.want.AgentArgs) {
			t.Errorf("ParseHelperArgs(%q) = %+v, %v; want %+v", tt.args, got, err, tt.want)
		}
		if argv := got.Argv(); !slices.Equal(argv, tt.args) {
			t.Errorf("Argv of %q = %q", tt.args, argv)
		}
	}
	bad := [][]string{
		nil,
		{},
		{""},
		{"session-helper"},
		{"shell", "-l"},
		{"Shell"},
		{"zsh"},
		{"agent"},
		{"agent", "claude"},
		{"agent", "claude", "-p"},
		{"agent", "--", "claude"},
		{"agent", "", "--"},
		{"agent", "Claude", "--"},
		{"agent", "1claude", "--"},
		{"agent", "-claude", "--"},
		{"agent", "/usr/local/bin/claude", "--"},
		{"agent", "../claude", "--"},
		{"agent", strings.Repeat("a", 33), "--"},
		{"agent", "claude", "--", "a\x00b"},
	}
	for _, args := range bad {
		if got, err := ParseHelperArgs(args); err == nil {
			t.Errorf("ParseHelperArgs(%q) = %+v, want an error", args, got)
		}
	}
	if got, err := ParseHelperArgs([]string{"agent", strings.Repeat("a", 32), "--"}); err != nil {
		t.Errorf("a 32-byte name: %+v, %v", got, err)
	}
}

// TestShellFormArgv: wb shell still runs session-helper shell.
func TestShellFormArgv(t *testing.T) {
	if got := (HelperForm{}).Argv(); !slices.Equal(got, []string{"shell"}) {
		t.Errorf("shell form %q", got)
	}
}

// FuzzHelperArgs: the parser of the helper's arguments never panics, a
// list it takes is exactly the Argv of what it returned, and a name it
// takes is a valid agent name. The arguments are split on 0x1f, so the
// fuzzer reaches NUL bytes inside an argument.
func FuzzHelperArgs(f *testing.F) {
	for _, s := range []string{
		"shell", "shell\x1f-l", "agent\x1fclaude\x1f--", "agent\x1fclaude\x1f--\x1f-p\x1f\x1f--",
		"agent\x1fclaude\x1f--\x1fa\x00b", "agent\x1f../x\x1f--", "agent\x1fclaude", "",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		args := strings.Split(s, "\x1f")
		form, err := ParseHelperArgs(args)
		if err != nil {
			return
		}
		if argv := form.Argv(); !slices.Equal(argv, args) {
			t.Fatalf("took %q, Argv %q", args, argv)
		}
		if form.Agent != "" && !validAgentName(form.Agent) {
			t.Fatalf("took the agent name %q", form.Agent)
		}
		for _, a := range form.AgentArgs {
			if strings.ContainsRune(a, 0) {
				t.Fatalf("took an argument with a NUL byte: %q", a)
			}
		}
	})
}
