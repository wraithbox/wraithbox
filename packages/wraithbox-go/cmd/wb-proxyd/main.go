// Command wb-proxyd is the egress proxy: it applies HTTP policy, replaces
// credentials and makes every upstream connection for the guests.
// wb-download, which fetches what an image build needs, connects to the
// internet as well (S17-install-and-upgrade). See S07-egress-gateway and
// S09-policy-credentials-audit.
//
// One wb-proxyd serves both VM slots (S04-07-supervision, "One
// `wb-proxyd` for both VMs"), and wb-hostd starts it
// (S04-13-proxyd-start). Its start interface: no arguments, an empty
// environment, and these descriptors, each an end of a Unix datagram
// socketpair but the log pipe:
//
//	2  the log pipe
//	3  the control channel
//	4  the event channel
//	5  the accounting channel
//
// It works out its helper bundle's real path and confines itself first,
// then checks the descriptors, and exits with the rule
// proxyd-descriptor-invalid when one is wrong. It raises its descriptor
// limit to the bound of S07-20-handoff-sockets, "Who a failure is
// charged to", or exits with proxyd-descriptor-limit. Then it serves the
// control channel until wb-hostd closes it. The hand-off sockets arrive
// on the control channel, one per message, each with its VM slot,
// generation and socket number (S07-20-handoff-sockets, "Identity"). It
// is never restarted (S04-07-supervision).
package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/selfsandbox"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/sandbox"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/version"
)

// The rules of wb-proxyd's start (S04-13-proxyd-start, "Start
// interface").
const (
	// ruleArguments: wb-proxyd takes no argument.
	ruleArguments = "proxyd-arguments"
	// ruleBundleUnknown: wb-proxyd's real path isn't
	// <dir>/wb-proxyd.app/Contents/MacOS/wb-proxyd, so the profile's
	// BUNDLE parameter is unknown.
	ruleBundleUnknown = "proxyd-bundle-unknown"
	// ruleDescriptorInvalid: a descriptor of the start interface is
	// missing or of the wrong kind, or one above it is open.
	ruleDescriptorInvalid = "proxyd-descriptor-invalid"
	// ruleDescriptorLimit: the descriptor limit can't be raised to the
	// bound (S07-20-handoff-sockets, "Audit").
	ruleDescriptorLimit = "proxyd-descriptor-limit"
	// ruleConfineFailed: the confinement failed without a refusal of its
	// own, as on a platform where it isn't built.
	ruleConfineFailed = "proxyd-confine-failed"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil)).With(slog.String("version", version.Build()))
	slog.SetDefault(log)
	os.Exit(run(context.Background(), log, os.Args[1:], version.Build()))
}

// run is wb-proxyd's main, and own is its build version. It returns the
// exit status: 0 when wb-hostd closed the control channel, 1 after a
// refusal or a failure, each logged with its rule.
func run(ctx context.Context, log *slog.Logger, args []string, own string) int {
	in := openAtStart()
	if len(args) > 0 {
		refuse(ctx, log, ruleArguments, slog.Int("arguments", len(args)))
		return 1
	}
	// The local time zone is loaded on its first use. Use it before the
	// profile denies its file, so log records keep their offset.
	_ = time.Now().Local().String()
	bundle, err := bundlePath()
	if err != nil {
		refuse(ctx, log, ruleBundleUnknown, slog.String("reason", err.Error()))
		return 1
	}
	// SEC12-least-privilege: confined before any descriptor is read
	// (S04-03-self-sandboxing, "Confined first thing in main").
	// Confine logs its own refusals. Any other error, such as on a
	// platform without confinement, is logged here.
	if err := selfsandbox.Confine(sandbox.Profile, map[string]string{sandbox.ParamBundle: bundle}); err != nil {
		if _, ok := errors.AsType[*selfsandbox.Refusal](err); !ok {
			refuse(ctx, log, ruleConfineFailed, slog.String("reason", err.Error()))
		}
		return 1
	}
	ch, err := openDescriptors(in)
	if err != nil {
		refuse(ctx, log, ruleDescriptorInvalid, slog.String("reason", err.Error()))
		return 1
	}
	if err := raiseLimit(ctx, log); err != nil {
		ch.close()
		refuse(ctx, log, ruleDescriptorLimit, slog.String("reason", err.Error()))
		return 1
	}
	return serve(ctx, log, ch, own)
}

// bundlePath works out the real path of wb-proxyd's helper bundle, the
// profile's BUNDLE parameter. It runs before the confinement, which
// denies the metadata of the bundle's parents.
func bundlePath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return "", err
	}
	return sandbox.Bundle(resolved)
}

// refuse logs a refusal of the start with its rule.
func refuse(ctx context.Context, log *slog.Logger, rule string, attrs ...slog.Attr) {
	log.LogAttrs(ctx, slog.LevelError, "wb-proxyd start refused",
		append([]slog.Attr{slog.String("rule", rule), slog.String("decision", "refuse")}, attrs...)...)
}
