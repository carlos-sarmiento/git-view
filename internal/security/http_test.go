package security

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBrowserGuard(t *testing.T) {
	handler := BrowserGuard(
		[]string{"gitviewer.example.internal"},
		[]string{"https://gitviewer.example.internal"},
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }),
	)

	tests := []struct {
		name       string
		method     string
		host       string
		origin     string
		requestHdr string
		want       int
	}{
		{name: "safe request", method: http.MethodGet, host: "gitviewer.example.internal", want: http.StatusNoContent},
		{name: "mutation", method: http.MethodPost, host: "gitviewer.example.internal", origin: "https://gitviewer.example.internal", requestHdr: RequestMarker, want: http.StatusNoContent},
		{name: "untrusted host", method: http.MethodGet, host: "evil.example", want: http.StatusBadRequest},
		{name: "untrusted origin", method: http.MethodPost, host: "gitviewer.example.internal", origin: "https://evil.example", requestHdr: RequestMarker, want: http.StatusForbidden},
		{name: "missing custom header", method: http.MethodPost, host: "gitviewer.example.internal", origin: "https://gitviewer.example.internal", want: http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, "http://gitviewer.example.internal/api/v1/scans", nil)
			req.Host = tt.host
			req.Header.Set("Origin", tt.origin)
			req.Header.Set(RequestHeader, tt.requestHdr)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			if response.Code != tt.want {
				t.Fatalf("status = %d, want %d", response.Code, tt.want)
			}
		})
	}
}

func TestRedactRemoteURL(t *testing.T) {
	redacted := RedactRemoteURL("https://user:secret@example.test/repo.git?token=abc&x=1")
	if strings.Contains(redacted, "secret") || strings.Contains(redacted, "abc") || strings.Contains(redacted, "x=1") {
		t.Fatalf("sensitive value remained in %q", redacted)
	}
	if !strings.Contains(redacted, "user@example.test") || !strings.Contains(redacted, "REDACTED") {
		t.Fatalf("redacted URL = %q", redacted)
	}
}

func TestSecureHeadersAndSafePreflight(t *testing.T) {
	handler := SecureHeaders(BrowserGuard(
		[]string{"gitviewer.example.internal"},
		[]string{"https://gitviewer.example.internal"},
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }),
	))
	request := httptest.NewRequest(http.MethodOptions, "https://gitviewer.example.internal/api/v1/repositories", nil)
	request.Host = "gitviewer.example.internal"
	request.Header.Set("Origin", "https://gitviewer.example.internal")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("OPTIONS status=%d", response.Code)
	}
	for _, header := range []string{"Content-Security-Policy", "Referrer-Policy", "X-Content-Type-Options", "X-Frame-Options", "Permissions-Policy"} {
		if response.Header().Get(header) == "" {
			t.Errorf("missing security header %s", header)
		}
	}
	if response.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("permissive CORS header was emitted")
	}
}
