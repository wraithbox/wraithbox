package record

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	downloadv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/download/v1"
)

// FormError is a record outside its form. Its rule is always
// RuleRecordForm.
type FormError struct {
	Reason string
}

func (e *FormError) Error() string {
	return string(RuleRecordForm) + ": " + e.Reason
}

func formError(format string, args ...any) *FormError {
	return &FormError{Reason: fmt.Sprintf(format, args...)}
}

// WriteFrame writes one record: its length as 4 bytes, big-endian, and
// then its bytes, in one write. A record longer than MaxRecord or empty
// is refused.
func WriteFrame(w io.Writer, rec []byte) error {
	if len(rec) == 0 || len(rec) > MaxRecord {
		return formError("a record of %d bytes, outside 1 to %d", len(rec), MaxRecord)
	}
	buf := make([]byte, 4+len(rec))
	binary.BigEndian.PutUint32(buf, uint32(len(rec))) //nolint:gosec // len(rec) is at most MaxRecord, checked above
	copy(buf[4:], rec)
	_, err := w.Write(buf)
	return err
}

// ReadFrame reads one record. It returns io.EOF only at end of file
// before the first byte of a record, a *FormError for a length of 0 or
// above MaxRecord, and io.ErrUnexpectedEOF for a record cut short.
func ReadFrame(r io.Reader) ([]byte, error) {
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(head[:])
	if n == 0 || n > MaxRecord {
		return nil, formError("a record length of %d, outside 1 to %d", n, MaxRecord)
	}
	rec := make([]byte, n)
	if _, err := io.ReadFull(r, rec); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, io.ErrUnexpectedEOF
		}
		return nil, err
	}
	return rec, nil
}

// DecodeRequest decodes a Request record, and refuses one with unknown
// fields or no kind. Its fields are checked by CheckRequest.
func DecodeRequest(rec []byte) (*downloadv1.Request, error) {
	var m downloadv1.Request
	if err := decode(rec, &m); err != nil {
		return nil, err
	}
	if m.GetKind() == nil {
		return nil, formError("a request with no kind")
	}
	return &m, nil
}

// DecodeResult decodes a Result record, and refuses one with unknown
// fields or no kind. Its fields are checked by Checker.
func DecodeResult(rec []byte) (*downloadv1.Result, error) {
	var m downloadv1.Result
	if err := decode(rec, &m); err != nil {
		return nil, err
	}
	if m.GetKind() == nil {
		return nil, formError("a result with no kind")
	}
	return &m, nil
}

func decode(rec []byte, m proto.Message) error {
	if len(rec) > MaxRecord {
		return formError("a record of %d bytes, above %d", len(rec), MaxRecord)
	}
	if err := proto.Unmarshal(rec, m); err != nil {
		return formError("not a record of wraithbox.download.v1: %v", err)
	}
	if hasUnknown(m.ProtoReflect()) {
		return formError("a record with a field this build doesn't know")
	}
	return nil
}

// hasUnknown reports whether m or a message in it holds a field this
// build doesn't know. The messages of wraithbox.download.v1 nest at
// most two deep, and hold no list or map.
func hasUnknown(m protoreflect.Message) bool {
	if len(m.GetUnknown()) > 0 {
		return true
	}
	found := false
	m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		if fd.Kind() == protoreflect.MessageKind && !fd.IsList() && !fd.IsMap() {
			found = hasUnknown(v.Message())
		}
		return !found
	})
	return found
}

// Marshal encodes a record, refusing one above MaxRecord.
func Marshal(m proto.Message) ([]byte, error) {
	rec, err := proto.Marshal(m)
	if err != nil {
		return nil, err
	}
	if len(rec) == 0 || len(rec) > MaxRecord {
		return nil, formError("a record of %d bytes, outside 1 to %d", len(rec), MaxRecord)
	}
	return rec, nil
}
