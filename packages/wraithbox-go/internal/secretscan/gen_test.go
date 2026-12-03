package secretscan

import (
	"math/rand/v2"
	"regexp/syntax"
	"strings"
	"unicode/utf8"
)

// The test secrets are built at run time from each rule's own pattern,
// so the repository holds no string that this scanner or a forge's
// secret scanning flags (C08-git, "The secret scanner").

// genMode says how a generator fills a pattern.
type genMode int

const (
	// genRandom picks a random character of each class and a random
	// count of each repeat.
	genRandom genMode = iota
	// genLowEntropy picks the first character of each class and the
	// smallest count of each repeat, so a secret is far below any
	// entropy threshold.
	genLowEntropy
	// genShort is genRandom with the longest fixed-size repeat one
	// character short.
	genShort
)

type generator struct {
	rng  *rand.Rand
	mode genMode
	// short is the repeat that genShort makes one short.
	short *syntax.Regexp
	b     strings.Builder
}

// generate returns a string built from pattern, or "" when the pattern
// doesn't parse.
func generate(pattern string, mode genMode, rng *rand.Rand) string {
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return ""
	}
	g := &generator{rng: rng, mode: mode}
	if mode == genShort {
		g.short = longestRepeat(re)
		if g.short == nil {
			return ""
		}
	}
	g.walk(re)
	return g.b.String()
}

// longestRepeat finds the repeat with the largest fixed minimum: the
// body of most tokens, such as [0-9a-zA-Z]{36}.
func longestRepeat(re *syntax.Regexp) *syntax.Regexp {
	var best *syntax.Regexp
	var visit func(*syntax.Regexp)
	visit = func(r *syntax.Regexp) {
		if r.Op == syntax.OpRepeat && r.Min > 1 && (best == nil || r.Min > best.Min) {
			best = r
		}
		for _, sub := range r.Sub {
			visit(sub)
		}
	}
	visit(re)
	return best
}

func (g *generator) walk(re *syntax.Regexp) {
	switch re.Op {
	case syntax.OpLiteral:
		for _, r := range re.Rune {
			g.b.WriteRune(r)
		}
	case syntax.OpCharClass:
		g.b.WriteRune(g.pick(re.Rune))
	case syntax.OpAnyCharNotNL, syntax.OpAnyChar:
		// A dot in a pattern is often a literal dot left unescaped, as
		// in hooks.slack.com, so half the time it is one.
		if g.mode == genLowEntropy || g.rng.IntN(2) == 0 {
			g.b.WriteByte('.')
		} else {
			g.b.WriteRune(g.pick([]rune{'0', '9', 'A', 'Z', 'a', 'z'}))
		}
	case syntax.OpCapture:
		g.walk(re.Sub[0])
	case syntax.OpConcat:
		for _, sub := range re.Sub {
			g.walk(sub)
		}
	case syntax.OpAlternate:
		i := 0
		if g.mode != genLowEntropy {
			i = g.rng.IntN(len(re.Sub))
		}
		g.walk(re.Sub[i])
	case syntax.OpStar, syntax.OpPlus, syntax.OpQuest, syntax.OpRepeat:
		g.repeat(re)
	case syntax.OpNoMatch, syntax.OpEmptyMatch, syntax.OpBeginLine, syntax.OpEndLine,
		syntax.OpBeginText, syntax.OpEndText, syntax.OpWordBoundary, syntax.OpNoWordBoundary:
		// The empty-width assertions and the empty match write nothing.
	}
}

// openRepeats are the smallest and largest counts the generator writes
// for *, ? and +.
var openRepeats = map[syntax.Op][2]int{
	syntax.OpStar:  {0, 1},
	syntax.OpQuest: {0, 1},
	syntax.OpPlus:  {1, 2},
}

func (g *generator) repeat(re *syntax.Regexp) {
	lo, hi := re.Min, re.Max
	if b, ok := openRepeats[re.Op]; ok {
		lo, hi = b[0], b[1]
	}
	if hi < 0 {
		hi = lo + 24
	}
	n := lo
	switch {
	case re == g.short:
		n = lo - 1
	case g.mode == genLowEntropy:
	case hi > lo:
		n = lo + g.rng.IntN(min(hi-lo, 24)+1)
	}
	for range n {
		g.walk(re.Sub[0])
	}
}

// pick returns a printable ASCII rune of a class, the first one in
// genLowEntropy, or a random one.
func (g *generator) pick(ranges []rune) rune {
	var candidates []rune
	for i := 0; i+1 < len(ranges); i += 2 {
		for r := ranges[i]; r <= ranges[i+1] && r < utf8.RuneSelf; r++ {
			if r >= 0x20 && r < 0x7F || r == '\n' || r == '\t' {
				candidates = append(candidates, r)
			}
		}
	}
	if len(candidates) == 0 {
		return ranges[0]
	}
	if g.mode == genLowEntropy {
		return candidates[0]
	}
	return candidates[g.rng.IntN(len(candidates))]
}
