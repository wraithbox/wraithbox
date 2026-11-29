// Package record is the contract between wb-hostd and wb-download
// (proto/wraithbox/download/v1): the framing of the records on the two
// pipes, the entries with their hosts, paths and limits, every rule a
// run can end with, and the form checks of S17-03-downloads, "The
// result record". wb-download checks each record before it writes it,
// and wb-hostd checks each record it reads, with the same code. A field
// outside its form, or a 17th request report, ends the run with
// download-record-form on both sides.
//
// Every byte this package reads came from a pipe whose writer may be
// compromised. The decoders and checks never panic, and refuse anything
// outside the form (FuzzResults).
package record

// Rule names the rule behind a decision, for the log and the End record.
type Rule string

// The rules a run reports in a RequestReport or an End
// (S17-03-downloads, S17-04-restore-and-release). Known holds each.
const (
	// RuleDone: the run fetched what its entry fetches. It is the End of
	// every run that succeeded.
	RuleDone Rule = "download-done"

	// RuleArguments: wb-download takes no argument.
	RuleArguments Rule = "download-arguments"
	// RuleEntryUnknown: WB_DOWNLOAD_ENTRY is missing, or neither restore
	// nor claude.
	RuleEntryUnknown Rule = "download-entry-unknown"
	// RuleDescriptorInvalid: a descriptor of the start interface is
	// missing or of the wrong kind, or one beyond it is open.
	RuleDescriptorInvalid Rule = "download-descriptor-invalid"
	// RuleBundleUnknown: the program's real path isn't
	// <bundle>.app/Contents/MacOS/wb-download, so the profile's BUNDLE
	// can't be worked out.
	RuleBundleUnknown Rule = "download-bundle-unknown"
	// RuleFileLimit: the entry's file size limit (RLIMIT_FSIZE) couldn't
	// be set.
	RuleFileLimit Rule = "download-file-limit"
	// RuleRequestInvalid: a request the step doesn't expect, or an
	// offset above the size or not the partial file's size. A run kind
	// that doesn't match the descriptors is RuleDescriptorInvalid.
	RuleRequestInvalid Rule = "download-request-invalid"
	// RuleRecordForm: a record or a field outside its form, or a 17th
	// request report.
	RuleRecordForm Rule = "download-record-form"
	// RuleCancelled: end of file on the request pipe.
	RuleCancelled Rule = "download-cancelled"
	// RuleResultWrite: a record couldn't be written to the result pipe.
	RuleResultWrite Rule = "download-result-write-failed"

	// RuleHostRefused: a URL whose host is outside the entry, or that
	// isn't HTTPS on port 443.
	RuleHostRefused Rule = "download-host-refused"
	// RuleRedirectRefused: a redirect.
	RuleRedirectRefused Rule = "download-redirect-refused"
	// RuleConnectTimeout: no connection, TLS handshake included, within
	// 30 s.
	RuleConnectTimeout Rule = "download-connect-timeout"
	// RuleIdleTimeout: no byte for 60 s.
	RuleIdleTimeout Rule = "download-idle-timeout"
	// RuleDeadline: the whole request took longer than its deadline.
	RuleDeadline Rule = "download-deadline"
	// RuleTLSFailed: the TLS handshake failed, such as on a certificate
	// the system roots don't trust.
	RuleTLSFailed Rule = "download-tls-failed"
	// RuleResponseInvalid: the connection ended or broke before a whole
	// response header arrived, or the header couldn't be parsed.
	RuleResponseInvalid Rule = "download-response-invalid"
	// RuleStatusRefused: a status other than the one the request wants,
	// and not a redirect.
	RuleStatusRefused Rule = "download-status-refused"
	// RuleSizeInvalid: the HEAD's Content-Length is missing or outside
	// the size's form.
	RuleSizeInvalid Rule = "download-size-invalid"
	// RuleCatalogInvalid: the catalog isn't an XML property list of the
	// expected shape, or the picked image's fields are outside their
	// form.
	RuleCatalogInvalid Rule = "download-catalog-invalid"
	// RuleNoRestoreImage: the catalog lists no image for a virtual Mac
	// that isn't newer than the host's macOS.
	RuleNoRestoreImage Rule = "download-no-restore-image"
	// RuleRangeRefused: a response to the image's GET without the status
	// and the Content-Length or Content-Range of S17-04, "The fetch".
	RuleRangeRefused Rule = "download-range-refused"
	// RuleShort: a body shorter than the request wants.
	RuleShort Rule = "download-short"
	// RuleTooLarge: a body larger than the file's bound.
	RuleTooLarge Rule = "download-too-large"
	// RuleWriteFailed: a write to an output descriptor failed, such as
	// past the entry's file size limit.
	RuleWriteFailed Rule = "download-write-failed"

	// The rules of internal/proxyd/upstream's Dialer, which every
	// connection goes through (S07-07-hosts-and-modes, "Upstream
	// address").
	RuleUpstreamAddressRefused Rule = "upstream-address-refused"
	RuleUpstreamResolveFailed  Rule = "upstream-resolve-failed"
	RuleUpstreamConnectFailed  Rule = "upstream-connect-failed"
)

// Known holds every rule a record may name. A record that names another
// is outside its form.
var Known = map[Rule]bool{
	RuleDone: true, RuleArguments: true, RuleEntryUnknown: true,
	RuleDescriptorInvalid: true, RuleBundleUnknown: true, RuleFileLimit: true,
	RuleRequestInvalid: true, RuleRecordForm: true, RuleCancelled: true,
	RuleResultWrite: true, RuleHostRefused: true, RuleRedirectRefused: true,
	RuleConnectTimeout: true, RuleIdleTimeout: true, RuleDeadline: true,
	RuleTLSFailed: true, RuleResponseInvalid: true, RuleStatusRefused: true,
	RuleSizeInvalid: true, RuleCatalogInvalid: true, RuleNoRestoreImage: true,
	RuleRangeRefused: true, RuleShort: true, RuleTooLarge: true,
	RuleWriteFailed: true, RuleUpstreamAddressRefused: true,
	RuleUpstreamResolveFailed: true, RuleUpstreamConnectFailed: true,
}
