package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/download"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/download/record"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guesttext"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdchan"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdmode"
)

// The descriptors of the start interface (S17-03-downloads, "Start
// interface").
const (
	logFD      = 2
	requestFD  = 3
	resultFD   = 4
	firstOutFD = 5
)

// maxOutputs is the most output descriptors an entry takes: a release's
// three files.
const maxOutputs = 3

// programName is the name of the program in the bundle
// (internal/appbundle, Programs).
const programName = "wb-download"

// refusal is a refusal of the start, before the run.
type refusal struct {
	Rule   record.Rule
	Detail string
}

func logRefusal(log *slog.Logger, r *refusal) {
	log.LogAttrs(context.Background(), slog.LevelError, "wb-download start refused",
		slog.String("rule", string(r.Rule)), slog.String("decision", "refuse"),
		slog.String("reason", r.Detail))
}

// checkStart checks the arguments and the entry. The entry comes from
// the launcher entry's fixed environment, never from wb-hostd.
func checkStart(args []string, getenv func(string) string) (string, *refusal) {
	if len(args) > 0 {
		return "", &refusal{Rule: record.RuleArguments, Detail: fmt.Sprintf("wb-download takes no argument, and got %d", len(args))}
	}
	entry := getenv(record.EntryEnv)
	if record.Hosts(entry) == nil {
		return "", &refusal{Rule: record.RuleEntryUnknown, Detail: fmt.Sprintf("%s is %s, not %s or %s",
			record.EntryEnv, strconv.Quote(guesttext.LogField(entry, 64)), record.EntryRestore, record.EntryClaude)}
	}
	return entry, nil
}

// executable is the program's own path. Only a test replaces it.
var executable = os.Executable

// bundlePath works out the real path of the bundle whose program this
// is, the profile's BUNDLE parameter: the real path of the program must
// be <bundle>.app/Contents/MacOS/wb-download.
func bundlePath() (string, *refusal) {
	exe, err := executable()
	if err != nil {
		return "", &refusal{Rule: record.RuleBundleUnknown, Detail: "its own path: " + err.Error()}
	}
	resolved, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return "", &refusal{Rule: record.RuleBundleUnknown, Detail: "the real path of " + exe + ": " + err.Error()}
	}
	macos := filepath.Dir(resolved)
	contents := filepath.Dir(macos)
	app := filepath.Dir(contents)
	if filepath.Base(resolved) != programName || filepath.Base(macos) != "MacOS" ||
		filepath.Base(contents) != "Contents" || !strings.HasSuffix(app, ".app") {
		return "", &refusal{Rule: record.RuleBundleUnknown, Detail: resolved + " isn't <bundle>.app/Contents/MacOS/" + programName}
	}
	return app, nil
}

// descriptors are the checked descriptors of the start interface.
type descriptors struct {
	requests *os.File
	results  *os.File
	files    []download.File
}

// openDescriptors checks each descriptor of the start interface and
// takes it. The request pipe must be a pipe open for reading, the result
// pipe one open for writing, and each output a regular file open for
// writing. The outputs are the descriptors open from firstOutFD on, with
// no gap, and no descriptor above them is open: wb-download inherits the
// start interface's descriptors and no other (SEC12-least-privilege).
// The restore entry takes one output. The claude entry takes one for a
// channel run or three for a release, which Serve checks against the
// request.
func openDescriptors(entry string) (*descriptors, *refusal) {
	invalid := func(format string, args ...any) *refusal {
		return &refusal{Rule: record.RuleDescriptorInvalid, Detail: fmt.Sprintf(format, args...)}
	}
	if err := checkLog(); err != nil {
		return nil, invalid("%v", err)
	}
	requests, err := checkFD(requestFD, "request pipe", true, false)
	if err != nil {
		return nil, invalid("%v", err)
	}
	results, err := checkFD(resultFD, "result pipe", true, true)
	if err != nil {
		return nil, invalid("%v", err)
	}
	n := 0
	for n < maxOutputs {
		if _, err := fdmode.Of(uintptr(firstOutFD + n)); err != nil {
			break
		}
		n++
	}
	extra, err := fdchan.FirstOpenFrom(firstOutFD + n)
	switch {
	case err != nil:
		return nil, invalid("the descriptors above %d: %v", firstOutFD+n-1, err)
	case extra >= 0:
		return nil, invalid("descriptor %d is open, and the outputs end at %d", extra, firstOutFD+n-1)
	case n == 0, entry == record.EntryRestore && n != 1, n == 2:
		return nil, invalid("%d output descriptors for the %s entry", n, entry)
	}
	d := &descriptors{requests: requests, results: results}
	for i := range n {
		f, err := checkFD(uintptr(firstOutFD+i), "output "+strconv.Itoa(i+1), false, true)
		if err != nil {
			return nil, invalid("%v", err)
		}
		d.files = append(d.files, f)
	}
	return d, nil
}

// checkLog checks that descriptor 2, the log pipe, is a pipe open for
// writing (S17-03-downloads, "Start interface", step 5): a log that
// can't be written loses every decision (SEC10-audit). It uses
// os.Stderr, which already holds descriptor 2, so that no second
// *os.File closes it.
func checkLog() error {
	mode, err := fdmode.Of(logFD)
	if err != nil {
		return fmt.Errorf("descriptor %d, the log pipe: %w", logFD, err)
	}
	if !mode.CanWrite() {
		return fmt.Errorf("descriptor %d, the log pipe, is %s", logFD, mode)
	}
	info, err := os.Stderr.Stat()
	if err != nil {
		return fmt.Errorf("descriptor %d, the log pipe: %w", logFD, err)
	}
	if info.Mode().Type() != os.ModeNamedPipe {
		return fmt.Errorf("descriptor %d, the log pipe, is of type %s", logFD, info.Mode().Type())
	}
	return nil
}

// checkFD takes descriptor fd and checks its kind and access mode: a
// pipe or a regular file, open for writing or for reading only.
func checkFD(fd uintptr, name string, pipe, write bool) (*os.File, error) {
	mode, err := fdmode.Of(fd)
	if err != nil {
		return nil, fmt.Errorf("descriptor %d, the %s: %w", fd, name, err)
	}
	if write && !mode.CanWrite() || !write && mode != fdmode.ReadOnly {
		return nil, fmt.Errorf("descriptor %d, the %s, is %s", fd, name, mode)
	}
	f := os.NewFile(fd, name)
	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("descriptor %d, the %s: %w", fd, name, err)
	}
	if pipe && info.Mode().Type() != os.ModeNamedPipe || !pipe && !info.Mode().IsRegular() {
		return nil, fmt.Errorf("descriptor %d, the %s, is of type %s", fd, name, info.Mode().Type())
	}
	return f, nil
}
