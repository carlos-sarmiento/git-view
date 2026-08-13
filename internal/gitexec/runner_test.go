package gitexec

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestRunnerFailureIsStructuredAndSanitized(t *testing.T) {
	runner := testRunner(t, time.Second)
	result, err := runner.Run(context.Background(), Request{
		Category:   CategoryStatus,
		Repository: "repo_test",
		Dir:        t.TempDir(),
		Args:       []string{"status", "https://user:secret@example.test/repo.git?token=secret"},
	})
	if err == nil {
		t.Fatal("expected Git failure")
	}
	var commandErr *Error
	if !errors.As(err, &commandErr) {
		t.Fatalf("expected *Error, got %T", err)
	}
	if result.Category != CategoryStatus || result.Repository != "repo_test" || result.ExitCode == 0 {
		t.Fatalf("incomplete structured result: %+v", result)
	}
	display := strings.Join(result.DisplayCommand, " ")
	if strings.Contains(display, "secret") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("credentials leaked: command=%q error=%q", display, err)
	}
	if !strings.Contains(display, "[REDACTED]") {
		t.Fatalf("display command was not redacted: %q", display)
	}
}

func TestRunnerBoundsOutput(t *testing.T) {
	runner := testRunner(t, 2*time.Second)
	runner.MaxStdout = 64
	result, err := runner.Run(context.Background(), Request{
		Category:   CategoryTest,
		Repository: "repo_test",
		Dir:        t.TempDir(),
		Args:       []string{"help", "-a"},
	})
	if err != nil {
		t.Fatalf("git help -a: %v", err)
	}
	if !result.StdoutTruncated || len(result.Stdout) != 64 {
		t.Fatalf("expected 64-byte truncated output, got len=%d truncated=%v", len(result.Stdout), result.StdoutTruncated)
	}
}

func TestRunnerRequestOutputBoundsOverrideDefaults(t *testing.T) {
	runner := testRunner(t, 2*time.Second)
	runner.MaxStdout = 32
	result, err := runner.Run(context.Background(), Request{
		Category: CategoryTest, Repository: "repo_test", Dir: t.TempDir(),
		Args: []string{"help", "-a"}, MaxStdout: 96,
	})
	if err != nil {
		t.Fatalf("git help -a: %v", err)
	}
	if !result.StdoutTruncated || len(result.Stdout) != 96 {
		t.Fatalf("request override output len=%d truncated=%v", len(result.Stdout), result.StdoutTruncated)
	}
	defaultResult, err := runner.Run(context.Background(), Request{
		Category: CategoryTest, Repository: "repo_test", Dir: t.TempDir(), Args: []string{"help", "-a"},
	})
	if err != nil {
		t.Fatalf("git help -a with default: %v", err)
	}
	if !defaultResult.StdoutTruncated || len(defaultResult.Stdout) != 32 {
		t.Fatalf("default output len=%d truncated=%v", len(defaultResult.Stdout), defaultResult.StdoutTruncated)
	}
	runner.MaxStderr = 16
	stderrResult, err := runner.Run(context.Background(), Request{
		Category: CategoryTest, Repository: "repo_test", Dir: t.TempDir(),
		Args: []string{strings.Repeat("invalid-command-", 8)}, MaxStderr: 48,
	})
	if err == nil {
		t.Fatal("invalid Git command unexpectedly succeeded")
	}
	if !stderrResult.StderrTruncated || len(stderrResult.Stderr) != 48 {
		t.Fatalf("request stderr override len=%d truncated=%v", len(stderrResult.Stderr), stderrResult.StderrTruncated)
	}
}

func TestRedactBoundedRedactsCredentialStraddlingLimit(t *testing.T) {
	const maxStdout = 32
	// prefix=13 places "user:secret" inside the 32-byte display limit but the
	// terminating "@" just beyond it: without the capture margin the credential
	// URL pattern (which needs the "@") would never match and the secret would
	// survive truncation.
	buffer := newLimitedBuffer(maxStdout + redactionMargin)
	prefix := strings.Repeat("x", 13)
	if _, err := buffer.Write([]byte(prefix + "https://user:secret@example.test/repo.git\n")); err != nil {
		t.Fatal(err)
	}
	out, _ := redactBounded(buffer.Bytes(), maxStdout, buffer.Truncated())
	if strings.Contains(string(out), "secret") {
		t.Fatalf("credential straddling the output limit was not redacted: %q", out)
	}
	if len(out) > maxStdout {
		t.Fatalf("bounded output exceeded the limit: len=%d", len(out))
	}
}

func TestRunnerTimesOutAndTerminatesProcessGroup(t *testing.T) {
	runner := testRunner(t, 100*time.Millisecond)
	result, err := runner.Run(context.Background(), Request{
		Category:   CategoryTest,
		Repository: "repo_test",
		Dir:        t.TempDir(),
		Args:       []string{"daemon", "--verbose", "--reuseaddr", "--listen=127.0.0.1", "--port=0", t.TempDir()},
	})
	if err == nil {
		t.Fatal("expected timeout")
	}
	if !result.TimedOut || result.ExitStatus() != "timeout" {
		t.Fatalf("expected timeout result, got %+v", result)
	}
}

