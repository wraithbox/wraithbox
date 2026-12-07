package egressmsg

import (
	"fmt"

	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/storeitem"
)

// The rules of a PlaceholderUnavailable (control.proto,
// S09-05-credentials, "Model credential"). wb-proxyd sends them and
// wb-hostd refuses or holds the session start with them, so both take
// them from here.
const (
	// RulePlaceholderStoreLocked: the secret store is locked, and the
	// session start waits for the unlock (S15-03-access-rules, rule 7).
	RulePlaceholderStoreLocked = string(storeitem.RuleLocked)
	// RulePlaceholderStoreReadFailed: the binding's fetch failed.
	RulePlaceholderStoreReadFailed = string(storeitem.RuleReadFailed)
	// RuleModelCredentialMissing: neither binding of the model credential
	// holds an item.
	RuleModelCredentialMissing = "model-credential-missing" //nolint:gosec // G101: the name of a rule, not a credential
	// RuleModelCredentialAmbiguous: both bindings of the model credential
	// hold an item, so its kind isn't known.
	RuleModelCredentialAmbiguous = "model-credential-ambiguous" //nolint:gosec // G101: the name of a rule, not a credential
	// RulePlaceholderDrawFailed: the draw failed. The credential is
	// empty, every draw overlapped it, or the random source failed.
	RulePlaceholderDrawFailed = "placeholder-draw-failed"
)

// unavailableRules are the rules a PlaceholderUnavailable may name.
var unavailableRules = map[string]bool{
	RulePlaceholderStoreLocked:     true,
	RulePlaceholderStoreReadFailed: true,
	RuleModelCredentialMissing:     true,
	RuleModelCredentialAmbiguous:   true,
	RulePlaceholderDrawFailed:      true,
}

// The bounds of a placeholder (S09-05-credentials, "Checked when handed
// back", "Random", "Shape").
const (
	// MinPlaceholderRandom is the fewest random letters and digits of a
	// placeholder. 32 of 62 characters hold about 190 bits.
	MinPlaceholderRandom = 32
	// MaxPlaceholder is the longest placeholder, the cap fixed in code.
	MaxPlaceholder = 256
)

// The model credential prefix a placeholder keeps (S09-05-credentials,
// "Shape"): modelPrefixHead, then 1 to maxPrefixTag lowercase letters or
// digits, then '-'.
const (
	modelPrefixHead = "sk-ant-"
	maxPrefixTag    = 8
)

// PrefixLen returns the length of the model credential prefix s starts
// with, `sk-ant-`, 1 to 8 lowercase letters or digits, and `-`, or 0
// when it starts with none (S09-05-credentials, "Shape"). It takes a
// credential as []byte and a placeholder as string.
func PrefixLen[T ~string | ~[]byte](s T) int {
	head := len(modelPrefixHead)
	if len(s) < head+2 || string(s[:head]) != modelPrefixHead {
		return 0
	}
	for i := head; i < len(s) && i <= head+maxPrefixTag; i++ {
		c := s[i]
		switch {
		case c == '-' && i > head:
			return i + 1
		case (c < 'a' || c > 'z') && (c < '0' || c > '9'):
			return 0
		}
	}
	return 0
}

