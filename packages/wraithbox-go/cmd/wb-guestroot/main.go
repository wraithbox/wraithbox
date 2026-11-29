// Command wb-guestroot is the admin path's daemon in the guest, as root
// (S15-05-admin-path). It serves GuestRootService to wb-hostd on its own
// vsock port, guestsock.AdminPort, and runs `/bin/zsh -l` as root on a
// PTY for a `wb vm admin` call. It is apart from wb-guestd, so it
// answers while wb-guestd is dead, wedged or restarting
// (X31-admin-channel).
//
// Before it listens, it updates itself, and only itself, from the guest
// tools disk when the disk's version isn't its own, and runs the
// installed wb-guestroot in its place (S06-12-guest-agent, "Update at
// start"). wb-guestd installs every other program on the disk.
//
// It logs one JSON object per line on standard error, as wb-guestd
// does. The service manager sends standard error to a file in the guest.
package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guestroot"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guestupdate"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/guestsock"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/version"
)

func main() {
	os.Exit(run())
}

func run() int {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	own := version.Build()
	log.LogAttrs(ctx, slog.LevelInfo, "starting",
		slog.String("version", version.Label(own)), slog.Int("pid", os.Getpid()))

	// It installs itself only, so each program on the disk has one
	// installer (S15-05-admin-path, "Its version").
	err := guestupdate.AtStart(ctx, guestupdate.Config{
		Own: own, Log: log, Programs: []string{guestupdate.RootName}, Self: guestupdate.RootName,
	})
	if err != nil {
		if ctx.Err() != nil {
			return 0 // stopped while it waited for the tools disk
		}
		return 1 // AtStart logged it: the installed wb-guestroot didn't run
	}

	// The listener closes a connection from any CID but the host's
	// (S15-05-admin-path, "Apart from the agent paths").
	lis, err := guestsock.Listen(ctx, log, guestsock.AdminPort)
	if errors.Is(err, context.Canceled) {
		return 0 // stopped while the port was still in use
	}
	if err != nil {
		return 1 // Listen logged the errno and the rule
	}
	srv := guestroot.NewServer(guestroot.Config{Own: own, Log: log})
	// On SIGTERM, Stop ends every Shell call, and each hangs its group
	// up. wb-guestroot exits before a kill delay passes, so a group that
	// ignores the hangup runs on until the VM stops (S15-05-admin-path,
	// "Marked").
	go func() {
		<-ctx.Done()
		srv.Stop()
	}()
	if err := srv.Serve(lis); err != nil && ctx.Err() == nil {
		log.LogAttrs(ctx, slog.LevelError, "serve failed", slog.String("error", err.Error()))
		return 1
	}
	log.LogAttrs(ctx, slog.LevelInfo, "stopped")
	return 0
}
