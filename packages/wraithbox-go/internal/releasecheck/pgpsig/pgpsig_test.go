package pgpsig

import (
	"bytes"
	"crypto"
	"strings"
	"sync"
	"testing"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/releasecheck/pgpsig/pgpsigtest"
)

var (
	keysOnce   sync.Once
	keyA, keyB *pgpsigtest.Key
	keysErr    error
)

// testKeys returns two test keys, made once for the package's tests.
func testKeys(tb testing.TB) (a, b *pgpsigtest.Key) {
	tb.Helper()
	keysOnce.Do(func() {
		keyA, keysErr = pgpsigtest.NewKey(2048)
		if keysErr == nil {
			keyB, keysErr = pgpsigtest.NewKey(2048)
		}
	})
	if keysErr != nil {
		tb.Fatal(keysErr)
	}
	return keyA, keyB
}

func parseKey(t *testing.T, k *pgpsigtest.Key) *PublicKey {
	t.Helper()
	pub, err := ParsePublicKey(k.Armored())
	if err != nil {
		t.Fatal(err)
	}
	return pub
}

func TestCRC24(t *testing.T) {
	// RFC 4880's reference implementation gives 0xB704CE for no bytes.
	if got := CRC24(nil); got != 0xB704CE {
		t.Fatalf("CRC24(nil) = %06x", got)
	}
	data := []byte("123456789")
	armored := pgpsigtest.Armor(TypeSignature, data)
	got, err := Dearmor(armored, TypeSignature)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("Dearmor = %q, %v", got, err)
	}
}

func TestDearmor(t *testing.T) {
	data := bytes.Repeat([]byte("signature bytes "), 10)
	good := string(pgpsigtest.Armor(TypeSignature, data))
	for name, in := range map[string]string{
		"LF":              good,
		"CRLF":            strings.ReplaceAll(good, "\n", "\r\n"),
		"no final LF":     strings.TrimSuffix(good, "\n"),
		"76 column lines": rewrap(good, 76),
	} {
		got, err := Dearmor([]byte(in), TypeSignature)
		if err != nil || !bytes.Equal(got, data) {
			t.Errorf("%s: Dearmor = %q, %v", name, got, err)
		}
	}
	lines := strings.Split(good, "\n")
	refused := map[string]string{
		"another type":         strings.ReplaceAll(good, "SIGNATURE", "MESSAGE"),
		"an armor header":      strings.Replace(good, "-----\n\n", "-----\nVersion: GnuPG\n\n", 1),
		"no blank line":        strings.Replace(good, "-----\n\n", "-----\n", 1),
		"text before":          "hello\n" + good,
		"text after":           good + "hello\n",
		"two final LFs":        good + "\n",
		"trailing space":       strings.Replace(good, "\n=", " \n=", 1),
		"no checksum":          strings.Join(append(lines[:len(lines)-3:len(lines)-3], lines[len(lines)-2:]...), "\n"),
		"wrong checksum":       strings.Replace(good, lines[len(lines)-3], "=AAAA", 1),
		"short checksum":       strings.Replace(good, lines[len(lines)-3], "=AAA", 1),
		"77 column lines":      rewrap(good, 77),
		"an empty body line":   strings.Replace(good, "-----\n\n", "-----\n\n\n", 1),
		"loose base64":         strings.Replace(good, lines[2], lines[2][:10]+"*"+lines[2][11:], 1),
		"a final CR":           strings.TrimSuffix(good, "\n") + "\r",
		"a bare CR":            strings.Replace(good, lines[2], lines[2][:10]+"\r"+lines[2][10:], 1),
		"a CR CR LF line end":  strings.Replace(good, lines[2]+"\n", lines[2]+"\r\r\n", 1),
		"a CR in the checksum": strings.Replace(good, lines[len(lines)-3], lines[len(lines)-3][:3]+"\r"+lines[len(lines)-3][4:], 1),
		"a changed byte":       strings.Replace(good, lines[2], flipChar(lines[2]), 1),
		"too large":            good + strings.Repeat("x", MaxArmored),
		"empty":                "",
	}
	for name, in := range refused {
		if got, err := Dearmor([]byte(in), TypeSignature); err == nil {
			t.Errorf("%s: Dearmor = %q, want an error", name, got)
		} else {
			t.Logf("%s: %v", name, err)
		}
	}
}

