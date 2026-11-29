// Package releasecheck is the check of a Claude Code release that
// wb-release-check runs, and the two records between it and wb-hostd:
// the requested version wb-hostd writes, and the result record
// wb-release-check writes (S14-01-install, "Check";
// S04-05-helper-programs, "`wb-release-check`"). wb-hostd imports the
// record reader, so the writer and the reader's form check are in one
// package.
//
// The manifest, its signature and the binary are bytes from the
// network. Only wb-release-check, confined, parses them
// (SEC12-least-privilege). Every parser here has a fuzz target.
package releasecheck

// Rule names the rule behind a decision, for the log and the record.
type Rule string

// The rules of a failed check, one per check of S14-01-install, "Check",
// in the order the checks run. Each is the rule of a fail record.
const (
	// RuleSignatureInvalid: the detached signature doesn't verify over
	// the manifest with the compiled-in key, or is outside the one form
	// the check reads (internal/releasecheck/pgpsig). Check 1.
	RuleSignatureInvalid Rule = "claude-release-signature-invalid"
	// RuleManifestInvalid: the signed manifest is larger than
	// MaxManifest, or its parser refuses it.
	RuleManifestInvalid Rule = "claude-release-manifest-invalid"
	// RuleVersionMismatch: the manifest's version isn't the requested
	// version. Check 2.
	RuleVersionMismatch Rule = "claude-release-version-mismatch"
	// RuleBelowMinimum: the version is older than the compiled-in
	// minimum. Check 3.
	RuleBelowMinimum Rule = "claude-release-below-minimum"
	// RuleNoPlatform: the manifest has no entry for the guest's
	// platform. Check 4.
	RuleNoPlatform Rule = "claude-release-no-platform"
	// RuleBinaryName: the entry's binary isn't the file name the
	// download used. Check 5.
	RuleBinaryName Rule = "claude-release-binary-name"
	// RuleBinaryMismatch: the binary's size or SHA-256 isn't the
	// entry's. Check 6.
	RuleBinaryMismatch Rule = "claude-release-binary-mismatch"
	// RuleRequestInvalid: the requested version wb-hostd wrote isn't one
	// line holding MAJOR.MINOR.PATCH.
	RuleRequestInvalid Rule = "release-check-request-invalid"
)

// The rules of wb-release-check's start and its pass. They are logged
// and never written in a record.
const (
	// RuleChecked: every check passed, and the record is pass.
	RuleChecked Rule = "claude-release-checked"
	// RuleArguments: wb-release-check got an argument.
	RuleArguments Rule = "release-check-arguments"
	// RuleDescriptorInvalid: a descriptor of the start interface is
	// missing, of the wrong type or open the wrong way, or a descriptor
	// past them is open.
	RuleDescriptorInvalid Rule = "release-check-descriptor-invalid"
	// RuleKeyInvalid: the agent's compiled-in release key or minimum
	// version doesn't parse.
	RuleKeyInvalid Rule = "release-check-key-invalid"
	// RuleRecordFailed: the result record couldn't be written.
	RuleRecordFailed Rule = "release-check-record-failed"
)

// failRules are the rules a fail record may name.
var failRules = map[Rule]bool{
	RuleSignatureInvalid: true,
	RuleManifestInvalid:  true,
	RuleVersionMismatch:  true,
	RuleBelowMinimum:     true,
	RuleNoPlatform:       true,
	RuleBinaryName:       true,
	RuleBinaryMismatch:   true,
	RuleRequestInvalid:   true,
}
