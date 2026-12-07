// Package modelcred answers wb-hostd's placeholder messages on
// wb-proxyd's control channel (S09-05-credentials, "Model credential",
// S04-08-records-and-bounds, "Placeholder records"). It fetches the
// model credential's bindings from the secret store, resolves the kind
// from the item that exists, has internal/proxyd/placeholder draw, keep
// and check the VM's placeholders, and builds the PlaceholderRecord or
// PlaceholderUnavailable that internal/proxyd/handoff sends.
//
// It serves SEC04-no-guest-secrets and SEC12-least-privilege: only a
// placeholder leaves it. No credential byte and no HMAC goes into a
// message, a log record, an audit event or an error. The values are
// fetched for one message and zeroed when its work ends
// (S15-03-access-rules, rule 3).
package modelcred

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/secretstore"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/handoff"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/placeholder"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/storeitem"
)

// Binding is one kind of model credential: the binding that holds it and
// the kind a PlaceholderRecord names. wb-proxyd's main builds them from
// internal/agent's CredentialBindings, so this package doesn't import
// the agent.
type Binding struct {
	Name string
	Kind egressv1.CredentialKind
}

// Event is a handed-back set with discarded placeholders, for the
// audit log: a Device Config State Change (5019) that names the VM and
// the binding, with the rule placeholder.RuleInvalid
// (S09-05-credentials, "Checked when handed back"; SEC10-audit). It has
// the count of each check, never a placeholder.
type Event struct {
	VM        string
	Binding   string
	Rule      string
	Form      int
	Substring int
	// Fresh says a fresh placeholder was drawn and sent as a record.
	Fresh bool
}

// Audit takes the events. It returns promptly.
type Audit interface {
	PlaceholderInvalid(ctx context.Context, e Event)
}

// Config is what New needs.
type Config struct {
	// Store is wb-proxyd's secret store, opened for
	// storeitem.ProgramProxyd.
	Store secretstore.Store
	// Book keeps the placeholders.
	Book *placeholder.Book
	// Bindings are the model credential's bindings, one per kind. Each
	// name is a storeitem part, and no two share a name or a kind.
	Bindings []Binding
	// Audit takes the 5019 events, or is nil until the event channel
	// carries them. The log record of each discard stays either way.
	Audit Audit
	// Log is the logger; nil means slog.Default().
	Log *slog.Logger
}

// Handler implements handoff.Placeholders.
type Handler struct {
	store    secretstore.Store
	book     *placeholder.Book
	bindings []binding
	audit    Audit
	log      *slog.Logger
}

// binding is a Binding with its store item.
type binding struct {
	Binding
	item storeitem.Name
}

var _ handoff.Placeholders = (*Handler)(nil)

// New checks cfg and makes a Handler.
func New(cfg Config) (*Handler, error) {
	if cfg.Store == nil || cfg.Book == nil {
		return nil, errors.New("modelcred: a Store and a Book are required")
	}
	if len(cfg.Bindings) == 0 {
		return nil, errors.New("modelcred: no binding")
	}
	// Each answer's StoreFetched names a fetch of every binding, and the
	// message takes at most egressmsg.MaxStoreFetches (control.proto).
	if len(cfg.Bindings) > egressmsg.MaxStoreFetches {
		return nil, fmt.Errorf("modelcred: %d bindings, a StoreFetched takes at most %d", len(cfg.Bindings), egressmsg.MaxStoreFetches)
	}
	h := &Handler{store: cfg.Store, book: cfg.Book, audit: cfg.Audit, log: cfg.Log}
	if h.log == nil {
		h.log = slog.Default()
	}
	names := map[string]bool{}
	kinds := map[egressv1.CredentialKind]bool{}
	for _, b := range cfg.Bindings {
		item, err := storeitem.Parse(storeitem.Prefix + "binding/" + b.Name)
		if err != nil {
			return nil, fmt.Errorf("modelcred: binding %q: %w", b.Name, err)
		}
		if names[b.Name] || kinds[b.Kind] || !egressmsg.KnownKind(b.Kind) {
			return nil, fmt.Errorf("modelcred: binding %q: a repeated name or kind, or an unknown kind", b.Name)
		}
		names[b.Name], kinds[b.Kind] = true, true
		h.bindings = append(h.bindings, binding{Binding: b, item: item})
	}
	return h, nil
}

// Known says name is a binding of the model credential.
func (h *Handler) Known(name string) bool {
	_, ok := h.known(name)
	return ok
}

// known returns the binding named name.
func (h *Handler) known(name string) (binding, bool) {
	for _, b := range h.bindings {
		if b.Name == name {
			return b, true
		}
	}
	return binding{}, false
}

// refuse answers a message that names a binding that isn't the model
// credential's. wb-hostd only asks for those, so the receiver ends the
// channel (control.proto).
func refuse(name string) handoff.PlaceholderAnswer {
	return handoff.PlaceholderAnswer{Err: fmt.Errorf("modelcred: %q isn't a binding of the model credential", name)}
}

// unavailable is a PlaceholderUnavailable answer.
func unavailable(vm, name, rule string) *egressv1.ProxydToHostd {
	return &egressv1.ProxydToHostd{Kind: &egressv1.ProxydToHostd_PlaceholderUnavailable{
		PlaceholderUnavailable: &egressv1.PlaceholderUnavailable{Vm: vm, Binding: name, Rule: rule},
	}}
}

// record is a PlaceholderRecord answer.
func record(vm string, b binding, p string) *egressv1.ProxydToHostd {
	return &egressv1.ProxydToHostd{Kind: &egressv1.ProxydToHostd_PlaceholderRecord{
		PlaceholderRecord: &egressv1.PlaceholderRecord{Vm: vm, Binding: b.Name, Kind: b.Kind, Placeholder: p},
	}}
}
