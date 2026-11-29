package download

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/download/record"
	downloadv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/download/v1"
)

// testHosts are the names the test certificate covers: every host of
// both entries, and a host of no entry.
var testHosts = []string{record.HostCatalog, record.HostImages, record.HostClaude, "example.org", "localhost"}

var (
	certOnce sync.Once
	testCert tls.Certificate
	testPool *x509.CertPool
)

// testTLS is a self-signed certificate for testHosts and the pool that
// trusts it, made once per test binary.
func testTLS(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	certOnce.Do(func() {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			panic(err)
		}
		tmpl := &x509.Certificate{
			SerialNumber:          big.NewInt(1),
			Subject:               pkix.Name{CommonName: "wb-download test"},
			DNSNames:              testHosts,
			IPAddresses:           []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback},
			NotBefore:             time.Now().Add(-time.Hour),
			NotAfter:              time.Now().Add(24 * time.Hour),
			KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
			ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
			BasicConstraintsValid: true,
			IsCA:                  true,
		}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
		if err != nil {
			panic(err)
		}
		leaf, err := x509.ParseCertificate(der)
		if err != nil {
			panic(err)
		}
		testCert = tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}
		testPool = x509.NewCertPool()
		testPool.AddCert(leaf)
	})
	return testCert, testPool
}

// tlsServer starts an HTTPS server with the test certificate.
func tlsServer(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()
	cert, _ := testTLS(t)
	s := httptest.NewUnstartedServer(h)
	s.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	s.StartTLS()
	t.Cleanup(s.Close)
	return s
}

// dialTo is a Dialer that connects every host:443 to the address addr,
// as the upstream Dialer would after it resolved the host.
func dialTo(addr string) Dialer {
	return func(ctx context.Context, _ string, port uint16) (net.Conn, error) {
		if port != httpsPort {
			return nil, &net.OpError{Op: "dial", Err: os.ErrInvalid}
		}
		var d net.Dialer
		return d.DialContext(ctx, "tcp", addr)
	}
}

// reports collects a Fetcher's reports.
type reports struct {
	mu   sync.Mutex
	list []*downloadv1.RequestReport
	err  error
}

func (r *reports) add(rep *downloadv1.RequestReport) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.list = append(r.list, rep)
	return r.err
}

func (r *reports) all() []*downloadv1.RequestReport {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]*downloadv1.RequestReport(nil), r.list...)
}

// testLog is a logger that writes to the test's log.
func testLog(t *testing.T) *slog.Logger {
	t.Helper()
	return slog.New(slog.NewTextHandler(testWriter{t}, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

type testWriter struct{ t *testing.T }

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Helper()
	w.t.Log(string(p))
	return len(p), nil
}

// testFetcher is a Fetcher of the entry that reaches s for every host,
// trusts the test certificate, and keeps its reports.
func testFetcher(t *testing.T, entry string, s *httptest.Server) (*Fetcher, *reports) {
	t.Helper()
	_, pool := testTLS(t)
	reps := &reports{}
	f := NewFetcher(entry, testLog(t), reps.add)
	f.roots = pool
	f.dial = dialTo(s.Listener.Addr().String())
	return f, reps
}

// mustURL parses a URL of the test.
func mustURL(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// imageURL is a restore image URL in its form.
const imageURL = record.ImageURLPrefix + "content/downloads/00/00/000-00000/abc/UniversalMac_27.2.1_26B131_Restore.ipsw"

// outFile is a new output file in the test's directory.
func outFile(t *testing.T) *os.File {
	t.Helper()
	f, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

// partialFile is an output file that holds the image's first n bytes,
// as an interrupted download leaves it.
func partialFile(t *testing.T, n int64) *os.File {
	t.Helper()
	f := outFile(t)
	if _, err := f.Write(image[:n]); err != nil {
		t.Fatal(err)
	}
	return f
}

// fileBytes reads back what an output file holds.
func fileBytes(t *testing.T, f *os.File) []byte {
	t.Helper()
	b, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// serveBytes serves body for GET and HEAD, with range requests, as a
// CDN would.
func serveBytes(body []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
	}
}

// wantRule fails the test unless fl has the rule.
func wantRule(t *testing.T, fl *Failure, rule record.Rule) {
	t.Helper()
	if fl == nil {
		t.Fatalf("no failure, want %s", rule)
	}
	if fl.Rule != rule {
		t.Fatalf("failure %v, want %s", fl, rule)
	}
}

// wantReport fails the test unless the last report has the rule and
// the status.
func wantReport(t *testing.T, reps *reports, rule record.Rule, status int) {
	t.Helper()
	list := reps.all()
	if len(list) == 0 {
		t.Fatalf("no report, want rule %q status %d", rule, status)
	}
	last := list[len(list)-1]
	if last.GetRule() != string(rule) || last.GetStatus() != uint32(status) {
		t.Fatalf("report %v, want rule %q status %d", last, rule, status)
	}
	c := record.NewChecker(recordEntry(last))
	if err := c.Check(&downloadv1.Result{Kind: &downloadv1.Result_Report{Report: last}}); err != nil {
		t.Fatalf("report %v outside its form: %v", last, err)
	}
}

// recordEntry is the entry a report's host belongs to.
func recordEntry(r *downloadv1.RequestReport) string {
	if r.GetHost() == record.HostClaude {
		return record.EntryClaude
	}
	return record.EntryRestore
}
