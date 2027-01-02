package run

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func proofRepo(t *testing.T) (string, func(...string) string) {
	t.Helper()
	repo := t.TempDir()
	gitOK := func(args ...string) string {
		t.Helper()
		out, err := Git(repo, args, nil)
		if err != nil {
			t.Fatalf("git %v: %v", args[0], err)
		}
		return strings.TrimSpace(out)
	}
	gitOK("init", "--quiet")
	gitOK("config", "user.name", "Proof")
	gitOK("config", "user.email", "proof@example.test")
	return repo, gitOK
}

func TestWorktreeRefusesTrackedSymlink(t *testing.T) {
	_, gitOK := proofRepo(t)
	gitOK("config", "core.symlinks", "false")
	blob := gitOK("hash-object", "-w", "--", ".git/HEAD")
	gitOK("update-index", "--add", "--cacheinfo", "120000,"+blob+",tracked-link")
	commit := gitOK("commit-tree", gitOK("write-tree"), "-m", "fixture")
	repo := gitOK("rev-parse", "--show-toplevel")
	_, err := WithWorktree(repo, commit, func(string) (bool, error) {
		t.Error("proof started in a checkout containing a tracked symlink")
		return true, nil
	})
	if !errors.Is(err, ErrTrackedSymlink) {
		t.Fatalf("expected tracked symlink error, got %v", err)
	}
}

func TestProofGitIgnoresGlobalAndSystemFilters(t *testing.T) {
	repo, gitOK := proofRepo(t)
	for name, content := range map[string]string{".gitattributes": "sample filter=fixture\n", "sample": "before\n"} {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	gitOK("add", ".gitattributes", "sample")
	commit := gitOK("commit-tree", gitOK("write-tree"), "-m", "fixture")
	config := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(config, []byte("[filter \"fixture\"]\nrequired = true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, variable := range []string{"GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM", "local"} {
		t.Run(variable, func(t *testing.T) {
			t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
			t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
			t.Setenv("GIT_CONFIG_NOSYSTEM", "0")
			if variable == "local" {
				gitOK("config", "filter.fixture.required", "true")
				gitOK("config", "filter.fixture.clean", "git version")
				gitOK("config", "filter.fixture.smudge", "git version")
			} else {
				t.Setenv(variable, config)
			}
			if got := gitOK("config", "--get", "filter.fixture.required"); got != "true" {
				t.Fatalf("expected synthetic config outside proof commands, got %q", got)
			}
			_, err := WithWorktree(repo, commit, func(dir string) (string, error) {
				content, err := os.ReadFile(filepath.Join(dir, "sample"))
				if err != nil || string(content) != "before\n" {
					t.Fatalf("unfiltered checkout: %q, %v", content, err)
				}
				patch := "diff --git a/sample b/sample\n--- a/sample\n+++ b/sample\n@@ -1 +1 @@\n-before\n+after\n"
				file := filepath.Join(t.TempDir(), "fixture.patch")
				if err := os.WriteFile(file, []byte(patch), 0600); err != nil {
					return "", err
				}
				if _, err := Git(dir, []string{"apply", "--index", "--", file}, os.Environ()); err != nil {
					return "", err
				}
				staged, err := Git(dir, []string{"show", ":sample"}, nil)
				if err == nil && staged != "after\n" {
					t.Errorf("unfiltered patch result: %q", staged)
				}
				return staged, err
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestInterruptedTestDiscardsTAP(t *testing.T) {
	const report = "not ok 1 - example\n  ---\n  code: 'ERR_ASSERTION'\n  ...\n# tests 1\n# fail 1\n# cancelled 0\n# skipped 0\n# todo 0\n"
	if ReadTAP(report).Outcome != "fail" {
		t.Fatal("fixture must parse as an assertion failure")
	}
	for _, err := range []*CommandError{
		{Code: "ERR_CHILD_PROCESS_STDIO_MAXBUFFER"},
		{Killed: true},
		{Signal: "SIGTERM"},
	} {
		got := testResult(report, err)
		if got.Outcome != "error" || got.FailedAssertions != nil || len(got.Passed) != 0 {
			t.Errorf("interrupted process produced evidence: %+v", got)
		}
	}
}

func TestMapLimitWaitsForStartedBatch(t *testing.T) {
	want := errors.New("first error")
	release := make(chan struct{})
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := MapLimit([]int{0, 1}, func(i int) (int, error) {
			if i == 0 {
				<-started
				return 0, want
			}
			close(started)
			<-release
			return 0, nil
		})
		done <- err
	}()
	<-started
	select {
	case <-done:
		close(release)
		t.Fatal("returned while a worker was still running")
	case <-time.After(50 * time.Millisecond):
		close(release)
	}
	if err := <-done; err != want {
		t.Fatalf("got %v, want %v", err, want)
	}
}
