package download

import (
	"bytes"
	"net/http"
	"strconv"
	"testing"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/download/record"
)

// image is the restore image the tests serve.
var image = bytes.Repeat([]byte("0123456789abcdef"), 4096)

func TestC12DownloadImage(t *testing.T) {
	size := int64(len(image))
	cases := []struct {
		offset int64
		rng    string
		status int
	}{
		{0, "", http.StatusOK},
		{1, "bytes=1-", http.StatusPartialContent},
		{size / 2, "bytes=" + strconv.FormatInt(size/2, 10) + "-", http.StatusPartialContent},
		{size - 1, "bytes=" + strconv.FormatInt(size-1, 10) + "-", http.StatusPartialContent},
	}
	for _, tc := range cases {
		t.Run(strconv.FormatInt(tc.offset, 10), func(t *testing.T) {
			var ranges []string
			s := tlsServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ranges = append(ranges, r.Header.Get("Range"))
				serveBytes(image)(w, r)
			}))
			f, reps := testFetcher(t, record.EntryRestore, s)
			u := mustURL(t, imageURL)
			got, fl := f.head(t.Context(), u)
			if fl != nil || got != size {
				t.Fatalf("head = %d, %v, want %d", got, fl, size)
			}
			out := partialFile(t, tc.offset)
			if fl := f.getImage(t.Context(), u, tc.offset, size, out); fl != nil {
				t.Fatal(fl)
			}
			if !bytes.Equal(fileBytes(t, out), image) {
				t.Fatal("the file isn't the image")
			}
			if ranges[1] != tc.rng {
				t.Fatalf("Range %q, want %q", ranges[1], tc.rng)
			}
			wantReport(t, reps, "", tc.status)
		})
	}
}

// TestC12DownloadRangeRefused: a 200 to a range request, a 206 with
// another Content-Range, and a 200 of another length.
func TestC12DownloadRangeRefused(t *testing.T) {
	size := int64(len(image))
	cases := []struct {
		name   string
		offset int64
		h      http.HandlerFunc
		status int
	}{
		{"200 to a range", 100, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write(image)
		}, http.StatusOK},
		{"206 of another range", 100, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Range", "bytes 99-"+strconv.FormatInt(size-1, 10)+"/"+strconv.FormatInt(size, 10))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(image[99:])
		}, http.StatusPartialContent},
		{"206 of another size", 100, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Range", "bytes 100-"+strconv.FormatInt(size, 10)+"/"+strconv.FormatInt(size+1, 10))
			w.WriteHeader(http.StatusPartialContent)
		}, http.StatusPartialContent},
		{"206 with two Content-Range", 100, func(w http.ResponseWriter, _ *http.Request) {
			v := "bytes 100-" + strconv.FormatInt(size-1, 10) + "/" + strconv.FormatInt(size, 10)
			w.Header().Add("Content-Range", v)
			w.Header().Add("Content-Range", v)
			w.WriteHeader(http.StatusPartialContent)
		}, http.StatusPartialContent},
		{"206 unsatisfied", 100, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Range", "bytes */"+strconv.FormatInt(size, 10))
			w.WriteHeader(http.StatusPartialContent)
		}, http.StatusPartialContent},
		{"200 of another length", 0, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write(image[1:])
		}, http.StatusOK},
		{"206 to a plain GET", 0, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusPartialContent)
		}, http.StatusPartialContent},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := tlsServer(t, tc.h)
			f, reps := testFetcher(t, record.EntryRestore, s)
			out := outFile(t)
			fl := f.getImage(t.Context(), mustURL(t, imageURL), tc.offset, size, out)
			wantRule(t, fl, record.RuleRangeRefused)
			wantReport(t, reps, record.RuleRangeRefused, tc.status)
			if n := len(fileBytes(t, out)); n != 0 {
				t.Fatalf("a refused response wrote %d bytes", n)
			}
		})
	}
}

// TestC12DownloadShort: a body that ends before its Content-Length.
func TestC12DownloadShort(t *testing.T) {
	size := int64(len(image))
	s := tlsServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		_, _ = w.Write(image[:size/2])
	}))
	f, reps := testFetcher(t, record.EntryRestore, s)
	fl := f.getImage(t.Context(), mustURL(t, imageURL), 0, size, outFile(t))
	wantRule(t, fl, record.RuleShort)
	wantReport(t, reps, record.RuleShort, http.StatusOK)
	if got := reps.all()[0].GetBytes(); got != uint64(size/2) {
		t.Fatalf("the report counts %d bytes, want %d", got, size/2)
	}
}

// TestC12DownloadBodyPastSize: a 206 whose body runs past the size is
// written only up to the size.
func TestC12DownloadBodyPastSize(t *testing.T) {
	size := int64(len(image))
	s := tlsServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Range", "bytes 100-"+strconv.FormatInt(size-1, 10)+"/"+strconv.FormatInt(size, 10))
		w.WriteHeader(http.StatusPartialContent)
		_ = http.NewResponseController(w).Flush() // chunked, so the body has no length
		_, _ = w.Write(image[100:])
		_, _ = w.Write(bytes.Repeat([]byte("X"), 4096))
	}))
	f, _ := testFetcher(t, record.EntryRestore, s)
	out := partialFile(t, 100)
	if fl := f.getImage(t.Context(), mustURL(t, imageURL), 100, size, out); fl != nil {
		t.Fatal(fl)
	}
	if got := fileBytes(t, out); !bytes.Equal(got, image) {
		t.Fatalf("the file holds %d bytes, want the image's %d", len(got), size)
	}
}

func TestC12DownloadHeadRefused(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"no length": func(w http.ResponseWriter, _ *http.Request) {
			_ = http.NewResponseController(w).Flush()
		},
		"zero": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "0")
		},
		"above 40 GiB": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", strconv.FormatInt(record.MaxImageSize+1, 10))
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := tlsServer(t, h)
			f, reps := testFetcher(t, record.EntryRestore, s)
			_, fl := f.head(t.Context(), mustURL(t, imageURL))
			wantRule(t, fl, record.RuleSizeInvalid)
			wantReport(t, reps, record.RuleSizeInvalid, http.StatusOK)
		})
	}
}
