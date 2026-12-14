package commands

import (
	"fmt"
	"net/url"
	"strings"
)

// isLoopbackHost reports whether host names the local machine.
//
// The set is intentionally narrow: only the three literal loopback names
// that resolve to the local host without a DNS lookup. A name that merely
// CONTAINS "localhost" (e.g. "localhost.evil.com") is not loopback, and a
// name that resolves to 127.0.0.1 via DNS is not either — a DNS name under
// someone else's control must never be trusted with a bearer token.
func isLoopbackHost(host string) bool {
	switch strings.ToLower(strings.TrimSpace(host)) {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

// requireSecureTransport validates that a URL the CLI will send a credential
// to is transported over TLS.
//
// WHY THIS EXISTS
// ---------------
// The CLI attaches `Authorization: Bearer <token>` to every request. If the
// base URL may be plain HTTP, then one environment variable (FF_API_URL) or
// one config line (`ff config set api.url=...`) turns every authenticated
// command into a cleartext broadcast of the bearer token — and the bearer
// token IS the session.
//
// Plain HTTP is legitimate for exactly one case: a developer talking to a
// local API on loopback. Everything else must be HTTPS.
//
// The guard is fail-CLOSED: an unparseable URL, a missing host, or a
// non-HTTP(S) scheme is an error, never a silent downgrade.
func requireSecureTransport(rawURL, what string) (*url.URL, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("invalid %s URL %q: %w", what, rawURL, err)
	}
	switch u.Scheme {
	case "https":
		// Secure by default.
	case "http":
		if !isLoopbackHost(u.Hostname()) {
			return nil, fmt.Errorf(
				"%s URL %q uses plain HTTP, which would send the bearer token in cleartext; use https, or point it at a loopback address (localhost, 127.0.0.1, ::1) for local development",
				what, rawURL)
		}
	default:
		return nil, fmt.Errorf("%s URL must use http or https scheme: %s", what, rawURL)
	}
	if u.Host == "" {
		return nil, fmt.Errorf("%s URL missing host: %s", what, rawURL)
	}
	return u, nil
}

// sanitizeAPIBaseURL validates the API base URL and normalises it.
//
// It rejects a plain-HTTP base URL for any host that is not loopback, so
// that the bearer token can never be sent in cleartext to a remote host.
func sanitizeAPIBaseURL(rawURL string) (string, error) {
	u, err := requireSecureTransport(rawURL, "API base")
	if err != nil {
		return "", err
	}
	return strings.TrimRight(u.String(), "/"), nil
}
