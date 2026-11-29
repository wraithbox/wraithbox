package netd

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrNoDeadline is Within's error for a ctx without a deadline: every
// write and send has a bound.
var ErrNoDeadline = errors.New("netd: a write or send without a deadline")

// Within runs call, one write or send, under ctx and fails it when it
// returned after ctx's deadline, even without an error. A write or send
// that takes longer than its bound counts as failed
// (S07-03-dns "Wildcard budget", S07-05-stream-hand-off "Transport",
// S07-06-name-mapping, S04-08-records-and-bounds "Accounting records").
//
// Lateness is decided on now, not by ctx.Err(): ctx.Err() is set only
// once the context's timer has run, so a call that returns after the
// deadline but before the timer fires would pass. The call's start is
// read on now first, then the time ctx allows, once, on the clock ctx's
// deadline is on, so any time between the two reads counts toward late.
// The time the call took is read on now. In wb-netd now is time.Now, and
// a test passes a clock it moves by hand. Outside tests now must be
// time.Now, or a monotonic clock in step with it.
//
// A ctx without a deadline would leave the call unbounded, so Within
// fails it without running it. A ctx that is done when the call returns
// fails it as well, with ctx's cause: the caller gave up on the call, or
// the timer ran.
func Within(ctx context.Context, now func() time.Time, call func(context.Context) error) error {
	start := now()
	deadline, bounded := ctx.Deadline()
	if !bounded {
		return ErrNoDeadline
	}
	allowed := time.Until(deadline)
	if err := call(ctx); err != nil {
		return err
	}
	if took := now().Sub(start); took >= allowed {
		return fmt.Errorf("returned after its deadline, took %s of %s: %w", took, allowed, context.DeadlineExceeded)
	}
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return nil
}
