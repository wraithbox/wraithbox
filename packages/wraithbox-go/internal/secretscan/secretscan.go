// Package secretscan is the secret scanner of S06-18-secret-scanner:
// Wraith Box's own matcher over gitleaks' default rule file, vendored
// in rules/ at a pinned commit (S10-01-libraries, "Secret scanner
// rules"). The image seal in wb-guestd and both carry-ins in wb link
// it, so they match with the same rules (SEC04-no-guest-secrets).
//
// The package is pure Go and only matches bytes. It has no cgo and no
// platform code, it doesn't open files and it doesn't log: its callers
// walk the files, add the path to a result, log it, and decide what a
// result means (S06-18-secret-scanner, "What it reports").
//
// A Result holds the rule ID of a match and nothing else. No result or
// error of this package holds a byte that a rule matched, nor its place
// in the file (SEC10-audit).
package secretscan

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"time"
)

// The rules of the scanner's results and errors (S06-18-secret-scanner,
// "What it reports"). A match is a Result with Matched set, and callers
// report it with RuleMatch and the rule ID. Every other rule is an
// *Error.
const (
	// RuleMatch is the rule a caller reports a match with, next to the
	// rule ID of the Result.
	RuleMatch = "secret-scan-match"
	// RuleUndecodable: the content starts with the byte order mark of
	// UTF-16 and doesn't decode, or with the mark of UTF-32.
	RuleUndecodable = "secret-scan-undecodable"
	// RuleArchive: the content is an archive, and the caller didn't set
	// Input.ScanArchives.
	RuleArchive = "secret-scan-archive"
	// RuleTooLarge: the content is over MaxSize. It isn't read.
	RuleTooLarge = "secret-scan-too-large"
	// RuleTimeout: the caller's context ended, or the scan passed
	// FileTimeout.
	RuleTimeout = "secret-scan-timeout"
	// RuleRulesInvalid: the embedded rules didn't load. Every scan
	// fails with it.
	RuleRulesInvalid = "secret-scan-rules-invalid"
)

// MaxSize is the matcher's own cap on one file's content, in bytes
// (S06-18-secret-scanner, "Bounds"). Content over it isn't read. The
// carry-ins have lower caps of their own, which apply first. The
// benchmark BenchmarkScanWorstCase scans content at this cap.
const MaxSize = 4 << 20

// FileTimeout is the deadline of one file's scan, on top of the
// caller's own deadline for the whole run (S06-18-secret-scanner,
// "Bounds"). BenchmarkScanWorstCase, at MaxSize on an Apple M6, took
// 2.8 s for nested encodings, 33 s for one run of random base64, 27 s
// with a percent escape after it, 11 s for lines that each end in an
// escape nested five deep, and 372 s for text that holds every rule's
// keywords between runs of word characters. 4 MiB of Go source took
// 5.6 s, and one pattern's call took up to 7.3 s. The scan checks the
// deadline between calls, so it can end up to one call after it. The
// deadline is above every case but the keyword one, so a real file
// finishes on a slower machine too, and text built to make every rule
// run fails closed with RuleTimeout (SEC13-bounded-resources).
const FileTimeout = 60 * time.Second

// Input is one file for Scan.
type Input struct {
	// Path is the file's path. Only the rules that match a file by its
	// path, such as pkcs12-file, read it.
	Path string
	// Size is the content's length as the caller knows it, from fstat
	// for example. Over MaxSize, Scan returns RuleTooLarge without
	// reading Content.
	Size int64
	// Content is the file's content. Scan reads at most MaxSize+1
	// bytes of it, and gives RuleTooLarge when there are more than
	// MaxSize. It fails when Content is nil or ends before Size bytes,
	// unless Size is 0. A clean result is only about the bytes Scan
	// read, so a caller that sends the file on must send those bytes,
	// not read the file again.
	Content io.Reader
	// ScanArchives scans an archive as raw bytes, without unpacking it.
	// Only the seal sets it. Otherwise an archive gives RuleArchive
	// (S06-18-secret-scanner, "What it reads").
	ScanArchives bool
}

