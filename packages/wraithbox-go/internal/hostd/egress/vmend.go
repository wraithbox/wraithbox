package egress

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"
)

// checkUnexpectedEnd: a HandoffSocketEnded that matches no end wb-hostd
// sent (S07-21-vm-end, "The end exchange").
const checkUnexpectedEnd = "unexpected-end"

// endKey names one end sent to wb-proxyd. A socket end and a stop end
// for the same number have their own keys (S07-21-vm-end, "The end
// exchange").
type endKey struct {
	vm     string
	gen    uint64
	number uint64
	stop   bool
}

// endWait is the wait for one end's answer. done closes when it comes,
// and seq holds its sequence.
type endWait struct {
	done chan struct{}
	seq  uint64
}

// endSocket sends wb-proxyd a socket end for sk, which the caller moved
// from a state that wasn't final, and waits for its answer in a
// goroutine of its own. A missing answer ends wb-proxyd.
func (p *Proxyd) endSocket(sk *socket) {
	k := endKey{vm: sk.vm, gen: sk.gen, number: sk.number}
	w, err := p.sendEnd(k)
	if err != nil {
		return
	}
	go func() { _, _ = p.finishEnd(k, w) }()
}

// End sends wb-proxyd the stop end of vm's generation gen and waits for
// its answer (S07-21-vm-end, "The end exchange"). It names the highest
// number offered for the generation, whose socket becomes ended, and
// returns the answer's
// sequence: that of wb-proxyd's last queued event record that names the
// VM and generation, or 0.
//
// The caller calls it once per generation, when the VM stops, is saved,
// or its start is refused, and before it stops the VM's wb-netd. A second
// call for the generation is refused. When this wb-proxyd was given none
// of the kept sockets of the generation, End sends nothing and returns 0:
// it holds nothing of the VM to close (S07-21-vm-end, "When `wb-proxyd`
// exits"). The generation is stopped either way.
// A missing answer ends wb-proxyd.
func (p *Proxyd) End(ctx context.Context, vm string, gen uint64) (uint64, error) {
	number, err := p.cfg.State.stopEnd(p, vm, gen)
	if errors.Is(err, errNoSocket) {
		p.log.LogAttrs(context.Background(), slog.LevelInfo, "stop end not sent",
			slog.String("rule", RuleNoStopEnd), slog.String("decision", "skip-end"),
			slog.String("vm", vm), slog.Uint64("generation", gen),
			slog.String("reason", "wb-proxyd holds no socket of the generation"))
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	k := endKey{vm: vm, gen: gen, number: number, stop: true}
	w, err := p.sendEnd(k)
	if err != nil {
		return 0, err
	}
	return p.waitEnd(ctx, k, w)
}

// sendEnd registers the wait for k's answer, so the answer can't come
// first, and sends the end. A failed send ends wb-proxyd.
func (p *Proxyd) sendEnd(k endKey) (*endWait, error) {
	w := &endWait{done: make(chan struct{})}
	p.mu.Lock()
	_, dup := p.ends[k]
	if !dup {
		p.ends[k] = w
	}
	p.mu.Unlock()
	if dup {
		return nil, fmt.Errorf("egress: an end of %s socket %d waits", k.vm, k.number)
	}
	m := &egressv1.HostdToProxyd{Kind: &egressv1.HostdToProxyd_HandoffSocketEnd{HandoffSocketEnd: &egressv1.HandoffSocketEnd{
		Vm: k.vm, Generation: k.gen, Number: k.number, Stop: k.stop,
	}}}
	if err := p.transmit(m, nil); err != nil {
		p.dropEnd(k, w)
		return nil, fmt.Errorf("egress: end of %s socket %d: %w", k.vm, k.number, err)
	}
	return w, nil
}

// endResult is the outcome of one end's wait.
type endResult struct {
	seq uint64
	err error
}

// waitEnd waits for the answer to k, as finishEnd does, or for ctx. A
// cancel only gives up the caller's wait: the wait for the answer stays
// and runs to its deadline, so a late answer is still taken and a
// missing one still ends wb-proxyd (S07-21-vm-end, "The end exchange").
func (p *Proxyd) waitEnd(ctx context.Context, k endKey, w *endWait) (uint64, error) {
	res := make(chan endResult, 1)
	go func() {
		seq, err := p.finishEnd(k, w)
		res <- endResult{seq: seq, err: err}
	}()
	select {
	case r := <-res:
		return r.seq, r.err
	case <-ctx.Done():
		return 0, ctx.Err()
	}
}

// finishEnd waits for the answer to k within the ack timeout. A missing
// answer ends wb-proxyd with RuleEndTimeout (S07-21-vm-end), so every VM
// it serves stops.
func (p *Proxyd) finishEnd(k endKey, w *endWait) (uint64, error) {
	timer := time.NewTimer(p.cfg.AckTimeout)
	defer timer.Stop()
	select {
	case <-w.done:
		return w.seq, nil
	case <-timer.C:
		if !p.dropEnd(k, w) {
			return w.seq, nil
		}
		return 0, p.endProxyd(RuleEndTimeout, checkAckTimeout,
			fmt.Errorf("no HandoffSocketEnded for %s socket %d within %v", k.vm, k.number, p.cfg.AckTimeout))
	case <-p.done:
		p.dropEnd(k, w)
		return 0, errors.New("egress: wb-proxyd's control channel ended")
	}
}

// dropEnd drops the wait w for k and reports whether it still waited.
// An answer that comes after is refused.
func (p *Proxyd) dropEnd(k endKey, w *endWait) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ends[k] != w {
		return false
	}
	delete(p.ends, k)
	return true
}

// ended matches a HandoffSocketEnded to the end it answers. One that
// matches none is refused, and ends wb-proxyd (S07-21-vm-end, "The end
// exchange").
func (p *Proxyd) ended(m *egressv1.HandoffSocketEnded) error {
	k := endKey{vm: m.GetVm(), gen: m.GetGeneration(), number: m.GetNumber(), stop: m.GetStop()}
	p.mu.Lock()
	w, ok := p.ends[k]
	if ok {
		delete(p.ends, k)
		w.seq = m.GetSequence()
		close(w.done)
	}
	p.mu.Unlock()
	if !ok {
		return p.endProxyd(RuleControlRefused, checkUnexpectedEnd,
			fmt.Errorf("a HandoffSocketEnded for %s generation %d socket %d that wb-hostd didn't send",
				k.vm, k.gen, k.number))
	}
	p.log.LogAttrs(context.Background(), slog.LevelInfo, "hand-off socket end answered",
		slog.String("vm", k.vm), slog.Uint64("generation", k.gen), slog.Uint64("number", k.number),
		slog.Bool("stop", k.stop), slog.Uint64("sequence", m.GetSequence()))
	return nil
}
