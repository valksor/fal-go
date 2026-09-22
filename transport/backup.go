package transport

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"
)

// backupDomains maps a primary fal host to the backup domain used when the
// primary is unreachable. It mirrors the Python client's _BACKUP_DOMAINS. On a
// connection failure to a primary host the request is replayed once against its
// backup before the error is surfaced to the retry loop.
var backupDomains = map[string]string{
	"fal.run":       "falrun.com",
	"queue.fal.run": "queue.falrun.com",
}

// backupDomainConnectTimeout caps the TCP connect (dial) phase for requests to a
// mapped primary or backup host, mirroring _BACKUP_DOMAIN_CONNECT_TIMEOUT. A
// shorter caller deadline still wins; a longer one cannot delay detecting an
// unreachable domain and falling back. Non-mapped (server-supplied) hosts keep the
// stock 30s connect timeout, and every host keeps the stock TLS-handshake timeout.
const backupDomainConnectTimeout = 5 * time.Second

// defaultDialTimeout mirrors the connect timeout a stock http.DefaultTransport
// applies to non-mapped hosts.
const defaultDialTimeout = 30 * time.Second

// isMappedHost reports whether host is a mapped primary or backup domain, both of
// which get the shortened connect timeout (mirroring _limit_connect_timeout,
// which checks both the keys and the values of _BACKUP_DOMAINS).
func isMappedHost(host string) bool {
	if _, ok := backupDomains[host]; ok {
		return true
	}
	for _, backup := range backupDomains {
		if backup == host {
			return true
		}
	}

	return false
}

// connectError marks a dial-phase failure so backupDomainTransport can tell a
// connection failure (replay against the backup host) from a mid-response error
// (surface as-is). It mirrors the httpx.ConnectError/ConnectTimeout distinction
// the Python transport catches.
type connectError struct{ err error }

func (e *connectError) Error() string { return e.err.Error() }
func (e *connectError) Unwrap() error { return e.err }

func isConnectError(err error) bool {
	var ce *connectError

	return errors.As(err, &ce)
}

// backupDomainTransport is an http.RoundTripper that replays a request against a
// backup domain when the primary host cannot be connected to. It mirrors the
// Python BackupDomainTransport / AsyncBackupDomainTransport.
type backupDomainTransport struct {
	base   http.RoundTripper
	logger *slog.Logger
}

// newBackupDomainTransport builds the transport wrapping a clone of
// http.DefaultTransport. Only the TCP dial (DialContext) is taken over — so a
// connection-establishment failure (DNS, connection refused, connect timeout) is
// tagged as a connectError and can trigger failover, and mapped domains get the
// shortened 5s connect timeout. TLS and HTTP/2 negotiation are deliberately left
// to the stock transport: overriding DialTLSContext would disable net/http's
// automatic HTTP/2 wiring, so a request to an h2 endpoint would break.
func newBackupDomainTransport(logger *slog.Logger) *backupDomainTransport {
	def, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		def = &http.Transport{}
	}
	base := def.Clone()

	base.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		timeout := defaultDialTimeout
		if host, _, err := net.SplitHostPort(addr); err == nil && isMappedHost(host) {
			timeout = backupDomainConnectTimeout
		}
		dialer := &net.Dialer{Timeout: timeout, KeepAlive: 30 * time.Second}
		conn, err := dialer.DialContext(ctx, network, addr)
		if err != nil {
			return nil, &connectError{err}
		}

		return conn, nil
	}

	return &backupDomainTransport{base: base, logger: logger}
}

// RoundTrip sends the request and, on a connection failure to a mapped primary
// host, replays it once against the backup domain. If the backup is also
// unreachable the primary error is returned so its retry classification (handled
// upstream in Do) is preserved, mirroring the Python transport's `raise exc`.
func (t *backupDomainTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err == nil || !isConnectError(err) {
		return resp, err
	}
	// The caller already cancelled or timed out; a replay would only be wasted
	// work (Do also short-circuits on ctx.Err()).
	if req.Context().Err() != nil {
		return resp, err
	}
	backupHost, ok := backupDomains[req.URL.Host]
	if !ok {
		return resp, err
	}
	backupReq, berr := backupRequest(req, backupHost)
	if berr != nil {
		// The body cannot be safely rewound for a replay; surface the primary
		// connect error rather than send a possibly-truncated backup request.
		return nil, err
	}

	t.logBackup(req, backupHost, err)
	resp2, err2 := t.base.RoundTrip(backupReq)
	if err2 != nil && isConnectError(err2) {
		return nil, err
	}

	return resp2, err2
}

// backupRequest clones req with its host rewritten to the backup domain. A fresh
// body is taken from GetBody when available (the primary attempt never consumed
// it, since the connection was never established); a GetBody failure is returned
// so the caller can decline the replay rather than send a broken body.
func backupRequest(req *http.Request, backupHost string) (*http.Request, error) {
	r := req.Clone(req.Context())
	r.URL.Host = backupHost
	r.Host = backupHost
	if req.GetBody != nil {
		body, err := req.GetBody()
		if err != nil {
			return nil, err
		}
		r.Body = body
	}

	return r, nil
}

func (t *backupDomainTransport) logBackup(req *http.Request, backupHost string, err error) {
	logger := t.logger
	if logger == nil {
		logger = slog.Default()
	}
	logger.Warn(
		"fal: primary domain unreachable, trying backup domain",
		"host", req.URL.Host,
		"path", req.URL.Path,
		"error", err.Error(),
		"backup", backupHost,
	)
}

// NewBackupDomainTransport builds the default HTTP transport with fal's
// backup-domain failover. The facade uses it when the caller does not supply a
// custom *http.Client.
func NewBackupDomainTransport(logger *slog.Logger) http.RoundTripper {
	return newBackupDomainTransport(logger)
}
