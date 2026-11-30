package netdproc

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/vm"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdchan"
)

// TestStrayBuildSocketRefused: a session VM's wb-netd that sends a
// BuildSocket with a descriptor, which answers no BuildConnect, is
// refused with build-not-asked and ended, and wb-hostd closes the
// descriptor without taking it (S07-18-build-network,
// SEC08-proj-isolation).
func TestStrayBuildSocketRefused(t *testing.T) {
	rec, err := egressmsg.Marshal(&egressv1.NetdToHostd{Kind: &egressv1.NetdToHostd_BuildSocket{
		BuildSocket: &egressv1.BuildSocket{Vm: egressmsg.BuildVM, Generation: 1},
	}})
	if err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()
	var log bytes.Buffer
	p := &proc{log: slog.New(slog.NewJSONHandler(&log, nil)), slot: vm.SlotWork}
	if p.controlRecord(&fdchan.Message{Record: rec, File: r}) {
		t.Fatalf("a stray BuildSocket was taken\n%s", log.String())
	}
	if err := r.Close(); !errors.Is(err, os.ErrClosed) {
		t.Errorf("the BuildSocket's descriptor is still open: Close = %v", err)
	}
	want := `"rule":"control-message-refused","decision":"end-sender","check":"build-not-asked"`
	if !strings.Contains(log.String(), want) {
		t.Errorf("no log line with %s\n%s", want, log.String())
	}
}
