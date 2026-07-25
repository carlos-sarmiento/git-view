package security

import (
	"net/http"
	"net/url"
	"strings"
)

const (
	RequestHeader = "X-GitViewer-Request"
	RequestMarker = "mutation"
)

// BrowserGuard validates the reverse-proxy host/origin contract and requires a
// non-simple same-origin header for state-changing browser requests.
func BrowserGuard(hosts, origins []string, next http.Handler) http.Handler {
	allowedHosts := normalizedSet(hosts)
	allowedOrigins := normalizedSet(origins)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := allowedHosts[strings.ToLower(r.Host)]; !ok {
			http.Error(w, "untrusted host", http.StatusBadRequest)
			return
		}
		if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
			if _, ok := allowedOrigins[strings.ToLower(origin)]; !ok {
				http.Error(w, "untrusted origin", http.StatusForbidden)
				return
			}
		}
		if mutates(r.Method) && r.Header.Get(RequestHeader) != RequestMarker {
			http.Error(w, "missing GitViewer request header", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// SecureHeaders supplies a restrictive baseline for the same-origin SPA.
func SecureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; connect-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; font-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		next.ServeHTTP(w, r)
	})
}

// RedactRemoteURL removes embedded credentials and sensitive query values from
// remote URLs before they enter operation logs or errors.
func RedactRemoteURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" {
		return redactSCPStyle(raw)
	}
	if parsed.User != nil {
		username := parsed.User.Username()
		if username == "" {
			parsed.User = nil
		} else {
			parsed.User = url.User(username)
		}
	}
	if parsed.RawQuery != "" {
		q := parsed.Query()
		for key := range q {
			q.Set(key, "REDACTED")
		}
		parsed.RawQuery = q.Encode()
	}
	return parsed.String()
}

func normalizedSet(values []string) map[string]struct{} {
	set := make(map[string]struct{}, len(values))
	for _, value := range values {
		set[strings.ToLower(strings.TrimSpace(value))] = struct{}{}
	}
	return set
}

func mutates(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	default:
		return true
	}
}

func redactSCPStyle(raw string) string {
	// SCP-style SSH remotes have no password field. Avoid clever rewriting that
	// could accidentally expose or corrupt an opaque local/path remote.
	return raw
}
