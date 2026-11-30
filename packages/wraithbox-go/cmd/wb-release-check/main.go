// Command wb-release-check checks a Claude Code release for an image
// build: the detached signature of its manifest, the manifest's version
// and entry, and the binary (S14-01-install, "Check";
// S04-05-helper-programs, "`wb-release-check`").
//
// Its start interface: no arguments; an empty environment, which it
// doesn't read; descriptor 2 its log pipe; descriptor 3 the result
// channel, a connected Unix-domain stream socket; descriptor 4 the
// manifest; descriptor 5 the signature; and descriptor 6 the binary,
// each a regular file open for reading only. It confines itself first,
// then checks its descriptors, exchanges version records with wb-hostd
// on the result channel (S04-08-records-and-bounds, "Between host
// processes"), reads the requested version from it, runs the check,
// writes one result record to it, and exits. It is never restarted.
package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/agent"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/agent/claude"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/selfsandbox"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/releasecheck"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/releasecheck/record"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/version"
)

// guestOS is the guest the release is for. V1 has only macOS guests
// (S12-platforms).
const guestOS = platform.MacOS

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil)).With(slog.String("version", version.Build()))
	slog.SetDefault(log)
	os.Exit(run(context.Background(), log, os.Args[1:], claude.New(), version.Build()))
}

// run is wb-release-check's main, ag the agent whose release it checks,
// and own its build version. It returns the exit status: 0 after a pass
// record, and 1 after a fail record or any refusal, each logged with its
// rule.
func run(ctx context.Context, log *slog.Logger, args []string, ag agent.Agent, own string) int {
	if len(args) > 0 {
		logRefusal(log, record.RuleArguments, "wb-release-check takes no argument")
		return 1
	}
	// SEC12-least-privilege: confined before any descriptor is read
	// (S04-05-helper-programs, "`wb-release-check`").
	if err := selfsandbox.Confine(profile, nil); err != nil {
		return 1
	}
	fds, err := openDescriptors()
	if err != nil {
		logRefusal(log, record.RuleDescriptorInvalid, err.Error())
		return 1
	}
	defer fds.close()
	policy, err := releasecheck.NewPolicy(ag.Install(), guestOS)
	if err != nil {
		logRefusal(log, record.RuleKeyInvalid, err.Error())
		return 1
	}
	if !serve(ctx, log, fds, policy, own) {
		return 1
	}
	return 0
}

// logRefusal logs a refusal of the start, which writes no record.
func logRefusal(log *slog.Logger, rule record.Rule, reason string) {
	log.LogAttrs(context.Background(), slog.LevelError, "wb-release-check start refused",
		slog.String("rule", string(rule)), slog.String("decision", "refuse"),
		slog.String("reason", reason))
}
