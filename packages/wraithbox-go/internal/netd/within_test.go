package netd_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd"
)

// TestWithin checks that Within fails a call that returned nil after
// its deadline on the clock it was given, before the context's timer
// ran, and one whose context was done, refuses to run a call without a
// deadline, and passes an on-time call.
func TestWithin(t *testing.T) {
	errDown := errors.New("down")
	cases := []struct {
		name    string
		timeout time.Duration // zero for no deadline
		took    time.Duration // how far the call moves the clock
		cancel  bool          // the caller cancels during the call
		callErr error
		want    error // nil for success
	}{
		{"on time", time.Hour, time.Millisecond, false, nil, nil},
		{"late", time.Hour, 2 * time.Hour, false, nil, context.DeadlineExceeded},
		{"no deadline", 0, 0, false, nil, netd.ErrNoDeadline},
		{"canceled", time.Hour, 0, true, nil, context.Canceled},
		{"call fails", time.Hour, 0, false, errDown, errDown},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if c.timeout > 0 {
				var stop context.CancelFunc
				ctx, stop = context.WithTimeout(ctx, c.timeout)
				defer stop()
			}
			clock := time.Unix(1_000_000, 0)
			now := func() time.Time { return clock }
			ran := false
			err := netd.Within(ctx, now, func(context.Context) error {
				ran = true
				clock = clock.Add(c.took)
				if c.cancel {
					cancel()
				}
				return c.callErr
			})
			switch {
			case c.want == nil && err != nil:
				t.Fatalf("Within: %v, want nil", err)
			case c.want != nil && !errors.Is(err, c.want):
				t.Fatalf("Within: %v, want %v", err, c.want)
			}
			if wantRun := c.timeout > 0; ran != wantRun {
				t.Fatalf("call ran %v, want %v", ran, wantRun)
			}
		})
	}
}
