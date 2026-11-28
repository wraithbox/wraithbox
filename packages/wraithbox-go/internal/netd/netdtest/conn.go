package netdtest

import (
	"io"
	"sync"
	"syscall"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostversion"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdchan"
)

// Conn is a fake accounting channel or hand-off socket that runs on
// every OS, unlike fdchan. Its peer sends the version record of Own and
// then nothing: Recv returns that record once, then waits until Close
// and returns end of file. Send keeps nothing, runs the function
// DuringSend set, and succeeds. It ignores read deadlines.
type Conn struct {
	mu     sync.Mutex
	read   bool   // the version record was read
	during func() // runs inside each Send
	closed chan struct{}
	once   sync.Once
}

// NewConn returns a Conn.
func NewConn() *Conn { return &Conn{closed: make(chan struct{})} }

// DuringSend makes each later Send run f. A test moves its clock in f,
// so the send returns late without waiting for a timer.
func (c *Conn) DuringSend(f func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.during = f
}

func (c *Conn) Send([]byte, syscall.Conn) error {
	c.mu.Lock()
	f := c.during
	c.mu.Unlock()
	if f != nil {
		f()
	}
	return nil
}

func (c *Conn) Recv() (*fdchan.Message, error) {
	c.mu.Lock()
	first := !c.read
	c.read = true
	c.mu.Unlock()
	if first {
		return &fdchan.Message{Record: hostversion.Record(Own)}, nil
	}
	<-c.closed
	return nil, io.EOF
}

func (c *Conn) TryRecv() (*fdchan.Message, error) { return nil, fdchan.ErrNoMessage }

func (c *Conn) SetReadDeadline(time.Time) error { return nil }

func (c *Conn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return nil
}
