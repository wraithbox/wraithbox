package handoff

import (
	"testing"

	netdSide "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/handoff"
)

// TestStreamWriteTimeoutAfterNetd keeps wb-proxyd's bound on a stream's
// writes longer than wb-netd's on the guest's writes, as
// S07-20-handoff-sockets, "Stream bounds", asks.
func TestStreamWriteTimeoutAfterNetd(t *testing.T) {
	if StreamWriteTimeout <= netdSide.GuestWriteTimeout {
		t.Errorf("StreamWriteTimeout %v isn't longer than wb-netd's GuestWriteTimeout %v",
			StreamWriteTimeout, netdSide.GuestWriteTimeout)
	}
}
