package record

// EntryEnv names the entry in wb-download's fixed environment
// (S17-03-downloads, "Entries").
const EntryEnv = "WB_DOWNLOAD_ENTRY"

// The entries, as EntryEnv names them.
const (
	EntryRestore = "restore"
	EntryClaude  = "claude"
)

// The hosts of each entry, compiled in (S17-03-downloads, "Entries").
const (
	HostCatalog = "mesu.apple.com"
	HostImages  = "updates.cdn-apple.com"
	HostClaude  = "downloads.claude.ai"
)

// CatalogPath is the path of Apple's restore image catalog on
// HostCatalog (S17-04-restore-and-release, "The entry", step 2).
const CatalogPath = "/assets/macos/com_apple_macOSIPSW/com_apple_macOSIPSW.xml"

// The paths of the Claude Code entry on HostClaude
// (S17-04-restore-and-release, "A Claude Code release").
const (
	ClaudeChannelPath = "/claude-code-releases/stable"
	claudePrefix      = "/claude-code-releases/"
)

// The files of one Claude Code release, under
// /claude-code-releases/<version>/.
const (
	ClaudeManifest  = "manifest.json"
	ClaudeSignature = "manifest.json.sig"
	ClaudeBinary    = "darwin-arm64/claude"
)

// ClaudeReleasePath is the path of one file of a release.
func ClaudeReleasePath(version, file string) string {
	return claudePrefix + version + "/" + file
}

// Bounds of the records and the files (S17-03-downloads, "Entries" and
// "The result record"; S04-08-records-and-bounds, "Input from the
// internet").
const (
	// MaxRecord bounds one record on either pipe, its length prefix
	// left out.
	MaxRecord = 4096
	// MaxReports is the most request reports a run sends.
	MaxReports = 16
	// MaxImageSize is the largest restore image, 40 GiB. It is the
	// restore entry's file size limit too.
	MaxImageSize int64 = 40 << 30
	// ClaudeFileLimit is the Claude Code entry's file size limit, 1 GiB.
	ClaudeFileLimit int64 = 1 << 30
)

// Hosts returns the hosts of an entry, or nil for an unknown one.
func Hosts(entry string) []string {
	switch entry {
	case EntryRestore:
		return []string{HostCatalog, HostImages}
	case EntryClaude:
		return []string{HostClaude}
	}
	return nil
}

// FileSizeLimit returns an entry's file size limit, or 0 for an unknown
// one.
func FileSizeLimit(entry string) int64 {
	switch entry {
	case EntryRestore:
		return MaxImageSize
	case EntryClaude:
		return ClaudeFileLimit
	}
	return 0
}
