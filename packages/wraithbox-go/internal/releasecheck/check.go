package releasecheck

import (
	"crypto/sha256"
	"fmt"
	"io"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/agent"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/releasecheck/pgpsig"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/releasecheck/record"
)

// Policy is what the check compares a release with, from the agent's
// Install for one guest operating system.
type Policy struct {
	key      *pgpsig.PublicKey
	minimum  record.Version
	platform string
	binary   string
}

// NewPolicy returns the policy of install for a guest of guest. It fails
// when the key or the minimum doesn't parse, or install has no release
// for guest.
func NewPolicy(install agent.Install, guest platform.OS) (*Policy, error) {
	rel, ok := install.Releases[guest]
	if !ok {
		return nil, fmt.Errorf("policy: no release for a %s guest", guest)
	}
	key, err := pgpsig.ParsePublicKey(install.ReleaseKey)
	if err != nil {
		return nil, fmt.Errorf("policy: the release key: %w", err)
	}
	minimum, err := record.ParseVersion(install.MinimumVersion)
	if err != nil {
		return nil, fmt.Errorf("policy: the minimum: %w", err)
	}
	return &Policy{key: key, minimum: minimum, platform: rel.Platform, binary: rel.BinaryName}, nil
}

// Inputs are what one check reads: the version wb-hostd asked for, and
// the three files of the release.
type Inputs struct {
	Requested string
	Manifest  io.Reader
	Signature io.Reader
	Binary    io.Reader
}

// Result is the outcome of one check: the record, and for a failure the
// reason, for the log.
type Result struct {
	Record record.Record
	Detail string
}

func fail(rule record.Rule, format string, args ...any) Result {
	return Result{Record: record.Record{Rule: rule}, Detail: fmt.Sprintf(format, args...)}
}

// Check runs the checks of S14-01-install, "Check", in order, and stops
// at the first that fails. The signature is checked over the raw
// manifest bytes before the JSON parser reads them, so the parser only
// runs on bytes the release key signed. The record of a pass carries the
// manifest's signed SHA-256, which equals the binary's.
func (p *Policy) Check(in Inputs) Result {
	requested, err := record.ParseVersion(in.Requested)
	if err != nil {
		return fail(record.RuleRequestInvalid, "%v", err)
	}
	manifest, err := readBounded(in.Manifest, MaxManifest)
	if err != nil {
		return fail(record.RuleManifestInvalid, "the manifest: %v", err)
	}
	if r, ok := p.checkSignature(manifest, in.Signature); !ok {
		return r
	}
	m, err := ParseManifest(manifest, p.platform)
	if err != nil {
		return fail(record.RuleManifestInvalid, "%v", err)
	}
	// Both versions are in ParseVersion's form, so equal versions are
	// equal bytes.
	if m.Version != in.Requested {
		return fail(record.RuleVersionMismatch, "the manifest is of version %s, and %s was requested", m.Version, in.Requested)
	}
	if requested.Less(p.minimum) {
		return fail(record.RuleBelowMinimum, "version %s is older than the minimum, %s", m.Version, p.minimum)
	}
	if m.Entry == nil {
		return fail(record.RuleNoPlatform, "the manifest has no entry for %s", p.platform)
	}
	if m.Entry.Binary != p.binary {
		return fail(record.RuleBinaryName, "the %s entry's binary is %q, not %q", p.platform, m.Entry.Binary, p.binary)
	}
	return p.checkBinary(m.Entry, in.Binary)
}

// checkSignature is check 1: the detached signature verifies over the
// manifest with the compiled-in key.
func (p *Policy) checkSignature(manifest []byte, sigFile io.Reader) (Result, bool) {
	armored, err := readBounded(sigFile, pgpsig.MaxArmored)
	if err != nil {
		return fail(record.RuleSignatureInvalid, "the signature: %v", err), false
	}
	packet, err := pgpsig.Dearmor(armored, pgpsig.TypeSignature)
	if err != nil {
		return fail(record.RuleSignatureInvalid, "%v", err), false
	}
	sig, err := pgpsig.ParseSignature(packet)
	if err != nil {
		return fail(record.RuleSignatureInvalid, "%v", err), false
	}
	if err := pgpsig.Verify(p.key, sig, manifest); err != nil {
		return fail(record.RuleSignatureInvalid, "%v", err), false
	}
	return Result{}, true
}

// checkBinary is check 6: the binary's size and SHA-256 are the entry's.
// It reads at most the entry's size and one byte.
func (p *Policy) checkBinary(e *Entry, binary io.Reader) Result {
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(binary, e.Size+1))
	if err != nil {
		return fail(record.RuleBinaryMismatch, "reading the binary: %v", err)
	}
	if n > e.Size {
		return fail(record.RuleBinaryMismatch, "the binary is longer than the manifest's %d bytes", e.Size)
	}
	if n < e.Size {
		return fail(record.RuleBinaryMismatch, "the binary has %d bytes, and the manifest says %d", n, e.Size)
	}
	var sum [sha256.Size]byte
	h.Sum(sum[:0])
	if sum != e.Checksum {
		return fail(record.RuleBinaryMismatch, "the binary's SHA-256 is %x, and the manifest says %x", sum, e.Checksum)
	}
	return Result{Record: record.Record{Pass: true, Checksum: e.Checksum}}
}

// readBounded reads r to its end, and refuses more than limit bytes.
func readBounded(r io.Reader, limit int) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if len(b) > limit {
		return nil, fmt.Errorf("more than %d bytes", limit)
	}
	return b, nil
}
