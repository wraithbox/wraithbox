package releasecheck

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/releasecheck/record"
)

// MaxManifest bounds a release's manifest, the size wb-download allows
// it (S04-08-records-and-bounds, "Input from the internet").
const MaxManifest = 1 << 20

// The manifest's keys this package reads (S14-01-install, "Check").
const (
	keyVersion   = "version"
	keyPlatforms = "platforms"
	keyBinary    = "binary"
	keyChecksum  = "checksum"
	keySize      = "size"
)

// Manifest is what the check reads from a release's manifest.
type Manifest struct {
	// Version is the release's version, in the form ParseVersion takes.
	Version string
	// Entry is the guest platform's entry, or nil when the manifest has
	// none.
	Entry *Entry
}

// Entry is one platform's entry in the manifest.
type Entry struct {
	Binary   string
	Checksum [32]byte
	Size     int64
}

// ParseManifest reads a release's manifest, and the entry of platform in
// it. The manifest is one JSON object with a version string and a
// platforms object. platform's entry, when there is one, is an object
// with a binary string, a checksum of 64 lowercase hex digits (SHA-256)
// and a size, a positive integer.
//
// Each object it reads must have no key twice: encoding/json would keep
// the last value, and another reader of the same bytes could keep the
// first. Keys match as bytes, never case-insensitively as encoding/json
// matches struct fields. Unknown keys are ignored, because Anthropic
// adds them, and so are the other platforms' entries.
func ParseManifest(b []byte, platform string) (*Manifest, error) {
	if len(b) > MaxManifest {
		return nil, fmt.Errorf("manifest: %d bytes, more than %d", len(b), MaxManifest)
	}
	top, err := object(b, "the manifest")
	if err != nil {
		return nil, err
	}
	m := &Manifest{}
	if m.Version, err = str(top, keyVersion, "the manifest"); err != nil {
		return nil, err
	}
	if _, err := record.ParseVersion(m.Version); err != nil {
		return nil, fmt.Errorf("manifest: %w", err)
	}
	raw, ok := top[keyPlatforms]
	if !ok {
		return nil, errors.New("manifest: no platforms")
	}
	platforms, err := object(raw, "platforms")
	if err != nil {
		return nil, err
	}
	if raw, ok = platforms[platform]; ok {
		if m.Entry, err = parseEntry(raw, platform); err != nil {
			return nil, err
		}
	}
	return m, nil
}

func parseEntry(raw json.RawMessage, platform string) (*Entry, error) {
	where := "platforms." + platform
	fields, err := object(raw, where)
	if err != nil {
		return nil, err
	}
	e := &Entry{}
	if e.Binary, err = str(fields, keyBinary, where); err != nil {
		return nil, err
	}
	sum, err := str(fields, keyChecksum, where)
	if err != nil {
		return nil, err
	}
	digest, err := hex.DecodeString(sum)
	if err != nil || len(digest) != len(e.Checksum) || strings.ToLower(sum) != sum {
		return nil, fmt.Errorf("manifest: %s.checksum isn't 64 lowercase hex digits", where)
	}
	copy(e.Checksum[:], digest)
	size, ok := fields[keySize]
	if !ok {
		return nil, fmt.Errorf("manifest: %s has no size", where)
	}
	// A JSON number's text: ParseInt refuses a fraction, an exponent
	// and a string.
	e.Size, err = strconv.ParseInt(string(size), 10, 64)
	if err != nil || e.Size <= 0 {
		return nil, fmt.Errorf("manifest: %s.size isn't a positive integer", where)
	}
	return e, nil
}

// object reads b, which must be one JSON object and nothing after it,
// into its values by key. It refuses a key that is there twice.
func object(b []byte, where string) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, fmt.Errorf("manifest: %s isn't an object", where)
	}
	m := map[string]json.RawMessage{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("manifest: %s: %w", where, err)
		}
		key, _ := tok.(string)
		if _, dup := m[key]; dup {
			return nil, fmt.Errorf("manifest: %s has the key %q twice", where, key)
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, fmt.Errorf("manifest: %s.%s: %w", where, key, err)
		}
		m[key] = v
	}
	if _, err := dec.Token(); err != nil {
		return nil, fmt.Errorf("manifest: %s: %w", where, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("manifest: bytes after %s", where)
	}
	return m, nil
}

// str returns the string at key in fields. It refuses a missing key and
// any other JSON type, null among them.
func str(fields map[string]json.RawMessage, key, where string) (string, error) {
	raw, ok := fields[key]
	if !ok {
		return "", fmt.Errorf("manifest: %s has no %s", where, key)
	}
	var s string
	if len(raw) == 0 || raw[0] != '"' || json.Unmarshal(raw, &s) != nil {
		return "", fmt.Errorf("manifest: %s.%s isn't a string", where, key)
	}
	return s, nil
}
