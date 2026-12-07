package guestd_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/mem"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"

	guestv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/guest/v1"
	terminalv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/terminal/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guestd"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guestlink"
)

// TestRecvCaps: wb-guestd takes at most 64 KiB in one message, except a
// session's start, which it takes up to wb-hostd's send cap.
func TestRecvCaps(t *testing.T) {
	if guestd.MaxRecvMsgSize != 64<<10 {
		t.Fatalf("MaxRecvMsgSize = %d, want 64 KiB", guestd.MaxRecvMsgSize)
	}
	if guestd.SessionStartMaxRecvMsgSize != guestlink.SessionMaxSendMsgSize {
		t.Fatalf("SessionStartMaxRecvMsgSize = %d, want wb-hostd's send cap %d",
			guestd.SessionStartMaxRecvMsgSize, guestlink.SessionMaxSendMsgSize)
	}
}

// logBuffer is a log sink the server's goroutines write to.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// refusalLogged reports whether log gets a refusal with RuleRecvSize
// within 5 seconds. gRPC may send the call's status before the stats
// handler logs its end.
func refusalLogged(log *logBuffer) bool {
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		for line := range strings.SplitSeq(log.String(), "\n") {
			if strings.Contains(line, `"rule":"`+guestd.RuleRecvSize+`"`) && strings.Contains(line, `"decision":"refuse"`) {
				return true
			}
		}
	}
	return false
}

