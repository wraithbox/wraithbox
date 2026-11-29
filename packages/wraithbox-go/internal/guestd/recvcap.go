package guestd

import (
	"context"
	"fmt"
	"log/slog"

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
// refusal. recvCodec then refuses any
// message over MaxRecvMsgSize before it decodes it, unless it is a
// SessionRequest, and refuses a SessionRequest over MaxRecvMsgSize after
// decoding it unless it holds a SessionStart. Each refusal fails the
// call and is logged with RuleRecvSize.
type recvCodec struct {
	encoding.CodecV2
	log *slog.Logger
}

func newRecvCodec(log *slog.Logger) *recvCodec {
	return &recvCodec{CodecV2: encoding.GetCodecV2(proto.Name), log: log}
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
	if err := c.CodecV2.Unmarshal(data, v); err != nil {
		return err
	}
	if isSession && size > MaxRecvMsgSize && req.GetStart() == nil {
		return c.refuse(v, size, MaxRecvMsgSize)
	}
	return nil
}

// recvCapLog logs the refusals of the server's own cap, which gRPC makes
// before recvCodec sees the message: a call that ends with
// ResourceExhausted. No handler of wb-guestd returns that code.
type recvCapLog struct {
	log *slog.Logger
}

// methodKey is the context key of a call's full method name.
type methodKey struct{}

func (l recvCapLog) TagRPC(ctx context.Context, info *stats.RPCTagInfo) context.Context {
	return context.WithValue(ctx, methodKey{}, info.FullMethodName)
}

func (l recvCapLog) HandleRPC(ctx context.Context, s stats.RPCStats) {
	end, ok := s.(*stats.End)
	if !ok || status.Code(end.Error) != codes.ResourceExhausted {
		return
	}
	method, _ := ctx.Value(methodKey{}).(string)
	l.log.LogAttrs(ctx, slog.LevelWarn, "host message refused",
		slog.String("rule", RuleRecvSize), slog.String("decision", "refuse"),
		slog.String("method", method), slog.Int("cap", SessionStartMaxRecvMsgSize),
		slog.String("error", end.Error.Error()))
}

func (recvCapLog) TagConn(ctx context.Context, _ *stats.ConnTagInfo) context.Context { return ctx }

func (recvCapLog) HandleConn(context.Context, stats.ConnStats) {}

func (c *recvCodec) refuse(v any, size, limit int) error {
	c.log.Warn("host message refused",
		slog.String("rule", RuleRecvSize), slog.String("decision", "refuse"),
		slog.String("message", fmt.Sprintf("%T", v)), slog.Int("size", size), slog.Int("cap", limit))
	return fmt.Errorf("%s: %T of %d bytes is over the cap of %d", RuleRecvSize, v, size, limit)
}
