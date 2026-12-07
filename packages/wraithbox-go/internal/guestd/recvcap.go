package guestd

import (
	"context"
	"fmt"
	"log/slog"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/encoding"
	"google.golang.org/grpc/encoding/proto"
	"google.golang.org/grpc/mem"
	"google.golang.org/grpc/stats"
	"google.golang.org/grpc/status"

	guestv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/guest/v1"
)

// The receive caps of wb-guestd (S04-08-records-and-bounds, "Host work
// the guest can cause", row "RPCs from `wb-guestd`";
// SEC13-bounded-resources).
const (
	// MaxRecvMsgSize is the largest message wb-guestd takes from the
	// host, except for a session's start. The host sends nothing else
	// large.
	MaxRecvMsgSize = 64 << 10
	// SessionStartMaxRecvMsgSize is the largest SessionRequest that
	// holds a SessionStart: the 1 MiB of arguments wb-hostd takes and
	// 64 KiB for its other fields. It equals wb-hostd's send cap,
	// guestlink.SessionMaxSendMsgSize, so a start wb-hostd sends is a
	// start wb-guestd takes.
	SessionStartMaxRecvMsgSize = 1<<20 + 64<<10
)

// RuleRecvSize is the rule of a message from the host over its cap.
const RuleRecvSize = "guestd-recv-size"

// recvCodec is the proto codec of wb-guestd's server, with a receive cap
// per message. The server's own cap, SessionStartMaxRecvMsgSize, refuses
// a larger message before gRPC reads it, and recvCapLog logs that
// refusal. recvCodec then refuses any message over MaxRecvMsgSize
// before it decodes it, unless it is a SessionRequest, and refuses a
// SessionRequest over MaxRecvMsgSize after decoding it unless it holds a
// SessionStart. Each refusal fails the receive and is logged with
// RuleRecvSize.
//
// The codec keeps no state per stream, so it takes a large start as any
// message of a Session stream. It judges the decoded message: when a
// message sets more than one member of the oneof, the last one wins, so
// a 1 MiB input frame followed by an empty start is taken as a start,
// and so is an empty start with 1 MiB of unknown fields. The Session
// handler ends the stream at a start anywhere but in the first message
// (RuleSessionOrder).
//
// A start of SessionStartMaxRecvMsgSize made of empty entries decodes to
// tens of MiB before the Session handler can count its entries. So
// recvCodec decodes one message over MaxRecvMsgSize at a time, and the
// others wait for the slot (SEC13-bounded-resources).
type recvCodec struct {
	encoding.CodecV2
	log *slog.Logger
	// large is the slot of the one message over MaxRecvMsgSize being
	// decoded.
	large chan struct{}
}

func newRecvCodec(log *slog.Logger) *recvCodec {
	return &recvCodec{CodecV2: encoding.GetCodecV2(proto.Name), log: log, large: make(chan struct{}, 1)}
}

// Unmarshal checks data's size against the cap of v's type, and decodes
// data into v.
func (c *recvCodec) Unmarshal(data mem.BufferSlice, v any) error {
	size := data.Len()
	req, isSession := v.(*guestv1.SessionRequest)
	limit := MaxRecvMsgSize
	if isSession {
		limit = SessionStartMaxRecvMsgSize
	}
	if size > limit {
		return c.refuse(v, size, limit)
	}
	if size > MaxRecvMsgSize {
		c.large <- struct{}{}
		defer func() { <-c.large }()
	}
	if err := c.CodecV2.Unmarshal(data, v); err != nil {
		return err
	}
	if isSession && size > MaxRecvMsgSize && req.GetStart() == nil {
		return c.refuse(v, size, MaxRecvMsgSize)
	}
	return nil
}

// recvCapLog logs the refusals of the server's own cap, which gRPC makes
// before recvCodec sees the message: a receive that fails with
// ResourceExhausted. No handler of wb-guestd returns that code. A
// stream's refusal is logged where RecvMsg returns it (logStream),
// because a stream handler may end the call with nil after a failed
// receive, as Shell does. A unary call's refusal ends the call before
// any handler or interceptor runs, so the stats handler logs it at the
// call's end, for unary calls only.
type recvCapLog struct {
	log *slog.Logger
}

// rpcKey is the context key of a call's rpcTag.
type rpcKey struct{}

// rpcTag is what the stats handler knows of one call. Begin and End of
// a call come on the same goroutine, one after the other.
type rpcTag struct {
	method string
	stream bool
}

func (l recvCapLog) TagRPC(ctx context.Context, info *stats.RPCTagInfo) context.Context {
	return context.WithValue(ctx, rpcKey{}, &rpcTag{method: info.FullMethodName})
}

func (l recvCapLog) HandleRPC(ctx context.Context, s stats.RPCStats) {
	tag, ok := ctx.Value(rpcKey{}).(*rpcTag)
	if !ok {
		return
	}
	switch s := s.(type) {
	case *stats.Begin:
		tag.stream = s.IsClientStream || s.IsServerStream
	case *stats.End:
		if !tag.stream && status.Code(s.Error) == codes.ResourceExhausted {
			l.refused(ctx, tag.method, s.Error)
		}
	}
}

func (recvCapLog) TagConn(ctx context.Context, _ *stats.ConnTagInfo) context.Context { return ctx }

func (recvCapLog) HandleConn(context.Context, stats.ConnStats) {}

// logStream is the stream interceptor that logs a refusal of the
// server's cap on any stream (cappedStream).
func (l recvCapLog) logStream(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
	return handler(srv, &cappedStream{ServerStream: ss, log: l, method: info.FullMethod})
}

// cappedStream logs a receive that fails with ResourceExhausted.
type cappedStream struct {
	grpc.ServerStream
	log    recvCapLog
	method string
}

func (s *cappedStream) RecvMsg(m any) error {
	err := s.ServerStream.RecvMsg(m)
	if status.Code(err) == codes.ResourceExhausted {
		s.log.refused(s.Context(), s.method, err)
	}
	return err
}

func (l recvCapLog) refused(ctx context.Context, method string, err error) {
	l.log.LogAttrs(ctx, slog.LevelWarn, "host message refused",
		slog.String("rule", RuleRecvSize), slog.String("decision", "refuse"),
		slog.String("method", method), slog.Int("cap", SessionStartMaxRecvMsgSize),
		slog.String("error", err.Error()))
}

func (c *recvCodec) refuse(v any, size, limit int) error {
	c.log.Warn("host message refused",
		slog.String("rule", RuleRecvSize), slog.String("decision", "refuse"),
		slog.String("message", fmt.Sprintf("%T", v)), slog.Int("size", size), slog.Int("cap", limit))
	return fmt.Errorf("%s: %T of %d bytes is over the cap of %d", RuleRecvSize, v, size, limit)
}
