package gitexec

import (
	"net/url"
	"regexp"
	"strings"
)

var (
	credentialURLPattern  = regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://)([^/@\s]+)@`)
	sensitiveQueryPattern = regexp.MustCompile(`(?i)([?&](?:access_token|auth|key|password|signature|token)=)[^&#\s]+`)
)

// Redact removes credentials and common sensitive query values from Git
// output and display arguments. It intentionally preserves hosts and paths so
// failures remain actionable.
func Redact(value string) string {
	value = credentialURLPattern.ReplaceAllString(value, `${1}[REDACTED]@`)
	value = sensitiveQueryPattern.ReplaceAllString(value, `${1}[REDACTED]`)
	return value
}

func RedactRemoteURL(value string) string {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme == "" {
		return Redact(value)
	}
	if parsed.User != nil {
		parsed.User = url.User("[REDACTED]")
	}
	query := parsed.Query()
	for key := range query {
		switch strings.ToLower(key) {
		case "access_token", "auth", "key", "password", "signature", "token":
			query.Set(key, "[REDACTED]")
		}
	}
	parsed.RawQuery = query.Encode()
	return parsed.String()
}
