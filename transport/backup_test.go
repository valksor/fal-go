package transport

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakeRoundTripper struct {
	fn func(*http.Request) (*http.Response, error)
}

func (f fakeRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f.fn(r) }

func okResponse() *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader("ok")),
		Header:     http.Header{},
	}
}

func quietTransport(base http.RoundTripper) *backupDomainTransport {
	return &backupDomainTransport{base: base, logger: slog.New(slog.DiscardHandler)}
}

func newRequest(t *testing.T, method, url string, body io.Reader) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, body)
	if err != nil {
		t.Fatal(err)
	}

	return req
}

func TestBackupDomainFailoverReplaysAgainstBackup(t *testing.T) {
	t.Parallel()
	var hosts []string
	base := fakeRoundTripper{fn: func(r *http.Request) (*http.Response, error) {
		hosts = append(hosts, r.URL.Host)
		if r.URL.Host == "fal.run" {
			return nil, &connectError{errors.New("connection refused")}
		}
		if r.Host != "falrun.com" {
			t.Errorf("backup Host header = %q, want falrun.com", r.Host)
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != "payload" {
			t.Errorf("backup body = %q, want payload", body)
		}

		return okResponse(), nil
	}}
	req := newRequest(t, http.MethodPost, "https://fal.run/x", strings.NewReader("payload"))

	resp, err := quietTransport(base).RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	_ = resp.Body.Close()
	if len(hosts) != 2 || hosts[0] != "fal.run" || hosts[1] != "falrun.com" {
		t.Errorf("hosts = %v, want [fal.run falrun.com]", hosts)
	}
}

func TestBackupDomainNonConnectErrorNotRetried(t *testing.T) {
	t.Parallel()
	var calls int
	sentinel := errors.New("mid-response failure")
	base := fakeRoundTripper{fn: func(_ *http.Request) (*http.Response, error) {
		calls++

		return nil, sentinel
	}}
	req := newRequest(t, http.MethodGet, "https://fal.run/x", nil)

	resp, err := quietTransport(base).RoundTrip(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	if !errors.Is(err, sentinel) {
		t.Errorf("err = %v, want sentinel", err)
	}
	if calls != 1 {
		t.Errorf("calls = %d, want 1", calls)
	}
}

func TestBackupDomainUnmappedHostNotRetried(t *testing.T) {
	t.Parallel()
	var calls int
	primary := &connectError{errors.New("connection refused")}
	base := fakeRoundTripper{fn: func(_ *http.Request) (*http.Response, error) {
		calls++

		return nil, primary
	}}
	req := newRequest(t, http.MethodGet, "https://example.com/x", nil)

	resp, err := quietTransport(base).RoundTrip(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	if !errors.Is(err, primary) {
		t.Errorf("err = %v, want primary connect error", err)
	}
	if calls != 1 {
		t.Errorf("calls = %d, want 1", calls)
	}
}

func TestBackupDomainBothUnreachablePreservesPrimaryError(t *testing.T) {
	t.Parallel()
	primary := &connectError{errors.New("primary refused")}
	base := fakeRoundTripper{fn: func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "queue.fal.run" {
			return nil, primary
		}

		return nil, &connectError{errors.New("backup refused")}
	}}
	req := newRequest(t, http.MethodPost, "https://queue.fal.run/x", nil)

	resp, err := quietTransport(base).RoundTrip(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	if !errors.Is(err, primary) {
		t.Errorf("err = %v, want the primary connect error preserved", err)
	}
}

func TestBackupDomainSkipsReplayOnCancelledContext(t *testing.T) {
	t.Parallel()
	var calls int
	base := fakeRoundTripper{fn: func(_ *http.Request) (*http.Response, error) {
		calls++

		return nil, &connectError{errors.New("connection refused")}
	}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://fal.run/x", nil)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := quietTransport(base).RoundTrip(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	if !isConnectError(err) {
		t.Errorf("err = %v, want the primary connect error", err)
	}
	if calls != 1 {
		t.Errorf("calls = %d, want 1 (no replay after cancel)", calls)
	}
}

func TestIsMappedHost(t *testing.T) {
	t.Parallel()
	for _, h := range []string{"fal.run", "queue.fal.run", "falrun.com", "queue.falrun.com"} {
		if !isMappedHost(h) {
			t.Errorf("isMappedHost(%q) = false, want true", h)
		}
	}
	for _, h := range []string{"example.com", "v3.fal.media", "rest.fal.ai"} {
		if isMappedHost(h) {
			t.Errorf("isMappedHost(%q) = true, want false", h)
		}
	}
}

func TestBackupTransportRoundTripPreservesConnectError(t *testing.T) {
	t.Parallel()
	req := newRequest(t, http.MethodGet, "http://127.0.0.1:1/", nil)
	resp, err := newBackupDomainTransport(nil).RoundTrip(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	if !isConnectError(err) {
		t.Errorf("RoundTrip did not preserve connectError: %v", err)
	}
}

// TestBackupTransportHTTPSRoundTrip proves the transport does a real HTTPS round
// trip and — critically — still negotiates HTTP/2. Wrapping only DialContext (not
// DialTLSContext) keeps net/http's automatic h2 wiring intact; overriding TLS
// dialing would have silently downgraded or broken h2.
func TestBackupTransportHTTPSRoundTrip(t *testing.T) {
	t.Parallel()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()

	bt := newBackupDomainTransport(nil)
	tr, ok := bt.base.(*http.Transport)
	if !ok {
		t.Fatal("base transport is not *http.Transport")
	}
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}

	req := newRequest(t, http.MethodGet, srv.URL, nil)
	resp, err := (&http.Client{Transport: bt}).Do(req)
	if err != nil {
		t.Fatalf("HTTPS round trip through backup transport: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
	if resp.ProtoMajor != 2 {
		t.Errorf("negotiated HTTP/%d, want HTTP/2 (DialContext-only wrap must preserve h2)", resp.ProtoMajor)
	}
}
