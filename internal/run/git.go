package run

import (
	"crypto/rand"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

var ErrTrackedSymlink = errors.New("Proof checkout contains a tracked symbolic link")

var gitConfig = []string{"-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false", "-c", "core.autocrlf=false"}

func git(dir string, args []string, env []string, limit int) (string, error) {
	file, err := gitExecutable(env)
	if err != nil {
		return "", err
	}
	config := append([]string{}, gitConfig...)
	if len(args) > 0 && (args[0] == "apply" || args[0] == "reset" || (args[0] == "worktree" && len(args) > 1 && args[1] == "add")) {
		if env == nil {
			env = os.Environ()
		}
		proofEnv := make([]string, 0, len(env)+2)
		for _, entry := range env {
			key, _, _ := strings.Cut(entry, "=")
			if !strings.EqualFold(key, "GIT_CONFIG") {
				proofEnv = append(proofEnv, entry)
			}
		}
		env = append(proofEnv, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
		keys, err := git(dir, []string{"config", "--includes", "--null", "--name-only", "--list"}, env, limit)
		if err != nil {
			return "", err
		}
		seen := make(map[string]bool)
		for key := range strings.SplitSeq(keys, "\x00") {
			if !strings.HasPrefix(key, "filter.") || seen[key] {
				continue
			}
			seen[key] = true
			switch key[strings.LastIndexByte(key, '.')+1:] {
			case "clean", "smudge", "process":
				config = append(config, "-c", key+"=")
			case "required":
				config = append(config, "-c", key+"=false")
			}
		}
	}
	cmd := exec.Command(file, append(config, args...)...)
	cmd.Args[0] = "git"
	cmd.Dir = dir
	cmd.Env = env
	return execute(cmd, "git", limit, 0, false)
}

// exec.Command looks up a bare name before cmd.Env is assigned.
func gitExecutable(env []string) (string, error) {
	for i := len(env) - 1; i >= 0; i-- {
		key, path, ok := strings.Cut(env[i], "=")
		if !ok || !(key == "PATH" || runtime.GOOS == "windows" && strings.EqualFold(key, "PATH")) {
			continue
		}
		for _, dir := range filepath.SplitList(path) {
			if filepath.IsAbs(dir) {
				if exe, err := exec.LookPath(filepath.Join(dir, "git")); err == nil {
					return exe, nil
				}
			}
		}
		return "", &CommandError{Command: "git", Code: "ENOENT", ExitCode: -1, message: "spawn git ENOENT", cause: exec.ErrNotFound}
	}
	return "git", nil
}

func Git(dir string, args []string, env []string) (string, error) {
	return git(dir, args, env, maxOutput)
}

func gitValue(dir string, args ...string) (string, error) {
	out, err := Git(dir, args, nil)
	return jsjson.TrimSpace(out), err
}

func RepoRoot(dir string) (string, error) {
	return gitValue(dir, "rev-parse", "--show-toplevel")
}

func CommonDir(repo string) (string, error) {
	return gitValue(repo, "rev-parse", "--path-format=absolute", "--git-common-dir")
}

func ResolveCommit(repo, ref string) (string, error) {
	return gitValue(repo, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
}

func StagedCommit(repo, base string) (string, error) {
	index, err := gitValue(repo, "rev-parse", "--path-format=absolute", "--git-path", "index")
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "proofmemory-index-")
	if err != nil {
		return "", err
	}
	return stagedCommit(repo, base, index, dir)
}

func stagedCommit(repo, base, index, dir string) (commit string, err error) {
	defer func() {
		if removeErr := os.RemoveAll(dir); removeErr != nil {
			err = removeErr
		}
	}()
	copyPath := filepath.Join(dir, "index")
	if err := copyIndex(index, copyPath); err != nil {
		return "", err
	}
	const nodeDefaultBuffer = 1024 * 1024
	tree, err := git(repo, []string{"write-tree"}, append(os.Environ(), "GIT_INDEX_FILE="+copyPath), nodeDefaultBuffer)
	if err != nil {
		return "", err
	}
	tree = jsjson.TrimSpace(tree)
	old, err := gitValue(repo, "rev-parse", base+"^{tree}")
	if err != nil {
		return "", err
	}
	if old == tree {
		return base, nil
	}
	return gitValue(repo, "-c", "user.name=ProofMemory", "-c", "user.email=review@example.invalid",
		"commit-tree", tree, "-p", base, "-m", "Review staged changes")
}

func copyIndex(from, to string) error {
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.Create(to)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	closeErr := dst.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func worktree(repo, lock string, args ...string) (err error) {
	deadline := time.Now().Add(60 * time.Second)
	var transientSince time.Time
	for {
		err := os.Mkdir(lock, 0777)
		if err == nil {
			break
		}
		if errors.Is(err, os.ErrExist) {
			transientSince = time.Time{}
		} else if errors.Is(err, syscall.EBUSY) || isTransientMkdirError(err) {
			// On Windows, mkdir on a directory still in DELETE_PENDING returns
			// ERROR_ACCESS_DENIED (5) rather than ERROR_ALREADY_EXISTS.
			if transientSince.IsZero() {
				transientSince = time.Now()
			} else if time.Since(transientSince) >= 5*time.Second {
				return err
			}
		} else {
			return err
		}
		if !time.Now().Before(deadline) {
			return err
		}
		time.Sleep(25 * time.Millisecond)
	}
	defer func() {
		// os.Remove handles long Windows paths. Keep the first error.
		if removeErr := os.Remove(lock); removeErr != nil && err == nil {
			err = removeErr
		}
	}()
	_, err = Git(repo, append([]string{"worktree"}, args...), nil)
	return err
}

// Node's mkdtemp suffix is six characters. Its length affects truncated TAP diagnostics.
func worktreeParent() (string, error) {
	for range 100 {
		parent := filepath.Join(os.TempDir(), "proofmemory-"+rand.Text()[:6])
		err := os.Mkdir(parent, 0700)
		if !errors.Is(err, os.ErrExist) {
			return parent, err
		}
	}
	return "", os.ErrExist
}

func WithWorktree[T any](repo, commit string, use func(string) (T, error)) (result T, err error) {
	common, err := CommonDir(repo)
	if err != nil {
		return result, err
	}
	lock := filepath.Join(common, "proofmemory-worktree.lock")
	parent, err := worktreeParent()
	if err != nil {
		return result, err
	}
	parent, err = filepath.EvalSymlinks(parent)
	if err != nil {
		return result, err
	}
	defer func() {
		if removeErr := removeWorktreeParent(parent); removeErr != nil {
			err = removeErr
			return
		}
		_ = worktree(repo, lock, "prune")
	}()
	dir := filepath.Join(parent, "tree")
	if err := worktree(repo, lock, "add", "--no-checkout", "--detach", "--quiet", dir, commit); err != nil {
		return result, err
	}
	defer func() { _ = worktree(repo, lock, "remove", "--force", dir) }()
	tree, err := Git(dir, []string{"ls-tree", "-r", "-z", "HEAD"}, nil)
	if err != nil {
		return result, err
	}
	for entry := range strings.SplitSeq(tree, "\x00") {
		if strings.HasPrefix(entry, "120000 ") {
			return result, ErrTrackedSymlink
		}
	}
	if _, err := Git(dir, []string{"reset", "--hard", "--quiet", "HEAD"}, nil); err != nil {
		return result, err
	}
	return use(dir)
}

func removeWorktreeParent(parent string) error {
	for attempt := 0; ; attempt++ {
		err := os.RemoveAll(parent)
		if err == nil || attempt == 5 || !retryRemove(err) {
			return err
		}
		time.Sleep(time.Duration(attempt+1) * 100 * time.Millisecond)
	}
}

func retryRemove(err error) bool {
	return errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EBUSY) ||
		errors.Is(err, syscall.ENOTEMPTY) || errors.Is(err, syscall.EMFILE) ||
		errors.Is(err, syscall.ENFILE) || isSharingViolation(err)
}