// rewrap writes the armor's body in lines of width characters.
func rewrap(armored string, width int) string {
	lines := strings.Split(strings.TrimSuffix(armored, "\n"), "\n")
	body := strings.Join(lines[2:len(lines)-2], "")
	var out []string
	out = append(out, lines[0], "")
	for len(body) > width {
		out = append(out, body[:width])
		body = body[width:]
	}
	out = append(out, body, lines[len(lines)-2], lines[len(lines)-1])
	return strings.Join(out, "\n") + "\n"
}

func flipChar(line string) string {
	c := byte('A')
	if line[0] == 'A' {
		c = 'B'
	}
	return string(c) + line[1:]
}

func TestVerify(t *testing.T) {
	a, _ := testKeys(t)
	pub := parseKey(t, a)
	data := []byte(`{"version":"2.1.311"}`)
	for _, hash := range []byte{pgpsigtest.HashSHA256, pgpsigtest.HashSHA512} {
		sig, err := ParseSignature(a.Sign(data, pgpsigtest.Options{Hash: hash}))
		if err != nil {
			t.Fatalf("hash %d: %v", hash, err)
		}
		if err := Verify(pub, sig, data); err != nil {
			t.Errorf("hash %d: Verify: %v", hash, err)
		}
	}
	sig, err := ParseSignature(a.Sign(data, pgpsigtest.Options{}))
	if err != nil {
		t.Fatal(err)
	}
	if sig.Hash != crypto.SHA512 || sig.Fingerprint != a.Fingerprint {
		t.Errorf("hash %v, issuer %X", sig.Hash, sig.Fingerprint)
	}
}

// TestVerifyRefusals: a changed manifest, another key, and a signature
// changed after parsing each fail to verify.
func TestVerifyRefusals(t *testing.T) {
	a, b := testKeys(t)
	pub := parseKey(t, a)
	data := []byte(`{"version":"2.1.311"}`)
	sig, err := ParseSignature(a.Sign(data, pgpsigtest.Options{}))
	if err != nil {
		t.Fatal(err)
	}
	changed := bytes.Clone(data)
	changed[3] ^= 1
	if err := Verify(pub, sig, changed); err == nil {
		t.Error("a changed byte verified")
	}
	if err := Verify(pub, sig, append(bytes.Clone(data), '\n')); err == nil {
		t.Error("an added byte verified")
	}
	// Signed by b, and naming b: the issuer isn't the key.
	other, err := ParseSignature(b.Sign(data, pgpsigtest.Options{}))
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(pub, other, data); err == nil {
		t.Error("another key's signature verified")
	}
	// Signed by b, and naming a: the RSA check fails.
	forged, err := ParseSignature(b.Sign(data, pgpsigtest.Options{Issuer: a.Fingerprint[:]}))
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(pub, forged, data); err == nil {
		t.Error("another key's signature that names this key verified")
	}
	left := *sig
	left.hashLeft[0] ^= 0xFF
	if err := Verify(pub, &left, data); err == nil {
		t.Error("a wrong hash prefix verified")
	}
	long := *sig
	long.value = append([]byte{1}, make([]byte, pub.RSA.Size())...)
	if err := Verify(pub, &long, data); err == nil {
		t.Error("a signature longer than the key verified")
	}
}

// oldFormat rewrites a new-format packet with a one-byte length in the
// old format with a two-byte length, as GnuPG writes a signature.
func oldFormat(t *testing.T, p []byte) []byte {
	t.Helper()
	pk, rest, err := nextPacket(p)
	if err != nil || len(rest) != 0 {
		t.Fatalf("nextPacket: %v", err)
	}
	return append([]byte{0x80 | pk.tag<<2 | 1, byte(len(pk.body) >> 8), byte(len(pk.body))}, pk.body...)
}

