package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostversion"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/releasecheck"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/releasecheck/record"
)

// requestTimeout bounds the wait for the requested version after the
// version exchange (SEC13-bounded-resources). wb-hostd writes it at
// once.
const requestTimeout = 30 * time.Second

// serve runs the one check: the version exchange, the request, the
// check and the record. It reports whether it wrote a pass record. Each
// outcome is logged with its rule.
func serve(ctx context.Context, log *slog.Logger, fds *descriptors, policy *releasecheck.Policy, own string) bool {
	// S04-08-records-and-bounds, "Between host processes": the first
	// message each way is the version record. Exchange logs its refusal.
	if _, err := hostversion.Exchange(ctx, log, fds.result, own); err != nil {
		return false
	}
	if err := fds.result.SetReadDeadline(time.Now().Add(requestTimeout)); err != nil {
		return writeResult(log, fds, "", releasecheck.Result{
			Record: record.Record{Rule: record.RuleRequestInvalid},
			Detail: "set the request deadline: " + err.Error(),
		})
	}
	requested, err := record.ReadRequest(fds.result)
	if err != nil {
		return writeResult(log, fds, "", releasecheck.Result{
			Record: record.Record{Rule: record.RuleRequestInvalid},
			Detail: err.Error(),
		})
	}
	res := policy.Check(releasecheck.Inputs{
		Requested: requested,
		Manifest:  fromStart(fds.manifest),
		Signature: fromStart(fds.signature),
		Binary:    fromStart(fds.bin),
	})
	return writeResult(log, fds, requested, res)
}

// writeResult logs the check's decision with its rule, and writes the
// record. It reports whether it wrote a pass record.
func writeResult(log *slog.Logger, fds *descriptors, requested string, res releasecheck.Result) bool {
	rule, decision, level := res.Record.Rule, "refuse", slog.LevelError
	if res.Record.Pass {
		rule, decision, level = record.RuleChecked, "pass", slog.LevelInfo
	}
	attrs := []slog.Attr{
		slog.String("rule", string(rule)), slog.String("decision", decision),
		slog.String("requested", requested),
	}
	if res.Detail != "" {
		attrs = append(attrs, slog.String("reason", res.Detail))
	}
	log.LogAttrs(context.Background(), level, "claude release check", attrs...)
	if err := record.WriteRecord(fds.result, res.Record); err != nil {
		log.LogAttrs(context.Background(), slog.LevelError, "wb-release-check record not written",
			slog.String("rule", string(record.RuleRecordFailed)), slog.String("decision", "abandon"),
			slog.String("reason", err.Error()))
		return false
	}
	return res.Record.Pass
}
