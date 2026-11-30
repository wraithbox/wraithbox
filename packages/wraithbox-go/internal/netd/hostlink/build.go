package hostlink

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"time"

	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd"
)

// The limits of the build connection (S07-18-build-network, "The
// connection").
const (
	// BuildRetryWait is the wait between two tries.
	BuildRetryWait = time.Second
	// BuildConnectDeadline bounds all tries, from the BuildConnect.
	// When it passes first, wb-netd logs build-connect-timeout and sends
	// BuildConnectFailed.
	BuildConnectDeadline = 3 * time.Minute
	// BuildTryTimeout bounds one try, so a guest whose network isn't up
	// yet, and drops the SYN, gets another try within the deadline.
	// gVisor sends the SYN three times in it.
	BuildTryTimeout = 5 * time.Second
)

// The checks of a refused BuildConnect, in the order Control makes
// them ("The connection").
const (
	checkBuildMode       = "mode"
	checkBuildVM         = "vm"
	checkBuildGeneration = "generation"
	checkBuildRunning    = "running"
	checkBuildHanded     = "handed"
)

// BuildConnector opens the build connection: handoff.Build.
// ConnectBuild makes one try within ctx and calls send with the end for
// wb-hostd once the connection is established. It returns nil once send
// did and the relay runs, and otherwise closes what it opened.
type BuildConnector interface {
	ConnectBuild(ctx context.Context, send func(theirs *os.File) error) error
}

// buildConnect takes a BuildConnect. It refuses one, records
// build-connect-refused with the check that failed, and answers with a
// BuildConnectFailed, when the mode isn't build, the VM or generation
// isn't wb-netd's own, a connect runs, or a socket was handed already
// (S07-18-build-network, "The connection"). A session VM's wb-netd
// refuses every one, so it opens no connection into its guest
// (SEC08-proj-isolation). Otherwise it starts the tries and returns.
// Only a BuildConnectFailed that can't be sent ends the channel.
func (c *Control) buildConnect(ctx context.Context, m *egressv1.BuildConnect) error {
	attrs := []slog.Attr{slog.String("vm", m.GetVm()), slog.Uint64("generation", m.GetGeneration())}
	if check, err := c.claimBuild(m); err != nil {
		c.rec.Record(netd.Refuse, netd.RuleBuildConnectRefused,
			append(attrs, slog.String("check", check), slog.String("error", err.Error()))...)
		return c.sendBuildFailed(m, egressmsg.RuleBuildConnectRefused)
	}
	c.tries.Go(func() { c.connectBuild(ctx, m, attrs) })
	return nil
}

// claimBuild checks a BuildConnect and marks a connect as running. It
// returns the check that failed.
func (c *Control) claimBuild(m *egressv1.BuildConnect) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case !c.kept.Build:
		return checkBuildMode, errors.New("wb-netd isn't in build mode")
	case m.GetVm() != c.kept.VM:
		return checkBuildVM, fmt.Errorf("another VM than %s", c.kept.VM)
	case m.GetGeneration() != c.kept.Generation:
		return checkBuildGeneration, fmt.Errorf("another generation than %d", c.kept.Generation)
	case c.connecting:
		return checkBuildRunning, errors.New("a connect is running")
	case c.handed:
		return checkBuildHanded, errors.New("wb-netd handed its socket already")
	}
	c.connecting = true
	return "", nil
}

// connectBuild tries until a connection is established and its socket
// sent, the deadline passes, or ctx ends, waiting BuildRetryWait after
// each failed try. A socket that can't be sent ends the channel. At the
// deadline it records build-connect-timeout and sends a
// BuildConnectFailed.
func (c *Control) connectBuild(ctx context.Context, m *egressv1.BuildConnect, attrs []slog.Attr) {
	deadline, cancel := context.WithTimeout(ctx, c.cfg.BuildConnectDeadline)
	defer cancel()
	for try := 1; ; try++ {
		sent, err := c.tryBuild(deadline, m, slices.Concat(attrs, []slog.Attr{slog.Int("tries", try)}))
		switch {
		case err == nil:
			c.endBuild(true)
			return
		case sent != nil:
			c.endBuild(false)
			_ = c.fail("send-build-socket", sent)
			return
		}
		c.cfg.Log.LogAttrs(context.Background(), slog.LevelDebug, "netd build connect try failed",
			append(attrs, slog.Int("try", try), slog.String("error", err.Error()))...)
		if !wait(deadline, c.cfg.BuildRetryWait) {
			c.endBuild(false)
			c.buildTimedOut(ctx, m, attrs, try, err)
			return
		}
	}
}

