package netd

import (
	"context"
	"fmt"
	"time"
)

// Within runs call, one write or send, under ctx and fails it when it
// returned after ctx's deadline, even without an error. A write or send
// that takes longer than its bound counts as failed
// (S07-03-dns "Wildcard budget", S07-05-stream-hand-off "Transport",
// S07-06-name-mapping, S04-08-records-and-bounds "Accounting records").
//
// Lateness is decided on now, not by ctx.Err(): ctx.Err() is set only
// once the context's timer has run, so a call that returns after the
// deadline but before the timer fires would pass. The time ctx allows is
// read once before the call, on the clock ctx's deadline is on, and the
// time the call took is read on now. In wb-netd now is time.Now, and a
// test passes a clock it moves by hand.
//
// A ctx that is done when the call returns fails it as well, with ctx's
// cause: the caller gave up on the call, or the timer ran.
func Within(ctx context.Context, now func() time.Time, call func(context.Context) error) error {
	deadline, bounded := ctx.Deadline()
	allowed := time.Until(deadline)
	start := now()
	if err := call(ctx); err != nil {
		return err
	}
	if took := now().Sub(start); bounded && took >= allowed {
		return fmt.Errorf("returned after its deadline, took %s of %s: %w", took, allowed, context.DeadlineExceeded)
	}
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return nil
}
