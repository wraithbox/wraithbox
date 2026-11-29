package record

import (
	"net/netip"
	"regexp"
	"strconv"
	"strings"

	downloadv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/download/v1"
	releaserecord "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/releasecheck/record"
)

// The forms of S17-03-downloads, "The result record", and of the
// version of S17-04-restore-and-release, "The version".
var (
	macOSVersionForm = regexp.MustCompile(`^[0-9]{1,3}(\.[0-9]{1,3}){1,2}$`)
	buildForm        = regexp.MustCompile(`^[0-9]{2}[A-Z][0-9]{1,5}[a-z]?$`)
	sha1Form         = regexp.MustCompile(`^[0-9a-f]{40}$`)
	imagePathChars   = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,512}$`)
	statusForm       = regexp.MustCompile(`^[1-5][0-9][0-9]$`)
)

// ImageURLPrefix is the start of every restore image URL.
const ImageURLPrefix = "https://" + HostImages + "/"

// MacOSVersion reports whether s is a macOS version in its form.
func MacOSVersion(s string) bool { return macOSVersionForm.MatchString(s) }

// Build reports whether s is a macOS build in its form.
func Build(s string) bool { return buildForm.MatchString(s) }

// SHA1 reports whether s is 40 lowercase hexadecimal digits.
func SHA1(s string) bool { return sha1Form.MatchString(s) }

// ClaudeVersion reports whether s is a Claude Code version in its one
// form, which internal/releasecheck/record defines for wb-hostd,
// wb-download and wb-release-check alike.
func ClaudeVersion(s string) bool {
	_, err := releaserecord.ParseVersion(s)
	return err == nil
}

// Size reports whether n is a restore image size: 1 to MaxImageSize.
func Size(n uint64) bool { return n >= 1 && n <= uint64(MaxImageSize) }

// ImageURL reports whether s is ImageURLPrefix and an image path in its
// form. The form leaves no room for a port, a user, a query or a
// fragment.
func ImageURL(s string) bool {
	rest, ok := strings.CutPrefix(s, ImageURLPrefix)
	return ok && ImagePath("/"+rest)
}

// ImagePath reports whether p is the path of a restore image URL: a
// slash and 1 to 512 characters of A-Z a-z 0-9 . _ / -, ending in
// .ipsw, with no empty, . or .. segment.
func ImagePath(p string) bool {
	rest, ok := strings.CutPrefix(p, "/")
	if !ok || !imagePathChars.MatchString(rest) || !strings.HasSuffix(rest, ".ipsw") {
		return false
	}
	for seg := range strings.SplitSeq(rest, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

// Address reports whether s is an IP address in the form
// netip.Addr.String writes, without a zone.
func Address(s string) bool {
	a, err := netip.ParseAddr(s)
	return err == nil && a.Zone() == "" && a.String() == s
}

// CheckRequest checks a request's fields against their forms, for the
// entry. The order of the requests is the run's to check.
func CheckRequest(entry string, m *downloadv1.Request) error {
	switch k := m.GetKind().(type) {
	case *downloadv1.Request_Restore:
		if entry != EntryRestore {
			return formError("a restore request to the %s entry", entry)
		}
		if !MacOSVersion(k.Restore.GetMacosVersion()) {
			return formError("a macOS version outside its form")
		}
	case *downloadv1.Request_Offset:
		if entry != EntryRestore {
			return formError("an offset to the %s entry", entry)
		}
		if k.Offset.GetOffset() > uint64(MaxImageSize) {
			return formError("an offset of %d, above %d", k.Offset.GetOffset(), MaxImageSize)
		}
	case *downloadv1.Request_Claude:
		if entry != EntryClaude {
			return formError("a Claude Code request to the %s entry", entry)
		}
		return checkClaudeStart(k.Claude)
	default:
		return formError("a request with no kind")
	}
	return nil
}

func checkClaudeStart(c *downloadv1.ClaudeStart) error {
	switch c.GetRun() {
	case downloadv1.ClaudeRun_CLAUDE_RUN_CHANNEL:
		if c.GetVersion() != "" {
			return formError("a channel run with a version")
		}
	case downloadv1.ClaudeRun_CLAUDE_RUN_RELEASE:
		if !ClaudeVersion(c.GetVersion()) {
			return formError("a Claude Code version outside its form")
		}
	case downloadv1.ClaudeRun_CLAUDE_RUN_UNSPECIFIED:
		return formError("a Claude Code run of no kind")
	default:
		return formError("a Claude Code run of kind %d", int32(c.GetRun()))
	}
	return nil
}

// Checker checks the results of one run, in order. The zero Checker
// isn't usable: use NewChecker.
type Checker struct {
	entry   string
	reports int
	entries int
	ended   bool
}

// NewChecker returns a Checker for a run of the entry, or nil for an
// unknown entry.
func NewChecker(entry string) *Checker {
	if Hosts(entry) == nil {
		return nil
	}
	return &Checker{entry: entry}
}

// Check checks one result: each field against its form, at most one
// RestoreEntry and only from the restore entry, at most MaxReports
// reports, and nothing after the End. A refusal is a *FormError.
func (c *Checker) Check(m *downloadv1.Result) error {
	if c.ended {
		return formError("a record after the end of the run")
	}
	switch k := m.GetKind().(type) {
	case *downloadv1.Result_Entry:
		return c.checkEntry(k.Entry)
	case *downloadv1.Result_Report:
		c.reports++
		if c.reports > MaxReports {
			return formError("request report %d, above %d", c.reports, MaxReports)
		}
		return c.checkReport(k.Report)
	case *downloadv1.Result_End:
		c.ended = true
		if !Known[Rule(k.End.GetRule())] {
			return formError("an end with an unknown rule")
		}
		return nil
	}
	return formError("a result with no kind")
}

func (c *Checker) checkEntry(e *downloadv1.RestoreEntry) error {
	c.entries++
	switch {
	case c.entry != EntryRestore:
		return formError("a restore entry from the %s entry", c.entry)
	case c.entries > 1:
		return formError("a second restore entry")
	case !MacOSVersion(e.GetMacosVersion()):
		return formError("the entry's macOS version is outside its form")
	case !Build(e.GetBuild()):
		return formError("the entry's build is outside its form")
	case !ImageURL(e.GetUrl()):
		return formError("the entry's URL is outside its form")
	case !SHA1(e.GetSha1()):
		return formError("the entry's SHA-1 is outside its form")
	case !Size(e.GetSize()):
		return formError("the entry's size of %d is outside 1 to %d", e.GetSize(), MaxImageSize)
	}
	return nil
}

func (c *Checker) checkReport(r *downloadv1.RequestReport) error {
	if err := checkReportFields(r); err != nil {
		return err
	}
	if r.GetHost() == "" && r.GetPath() == "" {
		// A request refused before a connection, because its URL was
		// outside the entry: nothing about it fits the forms.
		if r.GetRule() == "" || r.GetAddress() != "" || r.GetStatus() != 0 {
			return formError("a report with no host and no path that isn't a refusal before a connection")
		}
		return nil
	}
	if !HostPath(c.entry, r.GetHost(), r.GetPath()) {
		return formError("a report whose host and path aren't the entry's")
	}
	return nil
}

// checkReportFields checks a report's fields other than its host and
// path against their forms.
func checkReportFields(r *downloadv1.RequestReport) error {
	rule := r.GetRule()
	switch {
	case rule != "" && !Known[Rule(rule)]:
		return formError("a report with an unknown rule")
	case r.GetMethod() != "GET" && r.GetMethod() != "HEAD":
		return formError("a report with a method other than GET or HEAD")
	case r.GetStatus() != 0 && !statusForm.MatchString(strconv.FormatUint(uint64(r.GetStatus()), 10)):
		return formError("a report with status %d", r.GetStatus())
	case r.GetStatus() == 0 && rule == "":
		return formError("a report with neither a status nor a rule")
	case r.GetAddress() != "" && !Address(r.GetAddress()):
		return formError("a report with an address outside its form")
	case r.GetBytes() > uint64(MaxImageSize):
		return formError("a report of %d bytes, above %d", r.GetBytes(), MaxImageSize)
	}
	return nil
}

// HostPath reports whether the path is one the entry fetches from the
// host.
func HostPath(entry, host, path string) bool {
	switch {
	case entry == EntryRestore && host == HostCatalog:
		return path == CatalogPath
	case entry == EntryRestore && host == HostImages:
		return ImagePath(path)
	case entry == EntryClaude && host == HostClaude:
		return ClaudePath(path)
	}
	return false
}

// ClaudePath reports whether p is the channel file's path, or the path
// of one file of a release with a version in its form.
func ClaudePath(p string) bool {
	if p == ClaudeChannelPath {
		return true
	}
	rest, ok := strings.CutPrefix(p, claudePrefix)
	if !ok {
		return false
	}
	version, file, ok := strings.Cut(rest, "/")
	if !ok || !ClaudeVersion(version) {
		return false
	}
	return file == ClaudeManifest || file == ClaudeSignature || file == ClaudeBinary
}