// Result is a scan that ended without an error: a match with its rule
// ID, or a clean file.
type Result struct {
	Matched bool
	// RuleID is the ID of the rule that matched, such as github-pat.
	// It is empty when Matched is false.
	RuleID string
}

// Error is a scan that failed, with the rule that says why. Its text
// never holds content bytes.
type Error struct {
	Rule   string
	Reason string
}

func (e *Error) Error() string {
	if e.Reason == "" {
		return e.Rule
	}
	return e.Rule + ": " + e.Reason
}

// RuleOf returns the rule of err when it is an *Error, and "" otherwise.
// A read error of Input.Content, or content that doesn't fit its Size,
// isn't an *Error.
func RuleOf(err error) string {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Rule
	}
	return ""
}

// Scan scans one file with the embedded rules, which load at the first
// scan (S06-18-secret-scanner). It returns a Result, an *Error with
// one of the rules above, or an error from reading Input.Content.
// It stops at the first match.
func Scan(ctx context.Context, in Input) (Result, error) {
	return scan(ctx, defaultRules, FileTimeout, in)
}

// RuleIDs returns the IDs of the loaded rules, in the order of the
// vendored file. wb-hostd checks the rule IDs of the seal's answer
// against them (S06-18-secret-scanner, "The seal's answer"). It fails
// with RuleRulesInvalid as Scan does.
func RuleIDs() ([]string, error) {
	set, err := defaultRules()
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(set.rules))
	for i := range set.rules {
		ids = append(ids, set.rules[i].id)
	}
	return ids, nil
}

// scan is Scan over the rule set that load returns and with a file
// deadline of timeout, so a test can give it broken rules and the
// benchmark can time a scan past FileTimeout.
func scan(ctx context.Context, load func() (*ruleSet, error), timeout time.Duration, in Input) (Result, error) {
	set, err := load()
	if err != nil {
		return Result{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return Result{}, timeoutError(err)
	}
	if id := set.matchPath(in.Path); id != "" {
		return Result{Matched: true, RuleID: id}, nil
	}
	content, err := readCapped(in)
	if err != nil {
		return Result{}, err
	}
	if !in.ScanArchives {
		if format := archiveFormat(content); format != "" {
			return Result{}, &Error{Rule: RuleArchive, Reason: "the content is a " + format + " archive"}
		}
	}
	decoded, err := decodeUnicode(content)
	if err != nil {
		return Result{}, err
	}
	s := newScanState(ctx, set)
	id, err := s.scanText(content)
	if id == "" && err == nil && decoded != nil {
		id, err = s.scanText(decoded)
	}
	if err != nil {
		return Result{}, err
	}
	return Result{Matched: id != "", RuleID: id}, nil
}

// readCapped reads the content of in, refusing it unread when its size
// is over MaxSize, and refusing it once more than MaxSize bytes come
// (S06-18-secret-scanner, "Bounds").
func readCapped(in Input) ([]byte, error) {
	if in.Size > MaxSize {
		return nil, tooLarge()
	}
	if in.Content == nil {
		if in.Size > 0 {
			return nil, errors.New("secretscan: the content is nil and its size isn't 0")
		}
		return nil, nil
	}
	var buf bytes.Buffer
	if in.Size > 0 {
		buf.Grow(int(in.Size))
	}
	n, err := buf.ReadFrom(io.LimitReader(in.Content, MaxSize+1))
	if err != nil {
		return nil, fmt.Errorf("secretscan: read the content: %w", err)
	}
	if n > MaxSize {
		return nil, tooLarge()
	}
	if n < in.Size {
		return nil, fmt.Errorf("secretscan: the content ended after %d of its %d bytes", n, in.Size)
	}
	return buf.Bytes(), nil
}

func tooLarge() *Error {
	return &Error{Rule: RuleTooLarge, Reason: fmt.Sprintf("the content is over %d bytes", MaxSize)}
}

func timeoutError(cause error) *Error {
	return &Error{Rule: RuleTimeout, Reason: cause.Error()}
}
