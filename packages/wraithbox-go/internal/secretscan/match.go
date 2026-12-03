package secretscan

import (
	"bytes"
	"context"
	"math"
)

// maxDecodeDepth is how many times a text is decoded again after its
// runs were decoded: gitleaks' default of --max-decode-depth
// (S06-18-secret-scanner, "What it reads").
const maxDecodeDepth = 5

// decodeContext is how many bytes before and after a decoded run a
// decode pass keeps, so a rule still sees a keyword or a prefix that
// stayed plain next to the run (S06-18-secret-scanner, "Bounds").
const decodeContext = 1024

// scanState is one scan's state. Its buffers are reused across the
// texts of the scan, so the scan allocates per text and per candidate,
// never per byte (S06-18-secret-scanner, "Bounds").
type scanState struct {
	ctx context.Context
	set *ruleSet
	// lower is the current text in ASCII lower case, for the keywords.
	lower []byte
	// present marks the keywords found in the current text.
	present []bool
	// secret is the current candidate's secret in lower case, for the
	// stop words.
	secret []byte
	// decoded holds a decode pass's output: its input with each run
	// decoded in place.
	decoded []byte
	// window holds the parts of decoded around the runs that decoded,
	// which the rules run over and the next pass reads.
	window []byte
	// spans are the start and end in decoded of each run that decoded.
	spans [][2]int
}

func newScanState(ctx context.Context, set *ruleSet) *scanState {
	return &scanState{ctx: ctx, set: set, present: make([]bool, len(set.keywords))}
}

// check returns secret-scan-timeout once the scan's context has ended.
// It runs before each call of a pattern, so a scan overruns its
// deadline by one call at most (S06-18-secret-scanner, "Bounds").
func (s *scanState) check() error {
	if err := s.ctx.Err(); err != nil {
		return timeoutError(err)
	}
	return nil
}

// scanText runs every rule over text. Then, as gitleaks does, it
// decodes each encoded run in place, so a run's decoded form keeps the
// text around it, such as the keyword before it. The rules run again
// over the parts of that text within decodeContext bytes of a run that
// decoded, and not over the rest, which the last pass already read
// unchanged. Each pass reads only what the last one kept, so a pass
// reads at most the content, and a file with few encoded runs is read
// once in full (S06-18-secret-scanner, "Bounds"). It decodes at most
// maxDecodeDepth times, and stops when no run decodes. It returns the ID
// of the first rule that matches, or "".
func (s *scanState) scanText(text []byte) (string, error) {
	for depth := 0; ; depth++ {
		id, err := s.matchRules(text)
		if id != "" || err != nil || depth >= maxDecodeDepth {
			return id, err
		}
		decoded, err := s.decodeInPlace(text)
		if err != nil || !decoded {
			return "", err
		}
		s.keepAroundSpans()
		text = s.window
	}
}

// decodeInPlace sets s.decoded to text with each encoded run replaced by
// its decoded form, records where each decoded run is in s.spans, and
// reports whether any run decoded. A run that doesn't decode stays as it
// is. Every decoded form is shorter than its run, so the text never
// grows (S06-18-secret-scanner, "Bounds"). text may be s.window, which
// this doesn't write.
func (s *scanState) decodeInPlace(text []byte) (bool, error) {
	dst := s.decoded[:0]
	s.spans = s.spans[:0]
	pos := 0
	for pos < len(text) {
		if err := s.check(); err != nil {
			return false, err
		}
		loc := encodedRun.FindIndex(text[pos:])
		if loc == nil {
			break
		}
		start, end := pos+loc[0], pos+loc[1]
		dst = append(dst, text[pos:start]...)
		n := len(dst)
		dst = decodeRun(dst, text[start:end])
		if len(dst) == n {
			dst = append(dst, text[start:end]...)
		} else {
			s.spans = append(s.spans, [2]int{n, len(dst)})
		}
		pos = end
	}
	dst = append(dst, text[pos:]...)
	s.decoded = dst
	return len(s.spans) > 0, nil
}

// keepAroundSpans sets s.window to the parts of s.decoded within
// decodeContext bytes of a decoded run, in order. Parts that touch are
// joined, and a newline separates the others, so no match spans two of
// them.
func (s *scanState) keepAroundSpans() {
	w := s.window[:0]
	end := -1
	for _, sp := range s.spans {
		lo := max(0, sp[0]-decodeContext)
		hi := min(len(s.decoded), sp[1]+decodeContext)
		switch {
		case lo <= end:
			w = append(w, s.decoded[end:max(end, hi)]...)
		case end >= 0:
			w = append(w, '\n')
			fallthrough
		default:
			w = append(w, s.decoded[lo:hi]...)
		}
		end = max(end, hi)
	}
	s.window = w
}

