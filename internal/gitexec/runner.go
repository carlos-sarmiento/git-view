// Package gitexec provides the only low-level process boundary used to invoke
// the installed Git executable. It deliberately accepts an argument slice and
// has no API for shell command strings.
package gitexec

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

type Category string

const (
	CategoryIdentity    Category = "repository_identity"
	CategoryStatus      Category = "status"
	CategoryBranches    Category = "branches"
	CategoryAheadBehind Category = "ahead_behind"
	CategoryWorktrees   Category = "worktrees"
	CategoryTest        Category = "test"
)

type Request struct {
	Category   Category
	Repository string
	Dir        string
	Args       []string
	Env        []string
	MaxStdout  int
	MaxStderr  int
}

type Result struct {
	Category        Category
	Repository      string
	DisplayCommand  []string
	Stdout          []byte
	Stderr          []byte
	ExitCode        int
	Duration        time.Duration
	StdoutTruncated bool
	StderrTruncated bool
	TimedOut        bool
	Cancelled       bool
}

type Runner struct {
	Executable string
	Timeout    time.Duration
	MaxStdout  int
	MaxStderr  int
}

func NewRunner(executable string, timeout time.Duration, maxStdout, maxStderr int) (*Runner, error) {
	if strings.TrimSpace(executable) == "" {
		return nil, fmt.Errorf("git executable is required")
	}
	resolved, err := exec.LookPath(executable)
	if err != nil {
		return nil, fmt.Errorf("find Git executable %q: %w", executable, err)
	}
	if timeout <= 0 {
		return nil, fmt.Errorf("git operation timeout must be positive")
	}
	if maxStdout <= 0 || maxStderr <= 0 {
		return nil, fmt.Errorf("git output limits must be positive")
	}
	return &Runner{
		Executable: resolved,
		Timeout:    timeout,
		MaxStdout:  maxStdout,
		MaxStderr:  maxStderr,
	}, nil
}

func (r *Runner) Run(ctx context.Context, request Request) (Result, error) {
	result := Result{
		Category:       request.Category,
		Repository:     request.Repository,
		ExitCode:       -1,
		DisplayCommand: sanitizedCommand(request.Args),
	}
	if r == nil || strings.TrimSpace(r.Executable) == "" {
		return result, &Error{Result: result, Cause: errors.New("git runner is not configured")}
	}
	if request.Category == "" {
		return result, &Error{Result: result, Cause: errors.New("git command category is required")}
	}
	if len(request.Args) == 0 {
		return result, &Error{Result: result, Cause: errors.New("git arguments are required")}
	}
	if err := validateArgs(request.Args); err != nil {
		return result, &Error{Result: result, Cause: err}
	}
	if request.MaxStdout < 0 || request.MaxStderr < 0 {
		return result, &Error{Result: result, Cause: errors.New("Git request output limits must not be negative")}
	}

	timeout := r.Timeout
	if timeout <= 0 {
		return result, &Error{Result: result, Cause: errors.New("git operation timeout must be positive")}
	}
	maxStdout, maxStderr := r.MaxStdout, r.MaxStderr
	if request.MaxStdout > 0 {
		maxStdout = request.MaxStdout
	}
	if request.MaxStderr > 0 {
		maxStderr = request.MaxStderr
	}
	if maxStdout <= 0 || maxStderr <= 0 {
		return result, &Error{Result: result, Cause: errors.New("git output limits must be positive")}
	}
	maximumCaptureLimit := int(^uint(0)>>1) - redactionMargin
	if maxStdout > maximumCaptureLimit || maxStderr > maximumCaptureLimit {
		return result, &Error{Result: result, Cause: errors.New("git output limits exceed platform capacity")}
	}

	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, r.Executable, request.Args...)
	cmd.Dir = request.Dir
	extraEnv := request.Env
	if request.Category == CategoryStatus {
		// Status is used by background refreshes and discard previews. Prevent
		// Git from refreshing the index stat cache so these read-only checks do
		// not contend with user mutations or trigger filesystem watchers.
		extraEnv = append(append([]string(nil), extraEnv...), "GIT_OPTIONAL_LOCKS=0")
	}
	cmd.Env = commandEnvironment(extraEnv)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		return err
	}
	// If a descendant escapes the process group and keeps the pipes open,
	// cmd.Run can block on EOF even after Cancel SIGKILLs the group. WaitDelay
	// bounds that wait so Run always returns after cancellation/timeout.
	cmd.WaitDelay = 5 * time.Second

	// Capture a small margin beyond the reported limit so a credential that
	// straddles the output boundary is present in full for redaction before the
	// result is truncated back down to the limit.
	stdout := newLimitedBuffer(maxStdout + redactionMargin)
	stderr := newLimitedBuffer(maxStderr + redactionMargin)
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	started := time.Now()
	err := cmd.Run()
	result.Duration = time.Since(started)
	result.Stdout, result.StdoutTruncated = redactBounded(stdout.Bytes(), maxStdout, stdout.Truncated())
	result.Stderr, result.StderrTruncated = redactBounded(stderr.Bytes(), maxStderr, stderr.Truncated())
	result.TimedOut = errors.Is(runCtx.Err(), context.DeadlineExceeded)
	result.Cancelled = errors.Is(runCtx.Err(), context.Canceled) && !result.TimedOut

	if cmd.ProcessState != nil {
		result.ExitCode = cmd.ProcessState.ExitCode()
	}
	if err == nil {
		return result, nil
	}
	return result, &Error{Result: result, Cause: err}
}

