package parity

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

const (
	demoFixedGitDate = "2026-12-30T00:00:00Z"
	demoCmdTimeout   = 120 * time.Second
)

var (
	demoBriefIDRE   = regexp.MustCompile(`B-[0-9a-f]{16}`)
	demoElapsedMSRE = regexp.MustCompile(`"elapsedMs":(\s*)(\d+)`)
	demoDigitsRE    = regexp.MustCompile(`^[0-9]+$`)
)

type demoConfig struct {
	repoRoot string
	goBin    string
	nodeBin  string
}

type demoResult struct {
	code   int
	stdout string
	stderr string
}

func demoFindRepoRoot(t *testing.T) string {
	t.Helper()
	for _, candidate := range []string{
		filepath.Join("..", ".."),
		".",
	} {
		abs, err := filepath.Abs(candidate)
		if err != nil {
			continue
		}
		demoFile := filepath.Join(abs, "demo", "demo.ts")
		goMod := filepath.Join(abs, "go.mod")
		if info, err := os.Stat(demoFile); err == nil && !info.IsDir() {
			if modInfo, modErr := os.Stat(goMod); modErr == nil && !modInfo.IsDir() {
				return abs
			}
		}
	}
	t.Fatal("could not locate repository root containing go.mod and demo/demo.ts")
	return ""
}

func demoLoadConfig(t *testing.T) demoConfig {
	t.Helper()
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node not found: %v", err)
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Fatalf("git not found: %v", err)
	}
	root := demoFindRepoRoot(t)
	goBin := strings.TrimSpace(os.Getenv("PROOFMEMORY_DEMO_GO_BIN"))
	if goBin != "" {
		goBin, err = filepath.Abs(goBin)
		if err != nil {
			t.Fatalf("resolve PROOFMEMORY_DEMO_GO_BIN: %v", err)
		}
	} else {
		name := "proofmemory-demo"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		goBin = filepath.Join(t.TempDir(), name)
		build := exec.Command("go", "build", "-o", goBin, "./cmd/proofmemory-demo")
		build.Dir = root
		out, buildErr := build.CombinedOutput()
		if buildErr != nil {
			t.Fatalf("go build ./cmd/proofmemory-demo failed: %v\n%s", buildErr, string(out))
		}
	}
	return demoConfig{
		repoRoot: root,
		goBin:    goBin,
		nodeBin:  nodeBin,
	}
}

func demoCleanEnv(extra map[string]string) []string {
	drop := map[string]bool{
		"MEKO_API_KEY":         true,
		"MEKO_DATAPACK_ID":     true,
		"GIT_DIR":              true,
		"GIT_WORK_TREE":        true,
		"GIT_INDEX_FILE":       true,
		"GIT_COMMON_DIR":       true,
		"GIT_OBJECT_DIRECTORY": true,
		"GIT_AUTHOR_DATE":      true,
		"GIT_COMMITTER_DATE":   true,
	}
	for k := range extra {
		drop[strings.ToUpper(k)] = true
	}
	env := make([]string, 0, len(os.Environ())+len(extra))
	for _, kv := range os.Environ() {
		eq := strings.IndexByte(kv, '=')
		if eq <= 0 {
			continue
		}
		key := kv[:eq]
		if drop[key] || drop[strings.ToUpper(key)] {
			continue
		}
		env = append(env, kv)
	}
	for k, v := range extra {
		env = append(env, k+"="+v)
	}
	return env
}

func demoRun(t *testing.T, cwd, bin string, args []string, extraEnv map[string]string) demoResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), demoCmdTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = cwd
	cmd.Env = demoCleanEnv(extraEnv)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			t.Fatalf("exec %s %v failed in %s: %v", bin, args, cwd, err)
		}
	}
	return demoResult{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

func demoSnapshotState(t *testing.T, root string) map[string]string {
	t.Helper()
	snap := map[string]string{}
	for _, sub := range []string{"results", ".proofmemory"} {
		dir := filepath.Join(root, sub)
		info, err := os.Stat(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatalf("stat %s: %v", dir, err)
		}
		if !info.IsDir() {
			t.Fatalf("expected directory at %s", dir)
		}
		err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				return nil
			}
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				return readErr
			}
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return relErr
			}
			sum := sha256.Sum256(data)
			snap[filepath.ToSlash(rel)] = hex.EncodeToString(sum[:])
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}
	}
	return snap
}

