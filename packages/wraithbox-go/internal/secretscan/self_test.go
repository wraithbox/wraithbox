package secretscan

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// selfScanExceptions are the files of packages/wraithbox-go that match,
// by their path from the module root, with the rule they match. None
// holds a secret. Each is a false positive of a rule the scanner keeps
// as gitleaks ships it, or of a feature it leaves out on purpose
// (S06-18-secret-scanner, "Rules and features").
var selfScanExceptions = map[string]string{
	// A fake secret of the test, with digits and above the entropy
	// threshold.
	"cmd/wb-credset/child_darwin_test.go": "generic-api-key",
	// A fake placeholder after CLAUDE_CODE_OAUTH_TOKEN= in the test of
	// the agent's environment.
	"internal/guestd/shell/agent_unix_test.go": "generic-api-key",
	// Module hashes. gitleaks skips go.sum by a path allowlist, which
	// the scanner leaves out.
	"go.sum": "generic-api-key",
	// The requirement ID after "secrets," in a comment and the
	// entitlement names after "Key =" have the entropy of a token.
	"internal/appbundle/check.go":        "generic-api-key",
	"internal/proxyd/handoff/handoff.go": "generic-api-key",
	// gitleaks scopes the rule to .tf and .hcl files, a path scope the
	// scanner leaves out.
	"internal/platform/guestusers/guestusers.go": "hashicorp-tf-password",
	// The rule file holds the literal prefix of this rule's pattern.
	"internal/secretscan/rules/gitleaks.toml": "aws-amazon-bedrock-api-key-short-lived",
}

// TestSelfScan is C08-git's case that a run of the scanner over
// packages/wraithbox-go matches nothing outside selfScanExceptions:
// the test secrets are built at run time, and no other file holds one.
// An excepted file is scanned with every rule but its own, so a real
// secret in it still fails the test.
// It skips the build's output, which the repository ignores.
func TestSelfScan(t *testing.T) {
	if testing.Short() {
		t.Skip("scans the whole module")
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	files, err := moduleFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	set := mustRules(t)
	for _, rel := range files {
		load := defaultRules
		if id, ok := selfScanExceptions[rel]; ok {
			load = without(set, id)
		}
		res, err := scanFile(load, filepath.Join(root, filepath.FromSlash(rel)), rel)
		switch {
		case err != nil:
			t.Errorf("%s: %v", rel, err)
		case res.Matched:
			t.Errorf("%s matches %s", rel, res.RuleID)
		}
	}
	// A change to one of these files can end its match. The test only
	// logs it, so that change doesn't fail here, and the next change
	// to this test removes the entry.
	for rel, id := range selfScanExceptions {
		res, err := scanFile(only(set, ruleByID(t, set, id)), filepath.Join(root, filepath.FromSlash(rel)), rel)
		if err != nil || !res.Matched {
			t.Logf("%s is listed as an exception of %s and no longer matches it", rel, id)
		}
	}
}

// without returns a rule set with every rule of set but the one with
// this ID, so an excepted file is still scanned with the other rules.
func without(set *ruleSet, id string) func() (*ruleSet, error) {
	rest := &ruleSet{global: set.global, keywords: set.keywords}
	for i := range set.rules {
		if set.rules[i].id != id {
			rest.rules = append(rest.rules, set.rules[i])
		}
	}
	return func() (*ruleSet, error) { return rest, nil }
}

func ruleByID(t *testing.T, set *ruleSet, id string) *rule {
	t.Helper()
	for i := range set.rules {
		if set.rules[i].id == id {
			return &set.rules[i]
		}
	}
	t.Fatalf("no rule %s", id)
	return nil
}

// buildDirs are the directories that .gitignore names for build output,
// such as bin/ for the binaries and .build/ for the conformance tests.
var buildDirs = map[string]bool{
	"bin": true, ".build": true, "build": true, "dist": true, "out": true, "coverage": true,
}

// moduleFiles returns the paths of the regular files under root, from
// root and with forward slashes, without the directories in buildDirs.
func moduleFiles(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() && rel != "." && buildDirs[d.Name()] {
			return filepath.SkipDir
		}
		if d.Type().IsRegular() {
			files = append(files, rel)
		}
		return nil
	})
	return files, err
}

func scanFile(load func() (*ruleSet, error), path, rel string) (Result, error) {
	f, err := os.Open(path)
	if err != nil {
		return Result{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Result{}, err
	}
	return scan(context.Background(), load, FileTimeout, Input{Path: rel, Size: info.Size(), Content: f})
}
