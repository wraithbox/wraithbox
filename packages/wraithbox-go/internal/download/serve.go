package download

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"sync"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/download/record"
	downloadv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/download/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostversion"
)

// File is an output descriptor of a run.
type File interface {
	io.WriterAt
	Stat() (fs.FileInfo, error)
}

// Config is one run of wb-download.
type Config struct {
	// Entry is record.EntryRestore or record.EntryClaude.
	Entry string
	// Own is this build's version, for the version records.
	Own string
	Log *slog.Logger
	// Requests is the request pipe, descriptor 3, and Results the result
	// pipe, descriptor 4.
	Requests io.Reader
	Results  io.Writer
	// Files are the output descriptors from 5 on: the partial restore
	// image for the restore entry, the channel file for a channel run,
	// and the manifest, the signature and the binary for a release run.
	Files []File

	// tune changes the run's Fetcher after NewFetcher made it. Only
	// tests in this package set it.
	tune func(*Fetcher)
}

// requestsOf is how many requests each entry takes after the version
// record: the macOS version and the offset, or the run.
func requestsOf(entry string) int {
	if entry == record.EntryRestore {
		return 2
	}
	return 1
}

// Serve runs one download: it exchanges version records with wb-hostd,
// runs the entry, and writes the End record. It returns nil when the
// run fetched what it should, and otherwise the failure that ended it,
// which is logged with its rule and, when the versions matched, in the
// End record.
func Serve(ctx context.Context, cfg Config) *Failure {
	s := &server{cfg: cfg, rw: &resultWriter{w: cfg.Results, c: record.NewChecker(cfg.Entry)}}
	if s.rw.c == nil {
		return s.logEnd(fail(record.RuleEntryUnknown, "no entry %q", cfg.Entry))
	}
	if err := record.WriteFrame(cfg.Results, hostversion.Record(cfg.Own)); err != nil {
		return s.logEnd(fail(record.RuleResultWrite, "the version record: %v", err))
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	s.q = readRequests(ctx, cancel, cfg.Requests, cfg.Entry)
	if fl := s.versions(ctx); fl != nil {
		// The peer is of another build, or none: no End record.
		return s.logEnd(fl)
	}
	s.f = NewFetcher(cfg.Entry, cfg.Log, s.rw.report)
	if cfg.tune != nil {
		cfg.tune(s.f)
	}
	var fl *Failure
	switch cfg.Entry {
	case record.EntryRestore:
		fl = s.restore(ctx)
	case record.EntryClaude:
		fl = s.claude(ctx)
	}
	rule := record.RuleDone
	if fl != nil {
		rule = fl.Rule
	}
	end := &downloadv1.Result{Kind: &downloadv1.Result_End{End: &downloadv1.End{Rule: string(rule)}}}
	if err := s.rw.write(end); err != nil {
		_ = s.logEnd(fl)
		return s.logEnd(fail(record.RuleResultWrite, "the end record: %v", err))
	}
	return s.logEnd(fl)
}

// server is the state of one run.
type server struct {
	cfg Config
	rw  *resultWriter
	q   *requests
	f   *Fetcher
}

// versions checks wb-hostd's version record, the first record on the
// request pipe, within hostversion.Timeout (S04-08-records-and-bounds,
// "Between host processes").
//
// The reader hands the version record on before it cancels the run, on
// end of file or a bad frame right behind it. So a cancel looks once
// more for a record already read, and when there is one, the run goes
// on to end with the cancel's rule in an End record.
func (s *server) versions(ctx context.Context) *Failure {
	timer := time.NewTimer(hostversion.Timeout)
	defer timer.Stop()
	select {
	case rec := <-s.q.version:
		return s.checkVersion(rec)
	case <-timer.C:
		return versionFailure(hostversion.RecordTimeout(s.cfg.Log, s.cfg.Own, errors.New("no record on the request pipe")))
	case <-ctx.Done():
		select {
		case rec := <-s.q.version:
			return s.checkVersion(rec)
		default:
			return causeOf(ctx)
		}
	}
}

// checkVersion checks wb-hostd's version record against the own one.
func (s *server) checkVersion(rec []byte) *Failure {
	if _, err := hostversion.CheckRecord(s.cfg.Log, s.cfg.Own, rec); err != nil {
		return versionFailure(err)
	}
	return nil
}

// versionFailure names a refusal of hostversion by its rule. The rule
// is logged only: no record is written to a peer of another build.
func versionFailure(err error) *Failure {
	if r, ok := errors.AsType[*hostversion.Refusal](err); ok {
		return &Failure{Rule: record.Rule(r.Rule), Detail: err.Error()}
	}
	return &Failure{Rule: hostversion.RuleMalformed, Detail: err.Error()}
}

// logEnd logs the end of the run with its rule, and returns fl.
func (s *server) logEnd(fl *Failure) *Failure {
	if fl == nil {
		s.cfg.Log.Info("download run ended", "rule", string(record.RuleDone), "decision", "allow", "entry", s.cfg.Entry)
		return nil
	}
	s.cfg.Log.Error("download run failed", "rule", string(fl.Rule), "decision", "refuse", "reason", fl.Detail, "entry", s.cfg.Entry)
	return fl
}

// causeOf is the failure that cancelled ctx.
func causeOf(ctx context.Context) *Failure {
	if fl, ok := errors.AsType[*Failure](context.Cause(ctx)); ok {
		return fl
	}
	return fail(record.RuleCancelled, "the run was cancelled: %v", context.Cause(ctx))
}

// next waits for the next request.
func (s *server) next(ctx context.Context) (*downloadv1.Request, *Failure) {
	select {
	case m := <-s.q.next:
		return m, nil
	case <-ctx.Done():
		return nil, causeOf(ctx)
	}
}

// requests reads the request pipe on its own goroutine, so that end of
// file stops the run at any step with download-cancelled
// (S17-03-downloads, "Deadlines").
type requests struct {
	version chan []byte
	next    chan *downloadv1.Request
}

// readRequests starts the reader of the request pipe. It hands on the
// version record and then each request in its form, and cancels the run
// on end of file, on a record outside its form, and on a request beyond
// the entry's.
func readRequests(ctx context.Context, cancel context.CancelCauseFunc, r io.Reader, entry string) *requests {
	q := &requests{version: make(chan []byte, 1), next: make(chan *downloadv1.Request)}
	go func() {
		rec, err := record.ReadFrame(r)
		if err != nil {
			cancel(readFailure(err))
			return
		}
		q.version <- rec
		for i := 0; ; i++ {
			m, fl := readRequest(r, entry, i)
			if fl != nil {
				cancel(fl)
				return
			}
			select {
			case q.next <- m:
			case <-ctx.Done():
				return
			}
		}
	}()
	return q
}

// readRequest reads the request at index i, and checks its form.
func readRequest(r io.Reader, entry string, i int) (*downloadv1.Request, *Failure) {
	rec, err := record.ReadFrame(r)
	if err != nil {
		return nil, readFailure(err)
	}
	if i >= requestsOf(entry) {
		return nil, fail(record.RuleRequestInvalid, "request %d, and the %s entry takes %d", i+1, entry, requestsOf(entry))
	}
	m, err := record.DecodeRequest(rec)
	if err == nil {
		err = record.CheckRequest(entry, m)
	}
	if err != nil {
		return nil, fail(record.RuleRecordForm, "request %d: %v", i+1, err)
	}
	return m, nil
}

func readFailure(err error) *Failure {
	_, form := errors.AsType[*record.FormError](err)
	switch {
	case errors.Is(err, io.EOF):
		return fail(record.RuleCancelled, "end of file on the request pipe")
	case form, errors.Is(err, io.ErrUnexpectedEOF):
		return fail(record.RuleRecordForm, "the request pipe: %v", err)
	}
	return fail(record.RuleCancelled, "the request pipe can't be read: %v", err)
}

// resultWriter checks each result with the run's Checker before it
// writes it (S17-03-downloads, "The result record").
type resultWriter struct {
	mu sync.Mutex
	w  io.Writer
	c  *record.Checker
}

func (rw *resultWriter) write(m *downloadv1.Result) error {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	if err := rw.c.Check(m); err != nil {
		return err
	}
	rec, err := record.Marshal(m)
	if err != nil {
		return err
	}
	if err := record.WriteFrame(rw.w, rec); err != nil {
		return fmt.Errorf("write to the result pipe: %w", err)
	}
	return nil
}

func (rw *resultWriter) report(r *downloadv1.RequestReport) error {
	return rw.write(&downloadv1.Result{Kind: &downloadv1.Result_Report{Report: r}})
}