// IsAlnum reports whether c is an ASCII letter or digit, a character of
// a placeholder's random part.
func IsAlnum(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

// ValidPlaceholder reports whether s has the form of a placeholder
// (S09-05-credentials, "Checked when handed back"): 32 to 256
// characters, either letters and digits only, or the model credential
// prefix (PrefixLen) followed by at least 32 letters and digits.
// wb-hostd checks a PlaceholderRecord with it (S04-08-records-and-bounds,
// "Placeholder records"), and wb-proxyd each placeholder handed back.
func ValidPlaceholder(s string) bool {
	if len(s) < MinPlaceholderRandom || len(s) > MaxPlaceholder {
		return false
	}
	rest := s[PrefixLen(s):]
	if len(rest) < MinPlaceholderRandom {
		return false
	}
	for i := range len(rest) {
		if !IsAlnum(rest[i]) {
			return false
		}
	}
	return true
}

// KnownKind reports whether k is a kind of model credential this build
// knows: not CREDENTIAL_KIND_UNSPECIFIED, and not a value of a newer
// build.
func KnownKind(k egressv1.CredentialKind) bool {
	return k == egressv1.CredentialKind_CREDENTIAL_KIND_OAUTH_TOKEN || k == egressv1.CredentialKind_CREDENTIAL_KIND_API_KEY
}

// bindingName checks a binding name field: a part of the item name
// `binding/<name>` (storeitem.ValidPart).
func bindingName(field, s string) *Refusal {
	if !storeitem.ValidPart(s) {
		return refuse(CheckMessageForm, field, fmt.Sprintf("isn't 1 to %d characters of a-z, 0-9 and -", storeitem.MaxPart))
	}
	return nil
}

// vmBinding checks the fields every placeholder message shares, a VM
// slot and a binding name, and that it carries no descriptor.
func vmBinding(kind, vm, binding string, hasFD bool) *Refusal {
	if r := descriptors(kind, false, hasFD); r != nil {
		return r
	}
	if _, r := VM(kind+".vm", vm); r != nil {
		return r
	}
	return bindingName(kind+".binding", binding)
}

func placeholderRequest(m *egressv1.PlaceholderRequest, hasFD bool) *Refusal {
	return vmBinding("placeholder_request", m.GetVm(), m.GetBinding(), hasFD)
}

// placeholderSet checks a PlaceholderSet: its VM and binding, and at
// least one placeholder. The form of each placeholder, the substring
// check and the cap of 8 are wb-proxyd's checks
// (internal/proxyd/placeholder), so a placeholder that fails is
// discarded and replaced, and doesn't end the channel.
func placeholderSet(m *egressv1.PlaceholderSet, hasFD bool) *Refusal {
	if r := vmBinding("placeholder_set", m.GetVm(), m.GetBinding(), hasFD); r != nil {
		return r
	}
	if len(m.GetPlaceholders()) == 0 {
		return refuse(CheckMessageForm, "placeholder_set.placeholders", "holds none, the message takes at least 1")
	}
	return nil
}

// placeholderRecord checks a PlaceholderRecord: its VM and binding, a
// known kind, and a placeholder of ValidPlaceholder's form. A record of
// another form is a malformed record (S04-08-records-and-bounds,
// "Placeholder records"). Whether wb-hostd asked for it is wb-hostd's
// check. The refusal never holds the placeholder.
func placeholderRecord(m *egressv1.PlaceholderRecord, hasFD bool) *Refusal {
	if r := vmBinding("placeholder_record", m.GetVm(), m.GetBinding(), hasFD); r != nil {
		return r
	}
	if !KnownKind(m.GetKind()) {
		return refuse(CheckMessageForm, "placeholder_record.kind", "isn't a kind of model credential")
	}
	if !ValidPlaceholder(m.GetPlaceholder()) {
		return refuse(CheckMessageForm, "placeholder_record.placeholder", fmt.Sprintf("of %d bytes isn't of the placeholder form", len(m.GetPlaceholder())))
	}
	return nil
}

// placeholderUnavailable checks a PlaceholderUnavailable: its VM and
// binding, and one of unavailableRules.
func placeholderUnavailable(m *egressv1.PlaceholderUnavailable, hasFD bool) *Refusal {
	if r := vmBinding("placeholder_unavailable", m.GetVm(), m.GetBinding(), hasFD); r != nil {
		return r
	}
	if !unavailableRules[m.GetRule()] {
		return refuse(CheckMessageForm, "placeholder_unavailable.rule", "isn't a rule of an unavailable placeholder")
	}
	return nil
}

// RuleStoreItemNotFound: a StoreFetch of an item the store doesn't
// have.
const RuleStoreItemNotFound = string(storeitem.RuleNotFound)

// refusedFetchRules are the rules of a fetch the secret store's own
// checks refused before the backend ran (S15-02-secret-store,
// S15-03-access-rules, rule 1). Each is a storeitem.Rule, a closed set
// that never holds a value.
var refusedFetchRules = map[string]bool{
	string(storeitem.RuleDialogsOn):        true,
	string(storeitem.RuleNeedsTeam):        true,
	string(storeitem.RuleProgramMismatch):  true,
	string(storeitem.RuleGroupMismatch):    true,
	string(storeitem.RuleAccessUndeclared): true,
	string(storeitem.RuleShimMissing):      true,
}

// FetchRefused reports whether rule is that of a fetch the secret
// store's own checks refused.
func FetchRefused(rule string) bool { return refusedFetchRules[rule] }

// fetchRules are the rules a StoreFetch may name: "" for a value read,
// or why none was.
var fetchRules = map[string]bool{
	"":                             true,
	RuleStoreItemNotFound:          true,
	RulePlaceholderStoreLocked:     true,
	RulePlaceholderStoreReadFailed: true,
}

// RuleStoreItemRead is the rule of a fetch that read the value, which a
// StoreFetch sends as "".
const RuleStoreItemRead = "store-item-read"

// The decisions FetchOutcome returns.
const (
	FetchAccept = "accept"
	FetchRefuse = "refuse"
	FetchFail   = "fail"
)

// FetchOutcome returns the rule a StoreFetch's rule is logged and
// audited with, and the decision. Only a value read and an item the
// store doesn't have are FetchAccept: the store answered. A rule of
// refusedFetchRules is FetchRefuse, and any other rule FetchFail, so a
// rule this list doesn't know is never taken for a read.
func FetchOutcome(rule string) (string, string) {
	switch {
	case rule == "":
		return RuleStoreItemRead, FetchAccept
	case rule == RuleStoreItemNotFound:
		return rule, FetchAccept
	case refusedFetchRules[rule]:
		return rule, FetchRefuse
	default:
		return rule, FetchFail
	}
}

// MaxStoreFetches is the most fetches one StoreFetched names
// (control.proto).
const MaxStoreFetches = 8

// storeFetched checks a StoreFetched: its VM, and 1 to MaxStoreFetches
// fetches, each of a binding name no other fetch names, with one of
// fetchRules or refusedFetchRules. Whether wb-hostd sent a placeholder message of that VM is
// wb-hostd's check.
func storeFetched(m *egressv1.StoreFetched, hasFD bool) *Refusal {
	if r := descriptors("store_fetched", false, hasFD); r != nil {
		return r
	}
	if _, r := VM("store_fetched.vm", m.GetVm()); r != nil {
		return r
	}
	fs := m.GetFetches()
	if len(fs) == 0 || len(fs) > MaxStoreFetches {
		return refuse(CheckMessageForm, "store_fetched.fetches", fmt.Sprintf("holds %d, the message takes 1 to %d", len(fs), MaxStoreFetches))
	}
	seen := make(map[string]bool, len(fs))
	for _, f := range fs {
		if r := bindingName("store_fetched.fetches.binding", f.GetBinding()); r != nil {
			return r
		}
		if seen[f.GetBinding()] {
			return refuse(CheckMessageForm, "store_fetched.fetches.binding", "names a binding twice")
		}
		seen[f.GetBinding()] = true
		if !fetchRules[f.GetRule()] && !refusedFetchRules[f.GetRule()] {
			return refuse(CheckMessageForm, "store_fetched.fetches.rule", "isn't a rule of a store fetch")
		}
	}
	return nil
}
