// Command wb-download fetches what an image build needs from the
// internet: Apple's restore image catalog and one restore image, or the
// stable channel file or one Claude Code release (S17-03-downloads,
// S17-04-restore-and-release, S04-05-host-helpers, "`wb-download`").
//
// Its start interface: no arguments; WB_DOWNLOAD_ENTRY in its fixed
// environment, restore or claude; descriptor 2 its log pipe; descriptor
// 3 the request pipe, which it reads; descriptor 4 the result pipe,
// which it writes; and from descriptor 5 the output files. It sets its
// file size limit first, works out its bundle from its own path,
// confines itself, checks its descriptors, exchanges version records
// with wb-hostd (S04-08-records-and-bounds, "Between host processes"),
// runs one download, and exits. It is never restarted.
package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/download"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/download/record"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/filelimit"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/selfsandbox"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/version"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil)).With(slog.String("version", version.Build()))
	slog.SetDefault(log)
	os.Exit(run(context.Background(), log, os.Args[1:], os.Getenv, version.Build()))
}

// run is wb-download's main, and own is its build version. It returns the
// exit status: 0 after a run that ends with download-done, and 1 after
// any refusal or failure, each logged with its rule.
func run(ctx context.Context, log *slog.Logger, args []string, getenv func(string) string, own string) int {
	entry, r := checkStart(args, getenv)
	if r != nil {
		logRefusal(log, r)
		return 1
	}
	// SEC13-bounded-resources: the entry's file size limit, soft and
	// hard, before anything else, so no write of this process passes it
	// (S17-03-downloads, "Entries").
	if err := filelimit.Set(record.FileSizeLimit(entry)); err != nil {
		logRefusal(log, &refusal{Rule: record.RuleFileLimit, Detail: err.Error()})
		return 1
	}
	bundle, r := bundlePath()
	if r != nil {
		logRefusal(log, r)
		return 1
	}
	// SEC12-least-privilege: confined before any descriptor is read
	// (S17-03-downloads, "Confinement").
	if err := selfsandbox.Confine(profile, map[string]string{"BUNDLE": bundle}); err != nil {
		return 1
	}
	fds, r := openDescriptors(entry)
	if r != nil {
		logRefusal(log, r)
		return 1
	}
	cfg := download.Config{
		Entry: entry, Own: own, Log: log,
		Requests: fds.requests, Results: fds.results, Files: fds.files,
	}
	if fl := download.Serve(ctx, cfg); fl != nil {
		return 1
	}
	return 0
}
