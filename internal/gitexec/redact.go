package gitexec

import (
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

var (
	credentialURLPattern = regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://)([^/@\s]+)@`)
	urlPattern           = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://[^\s<>"']+`)
)

// Redact removes credentials and common sensitive query values from Git
// output and display arguments. It intentionally preserves hosts and paths so
// failures remain actionable.
//
// Only scheme-based URLs (scheme://user:pass@host) are redacted. scp-style SSH
// remotes (git@host:org/repo.git) are left untouched: they have no password
// field, their username is the non-secret transport user, and rewriting an
// opaque host:path form risks corrupting a legitimate local path. This mirrors
// the deliberate no-op in security.redactSCPStyle.
func Redact(value string) string {
	value = credentialURLPattern.ReplaceAllString(value, `${1}[REDACTED]@`)
	return urlPattern.ReplaceAllStringFunc(value, redactURLQuery)
}

func RedactRemoteURL(value string) string {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme == "" {
		return Redact(value)
	}
	value = credentialURLPattern.ReplaceAllString(value, `${1}[REDACTED]@`)
	return redactURLQuery(value)
}

func redactURLQuery(value string) string {
	queryStart := strings.IndexByte(value, '?')
	if queryStart < 0 {
		return value
	}
	queryEnd := len(value)
	if fragment := strings.IndexByte(value[queryStart+1:], '#'); fragment >= 0 {
		queryEnd = queryStart + 1 + fragment
	}
	query := value[queryStart+1 : queryEnd]
	var redacted strings.Builder
	redacted.Grow(len(query))
	for start := 0; start <= len(query); {
		end := strings.IndexAny(query[start:], "&;")
		separator := byte(0)
		if end < 0 {
			end = len(query)
		} else {
			end += start
			separator = query[end]
		}
		field := query[start:end]
		key, _, hasValue := strings.Cut(field, "=")
		if hasValue && sensitiveQueryKey(key) {
			field = key + "=[REDACTED]"
		}
		redacted.WriteString(field)
		if separator == 0 {
			break
		}
		redacted.WriteByte(separator)
		start = end + 1
	}
	return value[:queryStart+1] + redacted.String() + value[queryEnd:]
}

func sensitiveQueryKey(raw string) bool {
	key, err := url.QueryUnescape(raw)
	if err != nil {
		key = raw
	}
	key = strings.ToLower(key)
	components := strings.FieldsFunc(key, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if len(components) == 0 {
		components = []string{key}
	}
	normalized := strings.Join(components, "")
	switch normalized {
	case "accesstoken", "apikey", "clientsecret", "privatetoken":
		return true
	}
	for _, component := range components {
		switch component {
		case "auth", "key", "password", "secret", "sig", "signature", "token":
			return true
		}
	}
	return false
}