func TestParseSignatureOldFormat(t *testing.T) {
	a, _ := testKeys(t)
	data := []byte("manifest")
	sig, err := ParseSignature(oldFormat(t, a.Sign(data, pgpsigtest.Options{})))
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(parseKey(t, a), sig, data); err != nil {
		t.Fatal(err)
	}
}

func TestParseSignatureRefusals(t *testing.T) {
	a, _ := testKeys(t)
	data := []byte("manifest")
	sign := func(o pgpsigtest.Options) []byte { return a.Sign(data, o) }
	good := sign(pgpsigtest.Options{})
	cases := map[string][]byte{
		"v3":                     a.SignV3(data),
		"v5":                     sign(pgpsigtest.Options{Version: 5}),
		"a text signature":       sign(pgpsigtest.Options{Type: pgpsigtest.SigText}),
		"DSA":                    sign(pgpsigtest.Options{Algo: pgpsigtest.AlgoDSA}),
		"SHA-1":                  sign(pgpsigtest.Options{Hash: pgpsigtest.HashSHA1}),
		"no issuer":              sign(pgpsigtest.Options{NoIssuer: true}),
		"a short issuer":         sign(pgpsigtest.Options{Issuer: a.Fingerprint[:19]}),
		"an expiry":              sign(pgpsigtest.Options{Hashed: pgpsigtest.Subpacket(pgpsigtest.SubExpiry, []byte{0, 0, 0, 1})}),
		"a notation":             sign(pgpsigtest.Options{Hashed: pgpsigtest.Subpacket(pgpsigtest.SubNotation, []byte("x"))}),
		"two creation times":     sign(pgpsigtest.Options{Hashed: pgpsigtest.Subpacket(pgpsigtest.SubCreated, []byte{1, 2, 3, 4})}),
		"another hashed key ID":  sign(pgpsigtest.Options{Hashed: pgpsigtest.Subpacket(pgpsigtest.SubIssuerID, make([]byte, 8))}),
		"a critical unhashed":    sign(pgpsigtest.Options{Unhashed: pgpsigtest.Subpacket(0x80|pgpsigtest.SubNotation, []byte("x"))}),
		"a subpacket cut short":  sign(pgpsigtest.Options{Unhashed: []byte{9, pgpsigtest.SubIssuerID, 1}}),
		"an empty subpacket":     sign(pgpsigtest.Options{Unhashed: []byte{0}}),
		"two signature packets":  append(bytes.Clone(good), good...),
		"a byte after":           append(bytes.Clone(good), 0),
		"a key packet":           a.KeyPacket(),
		"cut short":              good[:len(good)-1],
		"no top bit":             append([]byte{0x02}, good[1:]...),
		"a partial length":       append([]byte{0xC2, 0xE0}, good[2:]...),
		"an indeterminate":       append([]byte{0x8B}, good[2:]...),
		"empty":                  nil,
		"a body with no MPI":     pgpsigtest.Packet(2, []byte{4, 0, 1, 10, 0, 0, 0, 0, 0, 0}),
		"an MPI of zero bits":    pgpsigtest.Packet(2, []byte{4, 0, 1, 10, 0, 0, 0, 0, 0, 0, 0, 0}),
		"an MPI with a zero top": pgpsigtest.Packet(2, []byte{4, 0, 1, 10, 0, 0, 0, 0, 0, 0, 0, 9, 0, 1}),
	}
	for name, p := range cases {
		if sig, err := ParseSignature(p); err == nil {
			t.Errorf("%s: ParseSignature = %+v, want an error", name, sig)
		} else {
			t.Logf("%s: %v", name, err)
		}
	}
}

