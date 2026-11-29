package download

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/download/record"
)

// copyBuffer is the size of each read of a body.
const copyBuffer = 256 << 10

// head sends a HEAD for the image's size (S17-04-restore-and-release,
// "The entry", step 4). It wants a 200 with a Content-Length in the
// size's form.
func (f *Fetcher) head(ctx context.Context, u *url.URL) (int64, *Failure) {
	var size int64
	fl := f.fetch(ctx, request{method: http.MethodHead, url: u, deadline: f.limits.short}, func(x *exchange) *Failure {
		if x.resp.StatusCode != http.StatusOK {
			return fail(record.RuleStatusRefused, "status %d to the HEAD, not 200", x.resp.StatusCode)
		}
		n := x.resp.ContentLength
		if n < 1 || n > record.MaxImageSize {
			return fail(record.RuleSizeInvalid, "a Content-Length of %d, outside 1 to %d", n, record.MaxImageSize)
		}
		size = n
		return nil
	})
	return size, fl
}

// getBytes fetches a body of at most limit bytes into memory, as for
// the catalog.
func (f *Fetcher) getBytes(ctx context.Context, u *url.URL, limit int64) ([]byte, *Failure) {
	var buf memWriter
	fl := f.getFile(ctx, u, limit, f.limits.short, &buf)
	return buf.b, fl
}

// getFile fetches a body of at most limit bytes into dst from offset 0,
// as for the channel file and a release's files
// (S17-04-restore-and-release, "A Claude Code release"). It wants a 200.
// A larger body, by its Content-Length or its bytes, fails with
// download-too-large, and nothing past limit is written.
func (f *Fetcher) getFile(ctx context.Context, u *url.URL, limit int64, deadline time.Duration, dst io.WriterAt) *Failure {
	return f.fetch(ctx, request{method: http.MethodGet, url: u, deadline: deadline}, func(x *exchange) *Failure {
		if x.resp.StatusCode != http.StatusOK {
			return fail(record.RuleStatusRefused, "status %d, not 200", x.resp.StatusCode)
		}
		if x.resp.ContentLength > limit {
			return fail(record.RuleTooLarge, "a Content-Length of %d, above %d", x.resp.ContentLength, limit)
		}
		if fl := x.copyBody(dst, 0, limit); fl != nil {
			return fl
		}
		return x.wantEOF(limit)
	})
}

// getImage fetches the restore image from offset to size into dst
// (S17-04-restore-and-release, "The fetch"). At offset 0 it sends a
// plain GET and wants a 200 with a Content-Length of size. Above 0 it
// sends a range request and wants a 206 with exactly
// Content-Range: bytes <offset>-<size-1>/<size>. Anything else fails
// with download-range-refused. It writes from offset, stops reading at
// size, and fails a shorter body with download-short.
func (f *Fetcher) getImage(ctx context.Context, u *url.URL, offset, size int64, dst io.WriterAt) *Failure {
	req := request{method: http.MethodGet, url: u, from: offset, deadline: f.limits.image}
	return f.fetch(ctx, req, func(x *exchange) *Failure {
		if fl := checkImageResponse(x.resp, offset, size); fl != nil {
			return fl
		}
		if fl := x.copyBody(dst, offset, size-offset); fl != nil {
			return fl
		}
		if x.bytes < size-offset {
			return fail(record.RuleShort, "%d of %d bytes", x.bytes, size-offset)
		}
		return nil
	})
}

// checkImageResponse checks the status and the length of a response to
// the image's GET.
func checkImageResponse(resp *http.Response, offset, size int64) *Failure {
	if offset == 0 {
		if resp.StatusCode != http.StatusOK || resp.ContentLength != size {
			return fail(record.RuleRangeRefused, "status %d with a Content-Length of %d, not 200 with %d", resp.StatusCode, resp.ContentLength, size)
		}
		return nil
	}
	if resp.StatusCode != http.StatusPartialContent {
		return fail(record.RuleRangeRefused, "status %d to a range request, not 206", resp.StatusCode)
	}
	values := resp.Header.Values("Content-Range")
	if len(values) != 1 {
		return fail(record.RuleRangeRefused, "%d Content-Range headers, not 1", len(values))
	}
	cr, err := ParseContentRange(values[0])
	if err != nil || cr != (ContentRange{First: offset, Last: size - 1, Size: size}) {
		return fail(record.RuleRangeRefused, "Content-Range %s, not bytes %d-%d/%d", serverText(values[0]), offset, size-1, size)
	}
	return nil
}

// copyBody copies at most n bytes of the body to dst from offset, and
// counts them in x.bytes. A write that fails is download-write-failed.
func (x *exchange) copyBody(dst io.WriterAt, offset, n int64) *Failure {
	buf := make([]byte, min(copyBuffer, max(n, 1)))
	for x.bytes < n {
		want := min(int64(len(buf)), n-x.bytes)
		k, rerr := x.resp.Body.Read(buf[:want])
		if k > 0 {
			if _, writeErr := dst.WriteAt(buf[:k], offset+x.bytes); writeErr != nil {
				return fail(record.RuleWriteFailed, "write at %d: %v", offset+x.bytes, writeErr)
			}
			x.bytes += int64(k)
		}
		if errors.Is(rerr, io.EOF) {
			return nil
		}
		if rerr != nil {
			return x.classify(rerr, true)
		}
	}
	return nil
}

// wantEOF reads one byte more after limit bytes: a byte is a body
// larger than limit.
func (x *exchange) wantEOF(limit int64) *Failure {
	if x.bytes < limit {
		return nil
	}
	var one [1]byte
	_, err := io.ReadFull(x.resp.Body, one[:])
	switch {
	case err == nil:
		return fail(record.RuleTooLarge, "a body above %d bytes", limit)
	case errors.Is(err, io.EOF):
		return nil
	}
	return x.classify(err, true)
}

// memWriter is an io.WriterAt into memory, for a body small enough to
// keep there. It writes in order only.
type memWriter struct {
	b []byte
}

func (m *memWriter) WriteAt(p []byte, off int64) (int, error) {
	if off != int64(len(m.b)) {
		return 0, errors.New("download: a write out of order")
	}
	m.b = append(m.b, p...)
	return len(p), nil
}