func TestCommandEnvironmentOverridesInteractionAndLocale(t *testing.T) {
	env := commandEnvironment([]string{"LANG=fr_FR.UTF-8", "GIT_TERMINAL_PROMPT=1"})
	want := map[string]string{
		"LANG":                "C",
		"LC_ALL":              "C",
		"GIT_TERMINAL_PROMPT": "0",
		"GIT_ASKPASS":         "true",
		"SSH_ASKPASS_REQUIRE": "never",
		"GIT_EDITOR":          "true",
		"GIT_SEQUENCE_EDITOR": "true",
	}
	for _, entry := range env {
		key, value, ok := strings.Cut(entry, "=")
		if ok {
			if _, expected := want[key]; expected {
				want[key] = value
			}
		}
	}
	for key, value := range want {
		expected := map[string]string{
			"LANG": "C", "LC_ALL": "C", "GIT_TERMINAL_PROMPT": "0",
			"GIT_ASKPASS": "true", "SSH_ASKPASS_REQUIRE": "never",
			"GIT_EDITOR": "true", "GIT_SEQUENCE_EDITOR": "true",
		}[key]
		if value != expected {
			t.Errorf("%s=%q, want %q", key, value, expected)
		}
	}
}

func TestRunnerRejectsNULArgument(t *testing.T) {
	runner := testRunner(t, time.Second)
	_, err := runner.Run(context.Background(), Request{Category: CategoryTest, Dir: t.TempDir(), Args: []string{"status", "bad\x00arg"}})
	if err == nil || !strings.Contains(err.Error(), "NUL") {
		t.Fatalf("expected NUL validation error, got %v", err)
	}
}

func TestRedactRemoteURL(t *testing.T) {
	got := RedactRemoteURL("https://alice:password@example.test/repo.git?token=abc&view=full")
	if strings.Contains(got, "alice") || strings.Contains(got, "password") || strings.Contains(got, "abc") {
		t.Fatalf("secret leaked from URL: %q", got)
	}
	if !strings.Contains(got, "example.test/repo.git") || !strings.Contains(got, "view=full") {
		t.Fatalf("useful URL context was lost: %q", got)
	}
}

func TestRedactSensitiveURLQueryVariants(t *testing.T) {
	for _, test := range []struct {
		name  string
		input string
		want  string
	}{
		{name: "private token", input: "https://example.test/repo?private_token=abc&view=full", want: "private_token=[REDACTED]"},
		{name: "mixed case token", input: "https://example.test/repo?Access-ToKeN=abc", want: "Access-ToKeN=[REDACTED]"},
		{name: "camel case access token", input: "https://example.test/repo?accessToken=abc", want: "accessToken=[REDACTED]"},
		{name: "password", input: "https://example.test/repo?db_PassWord=abc", want: "db_PassWord=[REDACTED]"},
		{name: "api key hyphen", input: "https://example.test/repo?API-KEY=abc", want: "API-KEY=[REDACTED]"},
		{name: "provider signature", input: "https://example.test/repo?X-Amz-Signature=abc", want: "X-Amz-Signature=[REDACTED]"},
		{name: "short signature", input: "https://example.test/repo?sig=abc", want: "sig=[REDACTED]"},
		{name: "semicolon separator", input: "https://example.test/repo?view=full;sig=abc", want: "sig=[REDACTED]"},
		{name: "secret", input: "prefix https://example.test/repo?client_secret=abc suffix", want: "client_secret=[REDACTED]"},
		{name: "encoded key", input: "https://example.test/repo?private%5Ftoken=abc", want: "private%5Ftoken=[REDACTED]"},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := Redact(test.input)
			if strings.Contains(got, "abc") || !strings.Contains(got, test.want) {
				t.Fatalf("Redact(%q) = %q", test.input, got)
			}
			if strings.Contains(test.input, "view=full") && !strings.Contains(got, "view=full") {
				t.Fatalf("benign query value was lost: %q", got)
			}
		})
	}
}

func TestRedactPreservesBenignURLQueryKeys(t *testing.T) {
	input := "https://example.test/repo?monkey=banana&tokenizer=bpe&view=full"
	if got := Redact(input); got != input {
		t.Fatalf("Redact(%q) = %q", input, got)
	}
}

func TestRedactRetainsUserinfoRedaction(t *testing.T) {
	got := Redact("failure: https://alice:password@example.test/repo.git?view=full")
	if strings.Contains(got, "alice") || strings.Contains(got, "password") || !strings.Contains(got, "[REDACTED]@example.test") {
		t.Fatalf("userinfo was not redacted: %q", got)
	}
}

func testRunner(t *testing.T, timeout time.Duration) *Runner {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("installed Git is required")
	}
	runner, err := NewRunner(git, timeout, 4096, 4096)
	if err != nil {
		t.Fatal(err)
	}
	return runner
}
