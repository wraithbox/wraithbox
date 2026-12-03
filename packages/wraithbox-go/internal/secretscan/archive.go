package secretscan

import "bytes"

// archiveMagic is the start of each archive format the carry-ins refuse,
// known by its content and not by the file name (S06-18-secret-scanner,
// "What it reads"). A zip file includes Office documents and JAR files.
var archiveMagic = []struct {
	format string
	magic  []byte
}{
	{"zip", []byte("PK\x03\x04")},
	{"zip", []byte("PK\x05\x06")}, // an empty zip file
	{"zip", []byte("PK\x07\x08")}, // a spanned zip file
	{"gzip", []byte{0x1F, 0x8B}},
	{"xz", []byte{0xFD, '7', 'z', 'X', 'Z', 0x00}},
	{"zstd", []byte{0x28, 0xB5, 0x2F, 0xFD}},
	{"7z", []byte{'7', 'z', 0xBC, 0xAF, 0x27, 0x1C}},
	{"RAR", []byte("Rar!\x1A\x07\x00")},
	{"RAR", []byte("Rar!\x1A\x07\x01\x00")},
}

// zipEndSearch is how far from the end a zip reader looks for the end
// of the central directory: its 22 bytes and a comment of up to 65,535.
const zipEndSearch = 22 + 65535

// tarMagicOffset is where a POSIX or GNU tar header has "ustar".
const tarMagicOffset = 257

// archiveFormat returns the name of the archive format content has, or
// "".
func archiveFormat(content []byte) string {
	for _, a := range archiveMagic {
		if bytes.HasPrefix(content, a.magic) {
			return a.format
		}
	}
	if hasZipEnd(content) {
		return "zip"
	}
	if isBzip2(content) {
		return "bzip2"
	}
	if len(content) >= tarMagicOffset+5 && bytes.Equal(content[tarMagicOffset:tarMagicOffset+5], []byte("ustar")) {
		return "tar"
	}
	return ""
}

// isBzip2 checks "BZh", the block size digit, and the magic of the first
// block or of the end of the stream, so a text that starts with "BZh"
// isn't refused.
func isBzip2(content []byte) bool {
	if len(content) < 10 || !bytes.HasPrefix(content, []byte("BZh")) || content[3] < '1' || content[3] > '9' {
		return false
	}
	block := content[4:10]
	return bytes.Equal(block, []byte{0x31, 0x41, 0x59, 0x26, 0x53, 0x59}) ||
		bytes.Equal(block, []byte{0x17, 0x72, 0x45, 0x38, 0x50, 0x90})
}

// hasZipEnd finds the signature of a zip file's end of central
// directory where a zip reader looks for it. A self-extracting zip or a
// zip after any other prefix starts with something else, and its tools
// still unpack it.
func hasZipEnd(content []byte) bool {
	return bytes.Contains(content[max(0, len(content)-zipEndSearch):], []byte("PK\x05\x06"))
}