// matchRules runs each rule whose keywords are in text over it, in the
// order of the vendored file.
func (s *scanState) matchRules(text []byte) (string, error) {
	s.findKeywords(text)
	for i := range s.set.rules {
		r := &s.set.rules[i]
		if r.re == nil || !s.keywordsPresent(r) {
			continue
		}
		ok, err := s.matchRule(r, text)
		if err != nil {
			return "", err
		}
		if ok {
			return r.id, nil
		}
	}
	return "", nil
}

// findKeywords marks the keywords that text holds, ignoring case.
func (s *scanState) findKeywords(text []byte) {
	s.lower = asciiLower(s.lower[:0], text)
	for i, kw := range s.set.keywords {
		s.present[i] = bytes.Contains(s.lower, kw)
	}
}

func (s *scanState) keywordsPresent(r *rule) bool {
	if len(r.keywords) == 0 {
		return true
	}
	for _, i := range r.keywords {
		if s.present[i] {
			return true
		}
	}
	return false
}

// matchRule runs one rule's pattern over text, one candidate at a time,
// so the number of candidates doesn't change the memory a scan takes.
// Each search starts where the last candidate ended, as gitleaks'
// search for every match does. A search that starts inside the text
// reads it from there on, so an assertion at that start, such as \b,
// can find a candidate there that the whole text wouldn't have. That
// adds candidates and never removes one.
func (s *scanState) matchRule(r *rule, text []byte) (bool, error) {
	pos := 0
	for pos <= len(text) {
		if err := s.check(); err != nil {
			return false, err
		}
		loc := r.re.FindIndex(text[pos:])
		if loc == nil {
			return false, nil
		}
		start, end := pos+loc[0], pos+loc[1]
		if s.isSecret(r, text[start:end]) {
			return true, nil
		}
		if end == start {
			end++
		}
		pos = end
	}
	return false, nil
}

// isSecret checks one candidate: its secret's entropy, then the global
// allowlists and the rule's (S06-18-secret-scanner, "Rules and
// features").
func (s *scanState) isSecret(r *rule, match []byte) bool {
	secret := r.secretOf(match)
	if r.entropy > 0 && shannonEntropy(secret) <= r.entropy {
		return false
	}
	s.secret = asciiLower(s.secret[:0], secret)
	for i := range s.set.global {
		if s.set.global[i].setsAside(match, secret, s.secret) {
			return false
		}
	}
	for i := range r.allowlists {
		if r.allowlists[i].setsAside(match, secret, s.secret) {
			return false
		}
	}
	return true
}

// secretOf returns the secret of a candidate, as gitleaks does: the
// rule's secret group, or else the first capture group that isn't
// empty, or else the whole match. The pattern runs again over the match
// alone to find the groups.
func (r *rule) secretOf(match []byte) []byte {
	if r.re.NumSubexp() == 0 {
		return match
	}
	groups := r.re.FindSubmatchIndex(match)
	if groups == nil {
		return match
	}
	if r.secretGroup > 0 {
		if g := groups[2*r.secretGroup:]; g[0] >= 0 {
			return match[g[0]:g[1]]
		}
		return match
	}
	for g := 2; g+1 < len(groups); g += 2 {
		if groups[g] >= 0 && groups[g+1] > groups[g] {
			return match[groups[g]:groups[g+1]]
		}
	}
	return match
}

// setsAside reports whether the allowlist sets the candidate aside: a
// pattern matches its target, or the secret holds a stop word. Under
// condition AND, every kind the allowlist has must hit.
func (a *allowlist) setsAside(match, secret, lowerSecret []byte) bool {
	target := secret
	if a.target == targetMatch {
		target = match
	}
	regexHit := false
	for _, re := range a.regexes {
		if re.Match(target) {
			regexHit = true
			break
		}
	}
	stopHit := false
	for _, w := range a.stopwords {
		if bytes.Contains(lowerSecret, w) {
			stopHit = true
			break
		}
	}
	if !a.all {
		return regexHit || stopHit
	}
	return (len(a.regexes) == 0 || regexHit) && (len(a.stopwords) == 0 || stopHit)
}

// shannonEntropy is the Shannon entropy of b in bits per byte. gitleaks
// counts runes, which differs from bytes only outside ASCII.
func shannonEntropy(b []byte) float64 {
	if len(b) == 0 {
		return 0
	}
	var counts [256]int
	for _, c := range b {
		counts[c]++
	}
	n := float64(len(b))
	h := 0.0
	for _, c := range counts {
		if c > 0 {
			p := float64(c) / n
			h -= p * math.Log2(p)
		}
	}
	return h
}

// asciiLower appends b to dst with the ASCII letters in lower case. Its
// output has the length of its input, which bytes.ToLower doesn't
// promise for invalid UTF-8.
func asciiLower(dst, b []byte) []byte {
	for _, c := range b {
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		dst = append(dst, c)
	}
	return dst
}