// dial serves srv on an in-process listener and returns a client of it
// with no send cap of its own, so only the server's caps apply.
func dial(t *testing.T, srv *grpc.Server) guestv1.GuestServiceClient {
	t.Helper()
	ln := bufconn.Listen(4 << 20)
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(srv.Stop)
	conn, err := grpc.NewClient("passthrough:///guest",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return ln.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return guestv1.NewGuestServiceClient(conn)
}

// fit returns build(n) for the largest n at which it is at most size
// bytes on the wire, and fails t unless that is exactly size bytes.
func fit[M proto.Message](t *testing.T, size int, build func(n int) M) M {
	t.Helper()
	n := size - proto.Size(build(0))
	for n > 0 && proto.Size(build(n)) > size {
		n--
	}
	m := build(n)
	if got := proto.Size(m); got != size {
		t.Fatalf("message is %d bytes, want %d", got, size)
	}
	return m
}

// padded returns a HelloRequest of size bytes on the wire, made of one
// unknown field.
func padded(t *testing.T, size int) *guestv1.HelloRequest {
	t.Helper()
	return fit(t, size, func(n int) *guestv1.HelloRequest {
		field := protowire.AppendTag(nil, 99, protowire.BytesType)
		req := &guestv1.HelloRequest{}
		req.ProtoReflect().SetUnknown(protowire.AppendBytes(field, make([]byte, n)))
		return req
	})
}

// TestUnaryRecvCap: a unary call takes a request of 64 KiB and refuses
// one byte more, or one of a session start's size, and logs the refusal.
func TestUnaryRecvCap(t *testing.T) {
	cases := []struct {
		name string
		size int
		ok   bool
	}{
		{"at the cap", guestd.MaxRecvMsgSize, true},
		{"one byte over", guestd.MaxRecvMsgSize + 1, false},
		{"a session start's size", guestd.SessionStartMaxRecvMsgSize, false},
		{"over the server's cap", guestd.SessionStartMaxRecvMsgSize + 1, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			log := &logBuffer{}
			client := dial(t, guestd.NewServer("1.2.3", slog.New(slog.NewJSONHandler(log, nil))))
			_, err := client.Hello(t.Context(), padded(t, tc.size))
			if tc.ok {
				if err != nil {
					t.Fatalf("Hello: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("Hello took a request over the cap")
			}
			if !refusalLogged(log) {
				t.Fatalf("no refusal with rule %s in the log:\n%s", guestd.RuleRecvSize, log)
			}
		})
	}
}

// sessionGuest reads every request of a Session stream and answers with
// nothing, so a test sees what the server's caps let through.
type sessionGuest struct {
	guestv1.UnimplementedGuestServiceServer
	got chan int
}

func (g sessionGuest) Session(stream guestv1.GuestService_SessionServer) error {
	for {
		req, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		g.got <- len(req.GetStart().GetArgs())
	}
}

// startOf returns a SessionRequest whose start holds args of 1 MiB in
// all and extra bytes of agent name.
func startOf(extra int) *guestv1.SessionRequest {
	args := make([][]byte, 16)
	for i := range args {
		args[i] = bytes.Repeat([]byte("a"), 64<<10)
	}
	return &guestv1.SessionRequest{Msg: &guestv1.SessionRequest_Start{Start: &guestv1.SessionStart{
		SessionId: "s1", User: "wb-p1", Agent: "claude" + strings.Repeat("x", extra), Args: args,
	}}}
}

// frameOf returns a SessionRequest that holds an input frame of n bytes.
func frameOf(n int) *guestv1.SessionRequest {
	return &guestv1.SessionRequest{Msg: &guestv1.SessionRequest_Frame{Frame: &terminalv1.ClientFrame{
		Frame: &terminalv1.ClientFrame_Input{Input: make([]byte, n)},
	}}}
}

// frameThenStart returns a SessionRequest that holds an input frame of
// n bytes and then an empty start, in that order on the wire. The later
// member of the oneof wins, so it decodes as a start.
func frameThenStart(t *testing.T, n int) *guestv1.SessionRequest {
	t.Helper()
	frame, err := proto.Marshal(frameOf(n))
	if err != nil {
		t.Fatal(err)
	}
	start := protowire.AppendTag(nil, 1, protowire.BytesType)
	start = protowire.AppendBytes(start, nil)
	req := &guestv1.SessionRequest{}
	req.ProtoReflect().SetUnknown(append(frame, start...))
	return req
}

// startWithUnknown returns a SessionRequest that holds an empty start
// and an unknown field of n bytes.
func startWithUnknown(n int) *guestv1.SessionRequest {
	req := &guestv1.SessionRequest{Msg: &guestv1.SessionRequest_Start{Start: &guestv1.SessionStart{}}}
	field := protowire.AppendTag(nil, 99, protowire.BytesType)
	req.ProtoReflect().SetUnknown(protowire.AppendBytes(field, make([]byte, n)))
	return req
}

// TestSessionRecvCap: a Session stream takes a start of 1 MiB of
// arguments, and refuses a start over wb-hostd's send cap and any other
// request over 64 KiB, and logs the refusal.
func TestSessionRecvCap(t *testing.T) {
	cases := []struct {
		name string
		req  *guestv1.SessionRequest
		ok   bool
	}{
		{"start of 1 MiB of arguments", startOf(0), true},
		{"start at the cap", fit(t, guestd.SessionStartMaxRecvMsgSize, startOf), true},
		{"start one byte over the cap", fit(t, guestd.SessionStartMaxRecvMsgSize+1, startOf), false},
		{"frame within 64 KiB", frameOf(32 << 10), true},
		{"frame over 64 KiB", frameOf(guestd.MaxRecvMsgSize), false},
		// The codec judges the decoded message (I713 refuses a late start).
		{"1 MiB frame, then an empty start", frameThenStart(t, 1<<20), true},
		{"empty start with 1 MiB of unknown field", startWithUnknown(1 << 20), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			log := &logBuffer{}
			err := sendOne(t, tc.req, log)
			if tc.ok {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil {
				t.Fatal("the server read a request over the cap")
			}
			if !refusalLogged(log) {
				t.Fatalf("no refusal with rule %s in the log:\n%s", guestd.RuleRecvSize, log)
			}
		})
	}
}

// sendOne sends req on a Session stream to a server with wb-guestd's
// receive caps, and returns nil when the server read it whole and ended
// the stream, or the stream's error.
func sendOne(t *testing.T, req *guestv1.SessionRequest, log *logBuffer) error {
	t.Helper()
	got := make(chan int, 1)
	client := dial(t, guestd.NewServerFor(sessionGuest{got: got}, slog.New(slog.NewJSONHandler(log, nil))))
	stream, err := client.Session(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := stream.Send(req); err != nil {
		t.Fatalf("Send: %v", err)
	}
	_ = stream.CloseSend()
	if _, err := stream.Recv(); !errors.Is(err, io.EOF) {
		return fmt.Errorf("recv: %w", err)
	}
	if n, want := <-got, len(req.GetStart().GetArgs()); n != want {
		t.Fatalf("server read %d arguments, want %d", n, want)
	}
	return nil
}

// shellGuest ends a Shell stream with nil after a failed receive, as
// wb-guestd's own Shell does, and hands the receive's error to failed.
type shellGuest struct {
	guestv1.UnimplementedGuestServiceServer
	failed chan error
}

func (g shellGuest) Shell(stream guestv1.GuestService_ShellServer) error {
	var err error
	for err == nil {
		_, err = stream.Recv()
	}
	g.failed <- err
	return nil
}

// TestStreamRecvCapLogged: a message over the server's own cap on a
// stream is logged with RuleRecvSize, even when the handler then ends
// the call with nil.
func TestStreamRecvCapLogged(t *testing.T) {
	log := &logBuffer{}
	failed := make(chan error, 1)
	client := dial(t, guestd.NewServerFor(shellGuest{failed: failed}, slog.New(slog.NewJSONHandler(log, nil))))
	stream, err := client.Shell(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	req := &guestv1.ShellRequest{}
	field := protowire.AppendTag(nil, 99, protowire.BytesType)
	req.ProtoReflect().SetUnknown(protowire.AppendBytes(field, make([]byte, guestd.SessionStartMaxRecvMsgSize)))
	if err := stream.Send(req); err != nil {
		t.Fatalf("Send: %v", err)
	}
	_ = stream.CloseSend()
	_, _ = stream.Recv()
	if err := <-failed; status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("the server's receive = %v, want ResourceExhausted", err)
	}
	if !refusalLogged(log) {
		t.Fatalf("no refusal with rule %s in the log:\n%s", guestd.RuleRecvSize, log)
	}
}

// TestRecvCodecLargeOneAtATime: the codec decodes one message over
// MaxRecvMsgSize at a time, so a second large start waits for the slot,
// and a small message doesn't.
func TestRecvCodecLargeOneAtATime(t *testing.T) {
	codec := guestd.NewRecvCodec(slog.New(slog.DiscardHandler))
	wire := func(m proto.Message) mem.BufferSlice {
		b, err := proto.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		return mem.BufferSlice{mem.SliceBuffer(b)}
	}
	large, small := wire(startOf(0)), wire(frameOf(1024))
	release := codec.HoldLargeSlot()
	decoded := make(chan error, 1)
	go func() { decoded <- codec.Unmarshal(large, &guestv1.SessionRequest{}) }()
	if err := codec.Unmarshal(small, &guestv1.SessionRequest{}); err != nil {
		t.Fatalf("small message while the slot is held: %v", err)
	}
	select {
	case err := <-decoded:
		t.Fatalf("large start decoded while the slot is held: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	release()
	select {
	case err := <-decoded:
		if err != nil {
			t.Fatalf("large start: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("large start not decoded after the slot was released")
	}
}