// redactionMargin is the number of bytes captured beyond the reported output
// limit. It lets Redact see a credential that begins just before the limit and
// ends just after it, so the secret is removed before the result is truncated.
const redactionMargin = 8 << 10

func redactBounded(raw []byte, limit int, alreadyTruncated bool) ([]byte, bool) {
	redacted := []byte(Redact(string(raw)))
	if len(redacted) <= limit {
		return redacted, alreadyTruncated
	}
	return safeTruncate(redacted, limit), true
}

// safeTruncate cuts b to at most limit bytes without splitting a UTF-8 rune, so
// truncation never emits a mangled trailing character.
func safeTruncate(b []byte, limit int) []byte {
	if len(b) <= limit {
		return b
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(b[cut]) {
		cut--
	}
	return b[:cut]
}

type Error struct {
	Result Result
	Cause  error
}

func (e *Error) Error() string {
	detail := strings.TrimSpace(string(e.Result.Stderr))
	if detail == "" {
		detail = strings.TrimSpace(string(e.Result.Stdout))
	}
	if detail != "" {
		return fmt.Sprintf("git %s failed for repository %q (exit %d): %s", e.Result.Category, e.Result.Repository, e.Result.ExitCode, detail)
	}
	return fmt.Sprintf("git %s failed for repository %q (exit %d): %v", e.Result.Category, e.Result.Repository, e.Result.ExitCode, e.Cause)
}

func (e *Error) Unwrap() error { return e.Cause }

func validateArgs(args []string) error {
	for index, arg := range args {
		if strings.IndexByte(arg, 0) >= 0 {
			return fmt.Errorf("git argument %d contains a NUL byte", index)
		}
	}
	return nil
}

func commandEnvironment(extra []string) []string {
	base := os.Environ()
	controlled := []string{
		"GIT_TERMINAL_PROMPT=0",
		"GIT_ASKPASS=true",
		"SSH_ASKPASS=true",
		"SSH_ASKPASS_REQUIRE=never",
		"GCM_INTERACTIVE=never",
		"GIT_EDITOR=true",
		"GIT_SEQUENCE_EDITOR=true",
		"EDITOR=true",
		"VISUAL=true",
		"LC_ALL=C",
		"LANG=C",
	}
	// Copy extra before appending so a caller-supplied slice with spare capacity
	// is never mutated by the append.
	overrides := append(append([]string(nil), extra...), controlled...)
	return mergeEnvironment(base, overrides)
}

func mergeEnvironment(base, overrides []string) []string {
	values := make(map[string]string, len(base)+len(overrides))
	order := make([]string, 0, len(base)+len(overrides))
	set := func(entry string) {
		key, _, ok := strings.Cut(entry, "=")
		if !ok || key == "" {
			return
		}
		if _, exists := values[key]; !exists {
			order = append(order, key)
		}
		values[key] = entry
	}
	for _, entry := range base {
		set(entry)
	}
	for _, entry := range overrides {
		set(entry)
	}
	result := make([]string, 0, len(order))
	for _, key := range order {
		result = append(result, values[key])
	}
	return result
}

func sanitizedCommand(args []string) []string {
	result := make([]string, len(args)+1)
	result[0] = "git"
	for index, arg := range args {
		result[index+1] = Redact(arg)
	}
	return result
}

type limitedBuffer struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	remaining int
	truncated bool
}

func newLimitedBuffer(limit int) *limitedBuffer {
	return &limitedBuffer{remaining: limit}
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	original := len(p)
	if len(p) > b.remaining {
		p = p[:b.remaining]
		b.truncated = true
	}
	if len(p) > 0 {
		_, _ = b.buf.Write(p)
		b.remaining -= len(p)
	}
	return original, nil
}

func (b *limitedBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return bytes.Clone(b.buf.Bytes())
}

func (b *limitedBuffer) Truncated() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.truncated
}

func (r Result) ExitStatus() string {
	if r.TimedOut {
		return "timeout"
	}
	if r.Cancelled {
		return "cancelled"
	}
	return strconv.Itoa(r.ExitCode)
}
