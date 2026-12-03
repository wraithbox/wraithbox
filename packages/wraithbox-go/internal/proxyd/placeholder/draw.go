// Package placeholder is wb-proxyd's side of the model credential's
// placeholders (S09-05-credentials, "Model credential", "Placeholder
// form"). It draws a VM's placeholder from a credential, keeps each VM's
// set of placeholders per binding with the HMAC of the credential its
// newest was drawn for, and checks a set wb-hostd hands back.
//
// A placeholder's random part is independent of the credential. What
// leaves wb-proxyd about the credential is the placeholder's length (up
// to 256), its prefix when it matches the fixed pattern (at most 16
// characters), and the kind in the record (SEC04-no-guest-secrets,
// SEC12-least-privilege). The credential, its HMAC and the HMAC key
// stay in this package's memory. Nothing here logs
// a credential, an HMAC or a placeholder: a handed-back placeholder
// that fails its check may hold part of the credential.
//
// The package fetches nothing. wb-proxyd's control loop fetches the
// binding, resolves its kind, and sends the records and the events
// (#901).
package placeholder

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
)

// alphabet is the characters of a placeholder's random part: letters
// and digits (S09-05-credentials, "Random").
const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"

// acceptBelow is the largest multiple of len(alphabet) that fits in a
// byte. A random byte at or above it is skipped, so each character is
// equally likely.
const acceptBelow = 256 / len(alphabet) * len(alphabet)

// maxDraws is how often Draw draws again before it gives up. A draw
// fails only when it holds the credential or is a substring of it,
// which for a credential of one character happens about 4 times in 10,
// and for any longer credential far less.
const maxDraws = 16

// ErrEmptyCredential refuses a draw for an empty credential, which every
// placeholder would hold.
var ErrEmptyCredential = errors.New("placeholder: the credential is empty")

// ErrNoDraw is the error of a draw that held the credential, or was a
// substring of it, maxDraws times.
var ErrNoDraw = errors.New("placeholder: every draw overlapped the credential")

// Draw returns a new placeholder for cred, with random from r
// (S09-05-credentials, "Shape", "Random"). It has the credential's
// length, or more when the random part needs it, and at most
// egressmsg.MaxPlaceholder characters. It keeps the credential's
// prefix when the credential has the model credential prefix
// (egressmsg.PrefixLen), and is random throughout otherwise. The random
// part has at least egressmsg.MinPlaceholderRandom letters and digits.
// A draw that holds the credential or is a substring of it is drawn
// again. r is crypto/rand.Reader outside tests (S15-03-access-rules,
// rule 8).
func Draw(r io.Reader, cred []byte) (string, error) {
	if len(cred) == 0 {
		return "", ErrEmptyCredential
	}
	prefix := string(cred[:egressmsg.PrefixLen(cred)])
	n := max(len(cred), len(prefix)+egressmsg.MinPlaceholderRandom)
	n = min(n, egressmsg.MaxPlaceholder)
	for range maxDraws {
		random, err := randomAlnum(r, n-len(prefix))
		if err != nil {
			return "", err
		}
		p := prefix + random
		if !overlaps(p, cred) {
			return p, nil
		}
	}
	return "", ErrNoDraw
}

// randomAlnum returns n characters of alphabet from r.
func randomAlnum(r io.Reader, n int) (string, error) {
	out := make([]byte, 0, n)
	buf := make([]byte, n+n/4+1)
	for len(out) < n {
		if _, err := io.ReadFull(r, buf); err != nil {
			return "", fmt.Errorf("placeholder: random source: %w", err)
		}
		for _, b := range buf {
			if int(b) < acceptBelow && len(out) < n {
				out = append(out, alphabet[int(b)%len(alphabet)])
			}
		}
	}
	return string(out), nil
}

// overlaps reports whether p holds cred or is a substring of it
// (S09-05-credentials, "Checked when handed back"). It never makes a
// string of the credential.
func overlaps(p string, cred []byte) bool {
	pb := []byte(p)
	return bytes.Contains(pb, cred) || bytes.Contains(cred, pb)
}

// The checks of a handed-back placeholder (S09-05-credentials, "Checked
// when handed back"). Each is logged next to RuleInvalid.
const (
	// CheckForm: not of egressmsg.ValidPlaceholder's form.
	CheckForm = "form"
	// CheckSubstring: it holds a credential of the binding, or is a
	// substring of one.
	CheckSubstring = "substring"
)

// Check returns the check a handed-back placeholder fails, or "" when it
// passes: its form, then that it doesn't overlap any of creds.
func Check(p string, creds ...[]byte) string {
	if !egressmsg.ValidPlaceholder(p) {
		return CheckForm
	}
	for _, c := range creds {
		if len(c) > 0 && overlaps(p, c) {
			return CheckSubstring
		}
	}
	return ""
}

// newKey draws an HMAC key from r, crypto/rand.Reader when r is nil.
func newKey(r io.Reader) ([]byte, io.Reader, error) {
	if r == nil {
		r = rand.Reader
	}
	key := make([]byte, keyLen)
	if _, err := io.ReadFull(r, key); err != nil {
		return nil, nil, fmt.Errorf("placeholder: HMAC key: %w", err)
	}
	return key, r, nil
}