func demoAssertSnapshotEqual(t *testing.T, label string, want, got map[string]string, allowed ...string) {
	t.Helper()
	skip := make(map[string]bool, len(allowed))
	for _, p := range allowed {
		skip[filepath.ToSlash(p)] = true
	}
	keys := map[string]bool{}
	for k := range want {
		keys[k] = true
	}
	for k := range got {
		keys[k] = true
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)
	for _, k := range sorted {
		if skip[k] {
			continue
		}
		w, wok := want[k]
		g, gok := got[k]
		if wok != gok || w != g {
			t.Errorf("%s unexpectedly changed %s (before=%v:%s after=%v:%s)", label, k, wok, w, gok, g)
		}
	}
}

func demoCopyFile(t *testing.T, src, dst string) {
	t.Helper()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read %s: %v", src, err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatalf("mkdir parent of %s: %v", dst, err)
	}
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		t.Fatalf("write %s: %v", dst, err)
	}
}

func demoNormalizeBrief(s string) string {
	return demoBriefIDRE.ReplaceAllString(s, "<BRIEF_ID>")
}

func demoNormalizeElapsedJSON(s string) string {
	return demoElapsedMSRE.ReplaceAllString(s, `"elapsedMs":${1}<MS>`)
}

func demoNormalizeStory(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		cells := strings.Split(line, " | ")
		if len(cells) == 11 && demoDigitsRE.MatchString(cells[9]) {
			cells[9] = "<MS>"
			lines[i] = strings.Join(cells, " | ")
		}
	}
	return strings.Join(lines, "\n")
}

func demoAssertOK(t *testing.T, label string, res demoResult) {
	t.Helper()
	if res.code != 0 {
		t.Fatalf("%s exited %d\nstdout: %s\nstderr: %s", label, res.code, res.stdout, res.stderr)
	}
	if res.stderr != "" {
		t.Errorf("%s unexpected stderr: %q", label, res.stderr)
	}
}

