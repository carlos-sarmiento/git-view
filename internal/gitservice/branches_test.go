package gitservice

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfiguredEmptyRemoteIsExposedAndCanReceiveFirstPublish(t *testing.T) {
	fixture := newServiceFixture(t)
	remote := filepath.Join(t.TempDir(), "empty.git")
	runFixtureGit(t, fixture.gitPath, filepath.Dir(remote), "init", "--bare", remote)
	fixture.git("remote", "add", "empty", remote)

	branches, err := fixture.service.Branches(context.Background(), fixture.repo)
	if err != nil {
		t.Fatal(err)
	}
	for _, branch := range branches {
		if branch.Kind == "remote" {
			t.Fatalf("empty remote unexpectedly had a tracking ref: %+v", branches)
		}
	}
	remotes, err := fixture.service.Remotes(context.Background(), fixture.repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(remotes) != 1 || remotes[0] != "empty" {
		t.Fatalf("configured remotes = %#v", remotes)
	}

	record, err := fixture.service.Publish(context.Background(), fixture.repo, PublishRequest{Remote: "empty"})
	if err != nil {
		t.Fatal(err)
	}
	waitSucceeded(t, fixture.manager, record.ID)
	localHead := strings.TrimSpace(fixture.git("rev-parse", "HEAD"))
	remoteHead := strings.TrimSpace(runFixtureGit(t, fixture.gitPath, remote, "rev-parse", "refs/heads/main"))
	if remoteHead != localHead {
		t.Fatalf("first publish did not create remote branch: local=%s remote=%s", localHead, remoteHead)
	}

	branches, err = fixture.service.Branches(context.Background(), fixture.repo)
	if err != nil {
		t.Fatal(err)
	}
	foundLocal, foundTracking := false, false
	for _, branch := range branches {
		if branch.Kind == "local" && branch.Name == "main" && branch.Current {
			foundLocal = true
		}
		if branch.Kind == "remote" && branch.Name == "empty/main" {
			foundTracking = true
		}
	}
	if !foundLocal || !foundTracking {
		t.Fatalf("branch/ref behavior changed after publish: %+v", branches)
	}
}