func TestParsePublicKey(t *testing.T) {
	a, _ := testKeys(t)
	pub := parseKey(t, a)
	if pub.Fingerprint != a.Fingerprint || pub.RSA.N.Cmp(a.Priv.N) != 0 || pub.RSA.E != a.Priv.E {
		t.Fatalf("key %X, want %X", pub.Fingerprint, a.Fingerprint)
	}
	small, err := pgpsigtest.NewKey(1024)
	if err != nil {
		t.Fatal(err)
	}
	keyBody := func(p []byte) []byte {
		pk, _, err := nextPacket(p)
		if err != nil {
			t.Fatal(err)
		}
		return bytes.Clone(pk.body)
	}
	v3 := keyBody(a.KeyPacket())
	v3[0] = 3
	dsa := keyBody(a.KeyPacket())
	dsa[5] = pgpsigtest.AlgoDSA
	evenE := keyBody(a.KeyPacket())
	evenE[len(evenE)-1] &^= 1
	refused := map[string][]byte{
		"1024 bits":      small.Armored(),
		"a signature":    pgpsigtest.Armor(TypePublicKey, a.Sign([]byte("x"), pgpsigtest.Options{})),
		"v3":             pgpsigtest.Armor(TypePublicKey, pgpsigtest.Packet(6, v3)),
		"DSA":            pgpsigtest.Armor(TypePublicKey, pgpsigtest.Packet(6, dsa)),
		"an even e":      pgpsigtest.Armor(TypePublicKey, pgpsigtest.Packet(6, evenE)),
		"a byte after":   pgpsigtest.Armor(TypePublicKey, pgpsigtest.Packet(6, append(keyBody(a.KeyPacket()), 0))),
		"signature type": pgpsigtest.Armor(TypeSignature, a.KeyPacket()),
	}
	for name, in := range refused {
		if k, err := ParsePublicKey(in); err == nil {
			t.Errorf("%s: ParsePublicKey = %X, want an error", name, k.Fingerprint)
		} else {
			t.Logf("%s: %v", name, err)
		}
	}
}

// FuzzDearmor: Dearmor never panics, and what it returns armors back to
// the same bytes.
func FuzzDearmor(f *testing.F) {
	f.Add(pgpsigtest.Armor(TypeSignature, []byte("seed")))
	f.Add([]byte("-----BEGIN PGP SIGNATURE-----\n\n=AAAA\n-----END PGP SIGNATURE-----\n"))
	f.Add(append(bytes.TrimSuffix(pgpsigtest.Armor(TypeSignature, []byte("seed")), []byte("\n")), '\r'))
	f.Fuzz(func(t *testing.T, in []byte) {
		out, err := Dearmor(in, TypeSignature)
		if err != nil {
			return
		}
		checkArmorBytes(t, in)
		again, err := Dearmor(pgpsigtest.Armor(TypeSignature, out), TypeSignature)
		if err != nil || !bytes.Equal(again, out) {
			t.Fatalf("round trip: %x, %v", again, err)
		}
	})
}

// checkArmorBytes fails the test unless in, which Dearmor accepted,
// holds only base64, =, the bytes of the armor lines, and line ends,
// with each CR right before an LF.
func checkArmorBytes(t *testing.T, in []byte) {
	t.Helper()
	const allowed = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/=- \n\r"
	for i, c := range in {
		if !strings.ContainsRune(allowed, rune(c)) {
			t.Fatalf("accepted byte %#x at %d: %q", c, i, in)
		}
		if c == '\r' && (i+1 == len(in) || in[i+1] != '\n') {
			t.Fatalf("accepted a CR without an LF at %d: %q", i, in)
		}
	}
}

// FuzzParseSignature: the packet reader never panics, and Verify of what
// it accepts never panics and refuses data the key didn't sign.
func FuzzParseSignature(f *testing.F) {
	a, _ := testKeys(f)
	pub, err := ParsePublicKey(a.Armored())
	if err != nil {
		f.Fatal(err)
	}
	data := []byte("manifest")
	f.Add(a.Sign(data, pgpsigtest.Options{}))
	f.Add(a.Sign(data, pgpsigtest.Options{Hash: pgpsigtest.HashSHA256}))
	f.Add(a.SignV3(data))
	f.Fuzz(func(t *testing.T, in []byte) {
		sig, err := ParseSignature(in)
		if err != nil {
			return
		}
		if Verify(pub, sig, []byte("other")) == nil {
			t.Fatal("a signature verified over bytes the key never signed")
		}
	})
}