func TestDemoParity(t *testing.T) {
	cfg := demoLoadConfig(t)
	initial := demoSnapshotState(t, cfg.repoRoot)
	fixedEnv := map[string]string{
		"GIT_AUTHOR_DATE":    demoFixedGitDate,
		"GIT_COMMITTER_DATE": demoFixedGitDate,
	}

	cases := []struct {
		name      string
		tsScript  string
		goCmd     string
		env       map[string]string
		normalize func(string) string
	}{
		{name: "gate", tsScript: "demo/demo.ts", goCmd: "gate", env: fixedEnv},
		{name: "brief", tsScript: "demo/brief.ts", goCmd: "brief", env: fixedEnv, normalize: demoNormalizeBrief},
		{name: "handoff", tsScript: "demo/handoff.ts", goCmd: "handoff", env: fixedEnv, normalize: demoNormalizeElapsedJSON},
		{name: "story", tsScript: "demo/story.ts", goCmd: "story", normalize: demoNormalizeStory},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tsPath := filepath.Join(cfg.repoRoot, filepath.FromSlash(tc.tsScript))
			tsRes := demoRun(t, cfg.repoRoot, cfg.nodeBin, []string{tsPath}, tc.env)
			demoAssertOK(t, "ts "+tc.name, tsRes)
			demoAssertSnapshotEqual(t, "ts "+tc.name, initial, demoSnapshotState(t, cfg.repoRoot))

			goRes := demoRun(t, cfg.repoRoot, cfg.goBin, []string{tc.goCmd}, tc.env)
			demoAssertOK(t, "go "+tc.name, goRes)
			demoAssertSnapshotEqual(t, "go "+tc.name, initial, demoSnapshotState(t, cfg.repoRoot))

			tsOut := tsRes.stdout
			goOut := goRes.stdout
			if tc.normalize != nil {
				tsOut = tc.normalize(tsOut)
				goOut = tc.normalize(goOut)
			}
			if tsOut != goOut {
				t.Errorf("%s stdout mismatch:\n--- ts ---\n%s\n--- go ---\n%s", tc.name, tsOut, goOut)
			}
		})
	}

	t.Run("upgrade", func(t *testing.T) {
		upgradeRel := "results/transfer/proof-upgrade.json"
		upgradePath := filepath.Join(cfg.repoRoot, filepath.FromSlash(upgradeRel))
		origBytes, origErr := os.ReadFile(upgradePath)
		origExisted := origErr == nil
		if origErr != nil && !errors.Is(origErr, os.ErrNotExist) {
			t.Fatalf("read original %s: %v", upgradeRel, origErr)
		}
		var tsFileBytes []byte
		tsRes := func() demoResult {
			defer func() {
				if origExisted {
					cur, err := os.ReadFile(upgradePath)
					if err != nil || !bytes.Equal(cur, origBytes) {
						if writeErr := os.WriteFile(upgradePath, origBytes, 0o644); writeErr != nil {
							t.Errorf("restore %s: %v", upgradeRel, writeErr)
						}
					}
				} else if err := os.Remove(upgradePath); err != nil && !errors.Is(err, os.ErrNotExist) {
					t.Errorf("remove %s: %v", upgradeRel, err)
				}
			}()
			tsPath := filepath.Join(cfg.repoRoot, "demo", "proof-upgrade.ts")
			res := demoRun(t, cfg.repoRoot, cfg.nodeBin, []string{tsPath}, nil)
			demoAssertOK(t, "ts upgrade", res)
			demoAssertSnapshotEqual(t, "ts upgrade", initial, demoSnapshotState(t, cfg.repoRoot), upgradeRel)
			var readErr error
			tsFileBytes, readErr = os.ReadFile(upgradePath)
			if readErr != nil {
				t.Fatalf("read ts output %s: %v", upgradeRel, readErr)
			}
			return res
		}()

		goRoot := t.TempDir()
		demoCopyFile(t, filepath.Join(cfg.repoRoot, ".proofmemory", "ledger.jsonl"), filepath.Join(goRoot, ".proofmemory", "ledger.jsonl"))
		demoCopyFile(t, filepath.Join(cfg.repoRoot, "showcase", "src", "api", "invoices.js"), filepath.Join(goRoot, "showcase", "src", "api", "invoices.js"))
		demoCopyFile(t, filepath.Join(cfg.repoRoot, "showcase", "counterexamples", "remove-code.patch"), filepath.Join(goRoot, "showcase", "counterexamples", "remove-code.patch"))
		demoCopyFile(t, filepath.Join(cfg.repoRoot, "showcase", "counterexamples", "remove-message.patch"), filepath.Join(goRoot, "showcase", "counterexamples", "remove-message.patch"))
		if err := os.MkdirAll(filepath.Join(goRoot, "results", "transfer"), 0o755); err != nil {
			t.Fatalf("mkdir go results/transfer: %v", err)
		}
		goInitial := demoSnapshotState(t, goRoot)

		goRes := demoRun(t, goRoot, cfg.goBin, []string{"upgrade"}, nil)
		demoAssertOK(t, "go upgrade", goRes)
		demoAssertSnapshotEqual(t, "go upgrade temp root", goInitial, demoSnapshotState(t, goRoot), upgradeRel)
		demoAssertSnapshotEqual(t, "go upgrade repo root", initial, demoSnapshotState(t, cfg.repoRoot))

		goFileBytes, err := os.ReadFile(filepath.Join(goRoot, filepath.FromSlash(upgradeRel)))
		if err != nil {
			t.Fatalf("read go output %s: %v", upgradeRel, err)
		}
		if tsRes.stdout != goRes.stdout {
			t.Errorf("upgrade stdout mismatch:\n--- ts ---\n%s\n--- go ---\n%s", tsRes.stdout, goRes.stdout)
		}
		if !bytes.Equal(tsFileBytes, goFileBytes) {
			t.Errorf("upgrade file mismatch:\n--- ts ---\n%s\n--- go ---\n%s", string(tsFileBytes), string(goFileBytes))
		}
		if string(goFileBytes) != goRes.stdout {
			t.Errorf("upgrade file does not match stdout:\n--- file ---\n%s\n--- stdout ---\n%s", string(goFileBytes), goRes.stdout)
		}
	})
}
