package releasecheck

import (
	"errors"
	"fmt"
	"io"
)

// MaxRequest bounds the request: the longest version and its line feed.
const MaxRequest = MaxVersionLen + 1

// WriteRequest writes the requested version, one line, in one write. It
// refuses a version outside the form ParseVersion takes.
func WriteRequest(w io.Writer, version string) error {
	if _, err := ParseVersion(version); err != nil {
		return fmt.Errorf("request: %w", err)
	}
	_, err := io.WriteString(w, version+"\n")
	return err
}

// ReadRequest reads the requested version: one line of at most
// MaxRequest bytes, which must hold a version in the form ParseVersion
// takes. It reads one byte at a time up to the line feed, so it never
// reads past the request.
func ReadRequest(r io.Reader) (string, error) {
	var line []byte
	var b [1]byte
	for len(line) < MaxRequest {
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return "", fmt.Errorf("request: after %d bytes: %w", len(line), err)
		}
		if b[0] == '\n' {
			v := string(line)
			if _, err := ParseVersion(v); err != nil {
				return "", fmt.Errorf("request: %w", err)
			}
			return v, nil
		}
		line = append(line, b[0])
	}
	return "", errors.New("request: no line feed within the bound")
}
