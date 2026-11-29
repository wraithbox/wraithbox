package download

import (
	"context"
	"errors"
	"net/url"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/download/catalog"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/download/record"
	downloadv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/download/v1"
)

// The bounds of the Claude Code entry's files (S17-04-restore-and-release,
// "The version" and "The fetch").
const (
	maxChannel   = 64
	maxManifest  = 1 << 20
	maxSignature = 64 << 10
)

// restore runs the restore entry (S17-04-restore-and-release, "The
// restore image").
func (s *server) restore(ctx context.Context) *Failure {
	if len(s.cfg.Files) != 1 {
		return fail(record.RuleDescriptorInvalid, "%d output descriptors, and the restore entry takes 1", len(s.cfg.Files))
	}
	m, fl := s.next(ctx)
	if fl != nil {
		return fl
	}
	start := m.GetRestore()
	if start == nil {
		return fail(record.RuleRequestInvalid, "the first request isn't the macOS version")
	}
	img, fl := s.pick(ctx, start.GetMacosVersion())
	if fl != nil {
		return fl
	}
	u, err := url.Parse(img.URL)
	if err != nil || !record.ImageURL(img.URL) {
		return fail(record.RuleCatalogInvalid, "the image's URL is outside its form")
	}
	size, fl := s.f.head(ctx, u)
	if fl != nil {
		return fl
	}
	entry := &downloadv1.RestoreEntry{
		MacosVersion: img.Version, Build: img.Build, Url: img.URL, Sha1: img.SHA1,
		Size: uint64(size), //nolint:gosec // head keeps size to 1..record.MaxImageSize
	}
	if err := s.rw.write(&downloadv1.Result{Kind: &downloadv1.Result_Entry{Entry: entry}}); err != nil {
		return writeFailure("the entry", err)
	}
	offset, fl := s.offset(ctx, size)
	if fl != nil || offset == size {
		// At the size, the partial file already holds the whole image.
		return fl
	}
	return s.f.getImage(ctx, u, offset, size, s.cfg.Files[0])
}

// pick fetches and parses the catalog, and picks the newest restore
// image not newer than the host's macOS.
func (s *server) pick(ctx context.Context, host string) (catalog.Image, *Failure) {
	u := &url.URL{Scheme: "https", Host: record.HostCatalog, Path: record.CatalogPath}
	body, fl := s.f.getBytes(ctx, u, catalog.MaxSize)
	if fl != nil {
		return catalog.Image{}, fl
	}
	images, err := catalog.Parse(body, s.cfg.Log)
	if err != nil {
		// The error can quote the catalog's text: it is bounded and
		// escaped (SEC13-bounded-resources).
		return catalog.Image{}, fail(record.RuleCatalogInvalid, "%s", serverText(err.Error()))
	}
	img, err := catalog.Pick(images, host)
	if errors.Is(err, catalog.ErrNoImage) {
		return catalog.Image{}, fail(record.RuleNoRestoreImage, "no restore image at or below macOS %s", host)
	}
	if err != nil {
		return catalog.Image{}, fail(record.RuleCatalogInvalid, "%s", serverText(err.Error()))
	}
	s.cfg.Log.Info("restore image picked", "rule", string(record.RuleDone), "decision", "allow",
		"macos_version", img.Version, "build", img.Build, "host_version", host)
	return img, nil
}

// offset reads wb-hostd's offset, and checks it against the size and
// against the partial file's size from fstat.
func (s *server) offset(ctx context.Context, size int64) (int64, *Failure) {
	m, fl := s.next(ctx)
	if fl != nil {
		return 0, fl
	}
	if m.GetOffset() == nil {
		return 0, fail(record.RuleRequestInvalid, "the second request isn't the offset")
	}
	offset := int64(m.GetOffset().GetOffset()) //nolint:gosec // record.CheckRequest keeps it to record.MaxImageSize
	if offset > size {
		return 0, fail(record.RuleRequestInvalid, "an offset of %d, above the size of %d", offset, size)
	}
	info, err := s.cfg.Files[0].Stat()
	if err != nil {
		return 0, fail(record.RuleDescriptorInvalid, "fstat of the partial file: %v", err)
	}
	if info.Size() != offset {
		return 0, fail(record.RuleRequestInvalid, "an offset of %d, and the partial file holds %d bytes", offset, info.Size())
	}
	return offset, nil
}

// claude runs the Claude Code entry: the channel file, or one release
// (S17-04-restore-and-release, "A Claude Code release").
func (s *server) claude(ctx context.Context) *Failure {
	m, fl := s.next(ctx)
	if fl != nil {
		return fl
	}
	start := m.GetClaude()
	if start == nil {
		return fail(record.RuleRequestInvalid, "the request isn't a Claude Code run")
	}
	if fl := s.emptyOutputs(); fl != nil {
		return fl
	}
	if start.GetRun() == downloadv1.ClaudeRun_CLAUDE_RUN_CHANNEL {
		return s.channel(ctx)
	}
	return s.release(ctx, start.GetVersion())
}

// emptyOutputs refuses a Claude Code output that already holds bytes,
// with download-descriptor-invalid. The files are written from offset
// 0, so what a shorter file left past its end would stay
// (S17-03-downloads, "Start interface").
func (s *server) emptyOutputs() *Failure {
	for i, f := range s.cfg.Files {
		info, err := f.Stat()
		if err != nil {
			return fail(record.RuleDescriptorInvalid, "output %d: %v", i+1, err)
		}
		if info.Size() != 0 {
			return fail(record.RuleDescriptorInvalid, "output %d holds %d bytes, and a Claude Code output starts empty", i+1, info.Size())
		}
	}
	return nil
}

func (s *server) channel(ctx context.Context) *Failure {
	if len(s.cfg.Files) != 1 {
		return fail(record.RuleDescriptorInvalid, "%d output descriptors, and a channel run takes 1", len(s.cfg.Files))
	}
	u := &url.URL{Scheme: "https", Host: record.HostClaude, Path: record.ClaudeChannelPath}
	return s.f.getFile(ctx, u, maxChannel, s.f.limits.short, s.cfg.Files[0])
}

func (s *server) release(ctx context.Context, version string) *Failure {
	if len(s.cfg.Files) != 3 {
		return fail(record.RuleDescriptorInvalid, "%d output descriptors, and a release run takes 3", len(s.cfg.Files))
	}
	steps := []struct {
		file     string
		limit    int64
		deadline bool
	}{
		{record.ClaudeManifest, maxManifest, false},
		{record.ClaudeSignature, maxSignature, false},
		{record.ClaudeBinary, record.ClaudeFileLimit, true},
	}
	for i, st := range steps {
		u := &url.URL{Scheme: "https", Host: record.HostClaude, Path: record.ClaudeReleasePath(version, st.file)}
		deadline := s.f.limits.short
		if st.deadline {
			deadline = s.f.limits.binary
		}
		if fl := s.f.getFile(ctx, u, st.limit, deadline, s.cfg.Files[i]); fl != nil {
			return fl
		}
	}
	return nil
}

// writeFailure names a result that can't be written by its cause.
func writeFailure(what string, err error) *Failure {
	if _, ok := errors.AsType[*record.FormError](err); ok {
		return fail(record.RuleRecordForm, "%s: %v", what, err)
	}
	return fail(record.RuleResultWrite, "%s: %v", what, err)
}
