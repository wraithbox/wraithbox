//go:build darwin || linux

package fdmode

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOf(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close(); _ = w.Close() }()
	path := filepath.Join(t.TempDir(), "f")
	rw, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rw.Close() }()
	ro, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ro.Close() }()
	for _, tc := range []struct {
		name  string
		f     *os.File
		want  Access
		read  bool
		write bool
	}{
		{"pipe read end", r, ReadOnly, true, false},
		{"pipe write end", w, WriteOnly, false, true},
		{"file read-write", rw, ReadWrite, true, true},
		{"file read-only", ro, ReadOnly, true, false},
	} {
		got, err := Of(tc.f.Fd())
		if err != nil || got != tc.want || got.CanRead() != tc.read || got.CanWrite() != tc.write {
			t.Errorf("%s: Of = %v, %v, want %v", tc.name, got, err, tc.want)
		}
	}
}

// TestOfClosed: a closed descriptor is an error, never a mode.
func TestOfClosed(t *testing.T) {
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	fd := f.Fd()
	_ = f.Close()
	if a, err := Of(fd); err == nil {
		t.Fatalf("Of on a closed descriptor = %v, want an error", a)
	}
}