// tryBuild makes one try within BuildTryTimeout. It returns the try's
// error, and the send's error when the try failed at the send. Once the
// connection is established, it records build-connect before the
// socket goes to wb-hostd (S07-18-build-network, "The connection", step
// 3), so a socket handed into the guest always has its record.
func (c *Control) tryBuild(ctx context.Context, m *egressv1.BuildConnect, attrs []slog.Attr) (sendErr, err error) {
	try, cancel := context.WithTimeout(ctx, c.cfg.BuildTryTimeout)
	defer cancel()
	err = c.cfg.Build.ConnectBuild(try, func(theirs *os.File) error {
		c.rec.Note(netd.RuleBuildConnect, append(attrs, slog.String("decision", "hand-socket"),
			slog.String("leased", c.kept.Link.Leased.String()))...)
		rec, mErr := egressmsg.Marshal(&egressv1.NetdToHostd{Kind: &egressv1.NetdToHostd_BuildSocket{
			BuildSocket: &egressv1.BuildSocket{Vm: m.GetVm(), Generation: m.GetGeneration()},
		}})
		if mErr == nil {
			mErr = c.send(rec, theirs)
		}
		sendErr = mErr
		return mErr
	})
	return sendErr, err
}

// buildTimedOut ends the tries once ctx, the deadline's parent, is
// still live: the deadline passed, so it records build-connect-timeout
// and sends BuildConnectFailed. When ctx ended, Serve stopped, and it
// only logs the stop.
func (c *Control) buildTimedOut(ctx context.Context, m *egressv1.BuildConnect, attrs []slog.Attr, tries int, last error) {
	attrs = append(attrs, slog.Int("tries", tries), slog.String("error", last.Error()))
	if ctx.Err() != nil {
		c.cfg.Log.LogAttrs(context.Background(), slog.LevelInfo, "netd build connect stopped",
			append(attrs, slog.String("decision", "stop"))...)
		return
	}
	c.rec.Note(netd.RuleBuildConnectTimeout, append(attrs, slog.String("decision", "fail"),
		slog.Duration("deadline", c.cfg.BuildConnectDeadline))...)
	_ = c.sendBuildFailed(m, egressmsg.RuleBuildConnectTimeout)
}

// endBuild marks the connect as no longer running, and whether it
// handed the socket.
func (c *Control) endBuild(handed bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.connecting = false
	c.handed = c.handed || handed
}

// sendBuildFailed answers a BuildConnect with a BuildConnectFailed with
// rule. One that can't be sent ends the channel.
func (c *Control) sendBuildFailed(m *egressv1.BuildConnect, rule string) error {
	rec, err := egressmsg.Marshal(&egressv1.NetdToHostd{Kind: &egressv1.NetdToHostd_BuildConnectFailed{
		BuildConnectFailed: &egressv1.BuildConnectFailed{Vm: m.GetVm(), Generation: m.GetGeneration(), Rule: rule},
	}})
	if err == nil {
		err = c.send(rec, nil)
	}
	if err != nil {
		return c.fail("send-build-connect-failed", err)
	}
	return nil
}

// refuseInBuild refuses a message that build mode doesn't take, a
// hand-off socket, a policy change or an active period start, and
// records build-mode-refused with its kind as the check
// (S07-18-build-network, "Build mode"). The caller closes its
// descriptor, and the channel goes on.
func (c *Control) refuseInBuild(msg *egressv1.HostdToNetd) {
	check := "message"
	switch msg.GetKind().(type) {
	case *egressv1.HostdToNetd_HandoffSocket:
		check = "handoff-socket"
	case *egressv1.HostdToNetd_PolicyChange:
		check = "policy-change"
	case *egressv1.HostdToNetd_ActivePeriodStart:
		check = "active-period-start"
	}
	c.rec.Record(netd.Refuse, netd.RuleBuildModeRefused, slog.String("vm", c.kept.VM),
		slog.String("check", check), slog.String("error", "build mode takes no "+check))
}

// wait waits d, and reports false when ctx ended first.
func wait(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
