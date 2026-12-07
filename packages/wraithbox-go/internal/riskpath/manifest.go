package riskpath

import (
	"fmt"
	"strings"
)

// manifestDiffs are the rules that read a file's content, each with the
// diff of its manifest (S08-09-risky-changes, "How the flagger reads a
// change").
var manifestDiffs = map[Rule]func(old, cur []byte) (string, bool){
	RulePackageScripts: packageDiff,
	RuleToolchain:      goModDiff,
}

// manifestRule returns the rule of the manifest a path in key form is
// named as, if any.
func manifestRule(k string) (Rule, bool) {
	switch k[strings.LastIndexByte(k, '/')+1:] {
	case "package.json":
		return RulePackageScripts, true
	case "go.mod":
		return RuleToolchain, true
	}
	return "", false
}

// manifest is a changed file to compare as the manifest of a rule: the
// `scripts`, `bin` and `packageManager` of a package.json, or the `go`
// and `toolchain` lines of a go.mod. A link may make the file visible at
// the manifest's name, and how is then the end of the detail that names
// the link. It is "" when the name is the file's own.
type manifest struct {
	ch   Change
	rule Rule
	how  string
}

// isFile reports whether a mode is one of a file with content.
func isFile(m Mode) bool { return m == ModeFile || m == ModeExec }

// ownManifests returns the changed files that have a manifest's name. A
// file that is deleted or replaced is one of them: its scripts are gone,
// which the rule compares with no content.
func ownManifests(own []owned) []manifest {
	var out []manifest
	for _, o := range own {
		if r, ok := manifestRule(o.name); ok && (isFile(o.ch.OldMode) || isFile(o.ch.NewMode)) {
			out = append(out, manifest{ch: o.ch, rule: r})
		}
	}
	return out
}

// comparison is what decides the result of comparing a manifest, so two
// changes with the same blobs are read and parsed once.
type comparison struct {
	rule           Rule
	hasOld, hasNew bool
	oldID, newID   string
}

type compared struct {
	detail  string
	changed bool
}

// manifests flags the manifests whose content changed what the rule
// looks at. A side that can't be read or parsed is flagged, never taken
// as unchanged. Each distinct comparison reads its blobs once, and the
// reads together have the budget lim.manifestSteps. Over it, no result
// is kept: every manifest is flagged as not compared, and one
// RuleUnchecked flag says why. The reads stop at the first comparison
// that starts over the budget, so they overrun it by less than two
// blobs of MaxManifest.
func (c *checker) manifests(all []manifest) []Flag {
	done := map[comparison]compared{}
	var flags []Flag
	for _, m := range all {
		id := comparison{rule: m.rule, hasOld: isFile(m.ch.OldMode), hasNew: isFile(m.ch.NewMode)}
		if id.hasOld {
			id.oldID = m.ch.OldID
		}
		if id.hasNew {
			id.newID = m.ch.NewID
		}
		res, ok := done[id]
		if !ok {
			if c.steps.manifest > c.lim.manifestSteps {
				break
			}
			res = c.compare(id)
			done[id] = res
		}
		if res.changed {
			flags = append(flags, newFlag(m.ch.Path, m.rule, clip(res.detail, maxBody)+m.how))
		}
	}
	if c.steps.manifest > c.lim.manifestSteps {
		return c.notCompared(all)
	}
	return flags
}

// notCompared returns the flags of a check whose manifests are over the
// budget.
func (c *checker) notCompared(all []manifest) []Flag {
	flags := []Flag{{Rule: RuleUnchecked, Detail: fmt.Sprintf("manifests cost more than %d steps: content not compared", c.lim.manifestSteps)}}
	for _, m := range all {
		flags = append(flags, newFlag(m.ch.Path, m.rule, "content not compared"+m.how))
	}
	return flags
}

// compare reads the sides of a manifest that are files and compares
// them, or returns why a side can't be read. A side that isn't a file
// compares as no content.
func (c *checker) compare(id comparison) compared {
	var old, cur []byte
	if id.hasOld {
		b, problem := c.manifestBlob(id.oldID)
		if problem != "" {
			return compared{"old content " + problem, true}
		}
		old = b
	}
	if id.hasNew {
		b, problem := c.manifestBlob(id.newID)
		if problem != "" {
			return compared{"content " + problem, true}
		}
		cur = b
	}
	detail, changed := manifestDiffs[id.rule](old, cur)
	return compared{detail, changed}
}

// manifestBlob reads one side of a manifest and charges its bytes and
// the fixed cost of a read.
func (c *checker) manifestBlob(id string) ([]byte, string) {
	b, problem := c.blob(id, MaxManifest)
	c.steps.manifest += int64(len(b)) + stepsPerRead
	return b, problem
}
