package gitstate_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type gitFixture struct {
	t   *testing.T
	dir string
	git string
}

func newGitFixture(t *testing.T, withCommit bool) *gitFixture {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("installed Git is required")
	}
	f := &gitFixture{t: t, dir: t.TempDir(), git: git}
	f.run("init", "-b", "main", f.dir)
	f.run("config", "user.name", "GitViewer Tests")
	f.run("config", "user.email", "gitviewer@example.test")
	f.run("config", "commit.gpgSign", "false")
	if withCommit {
		f.write("tracked.txt", "base\n")
		f.run("add", "--", "tracked.txt")
		f.run("commit", "-m", "initial")
	}
	return f
}

func (f *gitFixture) run(args ...string) string {
	f.t.Helper()
	cmd := exec.Command(f.git, args...)
	cmd.Dir = f.dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_EDITOR=true", "GIT_SEQUENCE_EDITOR=true", "LC_ALL=C")
	output, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, output)
	}
	return string(output)
}

func (f *gitFixture) runFails(args ...string) string {
	f.t.Helper()
	cmd := exec.Command(f.git, args...)
	cmd.Dir = f.dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_EDITOR=true", "GIT_SEQUENCE_EDITOR=true", "LC_ALL=C")
	output, err := cmd.CombinedOutput()
	if err == nil {
		f.t.Fatalf("git %s unexpectedly succeeded\n%s", strings.Join(args, " "), output)
	}
	return string(output)
}

func (f *gitFixture) output(args ...string) []byte {
	f.t.Helper()
	cmd := exec.Command(f.git, args...)
	cmd.Dir = f.dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	output, err := cmd.Output()
	if err != nil {
		f.t.Fatalf("git %s: %v", strings.Join(args, " "), err)
	}
	return output
}

func (f *gitFixture) write(path, content string) {
	f.t.Helper()
	full := filepath.Join(f.dir, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
}
