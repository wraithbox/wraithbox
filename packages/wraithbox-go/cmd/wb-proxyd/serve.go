package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/eventchan"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostversion"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/handoff"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/ratelog"
)

// closeTimeout bounds the flush of the event channel at the end. It
// outlasts eventchan.BlockAfter, so a record whose first write found the
// channel full is still written (eventchan.Sender.Close drops what is
// queued when its ctx ends).
const closeTimeout = 3 * time.Second

// The rules of wb-proxyd's end and of its stub stream handler
// (S04-13-proxyd-start, "Start interface").
const (
	// ruleStopped: wb-hostd closed the control channel, and wb-proxyd
	// exits 0.
	ruleStopped = "proxyd-stopped"
	// ruleFailed: the start or the control channel failed, and
	// wb-proxyd exits 1.
	ruleFailed = "proxyd-failed"
	// rulePipelineMissing: a stream passed the hand-off checks, and
	// wb-proxyd has no stream pipeline yet, so it resets the stream
	// (SEC05-default-deny). The pipeline replaces the stub (I889).
	rulePipelineMissing = "proxyd-pipeline-missing"
)

// refuseStreams is the stream handler until the stream pipeline is
// built: it resets every stream that passed the hand-off checks, so no
// stream reaches upstream (SEC05-default-deny).
type refuseStreams struct {
	log *slog.Logger
}

// HandleStream resets s and logs the decision with its rule.
func (h refuseStreams) HandleStream(s *handoff.Stream) {
	h.log.LogAttrs(context.Background(), slog.LevelWarn, "stream refused",
		slog.String("rule", rulePipelineMissing), slog.String("decision", "reset"),
		slog.String("vm", s.VM), slog.Uint64("generation", s.Generation), slog.String("name", s.Name.String()),
		slog.Int("port", int(s.Port)))
	s.Reset()
}

// serve opens the event sender and the accounting writer, and runs the
// receiver on the control channel until it ends. It returns the exit
// status.
func serve(ctx context.Context, log *slog.Logger, ch *channels, own string) int {
	events, err := eventchan.New(eventchan.Config{Conn: ch.events, Logger: log})
	if err != nil {
		ch.close()
		fail(ctx, log, "start", err)
		return 1
	}
	acct, err := newAccounting(ch.accounting, own, log, hostversion.Timeout)
	if err != nil {
		closeEvents(events)
		_ = ch.control.Close()
		fail(ctx, log, "start", err)
		return 1
	}
	recv, err := handoff.NewReceiver(handoff.Config{
		Version: own, Handler: refuseStreams{log: ratelog.New(log)}, Wildcard: acct, Log: log,
	})
	if err == nil {
		// Serve closes the control channel, every hand-off socket and
		// every stream when it returns: with no control channel a
		// narrowing policy can't arrive (SEC05-default-deny).
		err = recv.Serve(ctx, ch.control)
	} else {
		_ = ch.control.Close()
	}
	closeEvents(events)
	acct.close()
	if err != nil {
		fail(ctx, log, "serve", err)
		return 1
	}
	log.LogAttrs(ctx, slog.LevelInfo, "wb-proxyd stopped",
		slog.String("rule", ruleStopped), slog.String("decision", "stop"),
		slog.String("reason", "wb-hostd closed the control channel"))
	return 0
}

// closeEvents flushes the event sender within closeTimeout and closes
// the event channel. Each stream and socket closed before it, so any
// record of theirs is queued. Until the pipeline (I889) nothing emits
// a record, and the flush has nothing to write.
func closeEvents(events *eventchan.Sender) {
	ctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
	defer cancel()
	_ = events.Close(ctx)
}

// fail logs why wb-proxyd ends early.
func fail(ctx context.Context, log *slog.Logger, step string, err error) {
	log.LogAttrs(ctx, slog.LevelError, "wb-proxyd failed",
		slog.String("rule", ruleFailed), slog.String("decision", "exit"),
		slog.String("step", step), slog.String("reason", err.Error()))
}
