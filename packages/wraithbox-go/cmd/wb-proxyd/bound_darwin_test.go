package main

import (
	"testing"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/handoff"
)

// TestDescriptorBoundFigure pins the bound under the default caps on
// macOS to the figure S04-13-proxyd-start states, so a change to either
// shows up as a failing test.
func TestDescriptorBoundFigure(t *testing.T) {
	const want = 7110 // S04-13-proxyd-start, "Descriptor limit"
	if got := descriptorBound(handoff.DefaultCaps()); got != want {
		t.Errorf("descriptorBound(DefaultCaps()) = %d, want %d, the figure in S04-13", got, want)
	}
}
