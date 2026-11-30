package handoff

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdchan"
)

// BuildConfig is what a Build needs.
type BuildConfig struct {
	// Dial opens one TCP connection to the build guest's port 22 within
	// ctx, and returns it once it is established (stack.Stack.DialGuest).
	Dial func(ctx context.Context) (netd.StreamConn, netd.Flow, error)
	// Log takes the relay's log records. Nil is slog.Default.
	Log *slog.Logger
	// Events takes the records with a rule. Nil sends none: the build
	// VM's wb-netd has no event channel.
	Events netd.Events
	// StreamPair makes the connection's socketpair. Nil is
	// fdchan.StreamPair.
	StreamPair func() (ours, theirs *os.File, err error)
	// StreamHold bounds how long wb-netd keeps its copy of the end it
	// sent. Zero is StreamHoldTimeout.
	StreamHold time.Duration
}

// Build opens the build VM's one connection into its guest and relays
// it over a socketpair whose other end goes to wb-hostd
// (S07-18-build-network, "The connection"). The relay is a stream's
// (S07-05-stream-hand-off, "Streams"), with wb-hostd in wb-proxyd's
// place and no hand-off socket: wb-netd keeps its copy of the end it
// sent until wb-hostd's first byte or the hold deadline, a FIN from
// either side goes on to the other, and a reset or failed read resets
// the guest's connection.
type Build struct {
	dial       func(ctx context.Context) (netd.StreamConn, netd.Flow, error)
	rec        *netd.Recorder
	streamPair func() (ours, theirs *os.File, err error)
	hold       time.Duration
}

// NewBuild returns a Build, or an error when cfg has no Dial.
func NewBuild(cfg BuildConfig) (*Build, error) {
	if cfg.Dial == nil {
		return nil, errors.New("handoff: the build connection needs Dial")
	}
	log := cfg.Log
	if log == nil {
		log = slog.Default()
	}
	pair := cfg.StreamPair
	if pair == nil {
		pair = fdchan.StreamPair
	}
	hold := cfg.StreamHold
	if hold == 0 {
		hold = StreamHoldTimeout
	}
	return &Build{dial: cfg.Dial, rec: netd.NewRecorder(log, cfg.Events), streamPair: pair, hold: hold}, nil
}

// Recorder returns the Build's recorder, for its counts.
func (b *Build) Recorder() *netd.Recorder { return b.rec }

// ConnectBuild makes one try: it dials within ctx, makes the
// socketpair, and calls send with the end for wb-hostd. When send
// returns nil it starts the relay and returns nil. Any error before
// that closes the connection and both ends, and is returned, so the
// caller can try again or give up. The caller closes nothing.
func (b *Build) ConnectBuild(ctx context.Context, send func(theirs *os.File) error) error {
	conn, f, err := b.dial(ctx)
	if err != nil {
		return err
	}
	oursFile, theirs, err := b.streamPair()
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("handoff: the build connection's socketpair: %w", err)
	}
	ours, err := fileConn(oursFile)
	if err != nil {
		_ = theirs.Close()
		_ = conn.Close()
		return err
	}
	if err := send(theirs); err != nil {
		_ = theirs.Close()
		_ = ours.Close()
		_ = conn.Close()
		return err
	}
	st := &stream{flow: netd.NamedFlow{Flow: f}, rec: b.rec, guest: conn, ours: ours}
	st.theirs.Store(theirs)
	go func() {
		defer func() { _ = conn.Close() }()
		st.relay(nil, b.hold)
	}()
	return nil
}
