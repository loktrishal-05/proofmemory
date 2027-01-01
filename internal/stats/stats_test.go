package stats

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func hashOf(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// cleanGitEnv keeps an inherited GIT_DIR or GIT_INDEX_FILE from redirecting
// git into this checkout. Setting GIT_CEILING_DIRECTORIES stops discovery at TempDir.
func cleanGitEnv(t *testing.T) {
	t.Helper()
	t.Setenv("GIT_CEILING_DIRECTORIES", os.TempDir())
	clearInheritedGit(t)
}

func clearInheritedGit(t *testing.T) {
	t.Helper()
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
}

// cleanEnv keeps PROOFMEMORY_STATS and Git overrides out of child processes.
func cleanEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		if key == EnvVar || strings.HasPrefix(strings.ToUpper(key), "GIT_") {
			continue
		}
		env = append(env, kv)
	}
	return env
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(cleanEnv(),
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.invalid",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.invalid",
	)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out.String())
	}
	return strings.TrimSpace(out.String())
}

func newRepo(t *testing.T) string {
	t.Helper()
	cleanGitEnv(t)
	dir := t.TempDir()
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	git(t, dir, "init", "--quiet")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a\n"), 0666); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "a.txt")
	git(t, dir, "commit", "--quiet", "-m", "init")
	return dir
}

func TestOffByDefault(t *testing.T) {
	repo := newRepo(t)
	t.Setenv(EnvVar, "")
	if err := Record(repo, EventFor("brief show", []byte("hello"), 5)); err != nil {
		t.Fatalf("disabled record: %v", err)
	}
	t.Setenv(EnvVar, "0")
	if err := Record(repo, EventFor("brief show", []byte("hello"), 5)); err != nil {
		t.Fatalf("disabled record: %v", err)
	}
	t.Setenv(EnvVar, "true")
	if err := Record(repo, EventFor("brief show", []byte("hello"), 5)); err != nil {
		t.Fatalf("disabled record: %v", err)
	}
	if Enabled() {
		t.Fatal("only PROOFMEMORY_STATS=1 may enable recording")
	}
	file, err := Path(repo)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); err == nil || !os.IsNotExist(err) {
		t.Fatalf("stats file exists when recording is off: %v", err)
	}
	t.Setenv(EnvVar, "1")
	if !Enabled() {
		t.Fatal("PROOFMEMORY_STATS=1 must enable recording")
	}
}

func TestRecordWritesOneLineWithHashesOnly(t *testing.T) {
	repo := newRepo(t)
	t.Setenv(EnvVar, "1")
	output := []byte("some text a user typed")
	if err := Record(repo, EventFor("recall", output, 12)); err != nil {
		t.Fatal(err)
	}
	file, err := Path(repo)
	if err != nil {
		t.Fatal(err)
	}
	common := git(t, repo, "rev-parse", "--path-format=absolute", "--git-common-dir")
	wantFile, err := filepath.Rel(common, file)
	if err != nil || filepath.ToSlash(wantFile) != "proofmemory/"+FileName {
		t.Fatalf("stats path %q is not under %q", file, common)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if n := bytes.Count(data, []byte("\n")); n != 1 {
		t.Fatalf("want one JSON line, got %d: %s", n, data)
	}
	if !bytes.HasSuffix(data, []byte("\n")) {
		t.Fatalf("line is missing its newline: %s", data)
	}
	for _, text := range []string{"some text", "a user typed", repo, "a.txt"} {
		if bytes.Contains(data, []byte(text)) {
			t.Fatalf("stats line stored %q: %s", text, data)
		}
	}
	want := `{"bytes":22,"command":"recall","millis":12,"sha256":"` + hashOf(string(output)) + `"}`
	if got := strings.TrimSuffix(string(data), "\n"); got != want {
		t.Fatalf("line %s, want %s", got, want)
	}
}

func TestRecordAcceptsEmptyOutputAndRejectsBadNames(t *testing.T) {
	repo := newRepo(t)
	t.Setenv(EnvVar, "1")
	if err := Record(repo, EventFor("empty", nil, 0)); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", "   ", "a/b", "x\\y", "tab\tname", strings.Repeat("a", 81)} {
		if err := Record(repo, EventFor(name, []byte("x"), 1)); err == nil {
			t.Errorf("command name %q was accepted", name)
		}
	}
	summary, err := Show(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(summary.Commands) != 1 {
		t.Fatalf("only the empty command should be stored, got %v", summary.Commands)
	}
	got := summary.Commands["empty"]
	if got == nil || got.Calls != 1 || got.Bytes != 0 || got.Millis != 0 {
		t.Fatalf("empty command summary %+v", got)
	}
	if _, ok := summary.Commands[""]; ok {
		t.Fatal("empty command name was stored")
	}
}

func TestSummaryCountsRepeatedReadsByCommandAndHash(t *testing.T) {
	repo := newRepo(t)
	t.Setenv(EnvVar, "1")
	brief := []byte("goal one")
	other := []byte("goal two")
	calls := []Event{
		EventFor("brief show", brief, 10),
		EventFor("brief show", other, 20),
		EventFor("brief show", brief, 30),
		EventFor("brief show", brief, 40),
		EventFor("recall", brief, 7),
		// The same bytes under another command are a first read, not a repeat.
		Event{Command: "map", Bytes: 100, Millis: 1, OutputHash: "not-a-hash"},
		Event{Command: "map", Bytes: 100, Millis: 1, OutputHash: "not-a-hash"},
		// An unknown output is never repeated, even with the same size.
		Event{Command: "show", Bytes: 9, Millis: 2},
		Event{Command: "show", Bytes: 9, Millis: 2},
		Event{Command: "show", Bytes: 9, Millis: 2, OutputHash: zeroHash},
	}
	for _, event := range calls {
		if err := Record(repo, event); err != nil {
			t.Fatal(err)
		}
	}
	summary, err := Show(repo)
	if err != nil {
		t.Fatal(err)
	}
	briefs := summary.Commands["brief show"]
	if briefs.Calls != 4 || briefs.Bytes != 32 || briefs.Millis != 100 {
		t.Fatalf("brief show totals %+v", briefs)
	}
	if briefs.Repeated != 2 || briefs.RepeatedBytes != 16 {
		t.Fatalf("brief show repeated %+v", briefs)
	}
	recall := summary.Commands["recall"]
	if recall.Calls != 1 || recall.Bytes != 8 || recall.Repeated != 0 || recall.RepeatedBytes != 0 {
		t.Fatalf("recall must not repeat another command's hash: %+v", recall)
	}
	mapped := summary.Commands["map"]
	if mapped.Calls != 2 || mapped.Bytes != 200 || mapped.Repeated != 0 || mapped.RepeatedBytes != 0 {
		t.Fatalf("unknown output hash counted as repeated: %+v", mapped)
	}
	shown := summary.Commands["show"]
	if shown.Calls != 3 || shown.Bytes != 27 || shown.Repeated != 0 || shown.RepeatedBytes != 0 {
		t.Fatalf("unknown output counted as repeated: %+v", shown)
	}
}

func TestShowOfMissingFileIsEmpty(t *testing.T) {
	repo := newRepo(t)
	summary, err := Show(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(summary.Commands) != 0 {
		t.Fatalf("want an empty summary, got %v", summary.Commands)
	}
}

func TestDamagedLinesAreSkipped(t *testing.T) {
	hash := hashOf("x")
	data := strings.Join([]string{
		`{"command":"list","bytes":10,"millis":1,"sha256":"` + hash + `"}`,
		`not json`,
		`[1,2,3]`,
		`{"command":"list","bytes":-4,"millis":1,"sha256":null}`,
		`{"command":"list","bytes":1.5,"millis":1,"sha256":null}`,
		`{"command":"list","bytes":10,"millis":1,"sha256":"` + strings.ToUpper(hash) + `"}`,
		`{"command":"other","bytes":3,"millis":2,"sha256":null}`,
		`{"command":"list","bytes":10,"millis":1,"sha256":null,"path":"secret","query":"secret"}`,
		`{"command":"list","bytes":10,"millis":1,"sha256":"` + zeroHash + `"}`,
		`{"command":"list","bytes":10,"millis":1,"sha256":"short"}`,
		`{"command":"list","bytes":10,"millis":1,"sha256":"` + hash + `"}`,
		`not json after the last newline`,
	}, "\n")
	summary := Summarize([]byte(data))
	list := summary.Commands["list"]
	if list == nil {
		t.Fatalf("list was not counted: %v", summary.Commands)
	}
	// Valid lines: the first, the uppercase hash, the one with extra keys and
	// the same hash again. The negatives, the fraction, the short hash and the
	// damaged tail are skipped.
	if list.Calls != 4 || list.Bytes != 40 || list.Millis != 4 {
		t.Fatalf("list totals %+v", list)
	}
	// The first hash repeats as an uppercase copy and again at the end, with
	// the first and last bytes still counted once each.
	if list.Repeated != 2 || list.RepeatedBytes != 20 {
		t.Fatalf("list repeated %+v", list)
	}
	other := summary.Commands["other"]
	if other == nil || other.Calls != 1 || other.Repeated != 0 {
		t.Fatalf("other totals %+v", other)
	}
}

func TestUnterminatedLastLineIsDropped(t *testing.T) {
	hash := hashOf("x")
	summary := Summarize([]byte(`{"command":"list","bytes":10,"millis":1,"sha256":"` + hash + `"}`))
	if len(summary.Commands) != 0 {
		t.Fatalf("an unterminated line was counted: %v", summary.Commands)
	}
}

func TestRecordFailureReturnsErrorWithoutPanicking(t *testing.T) {
	repo := newRepo(t)
	t.Setenv(EnvVar, "1")
	file, err := Path(repo)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0777); err != nil {
		t.Fatal(err)
	}
	// A directory where the stats file belongs makes every append fail.
	if err := os.Mkdir(file, 0777); err != nil {
		t.Fatal(err)
	}
	if err := Record(repo, EventFor("list", []byte("x"), 1)); err == nil {
		t.Fatal("Record should report the unusable stats file")
	}
	// A directory that is not a repository has no stats path either.
	notRepo := t.TempDir()
	clearInheritedGit(t)
	if err := Record(notRepo, EventFor("list", []byte("x"), 1)); err == nil {
		t.Fatal("Record should report a directory without a common Git dir")
	}
}

func TestRefusesTrackableGitDirectory(t *testing.T) {
	cleanGitEnv(t)
	repo := t.TempDir()
	git(t, repo, "init", "--quiet")
	// Force a repository whose common Git directory is .git inside the checkout.
	file, err := Path(repo)
	if err != nil {
		t.Fatalf("an ordinary .git inside the checkout is the normal case: %v", err)
	}
	if filepath.Base(filepath.Dir(filepath.Dir(file))) != ".git" {
		t.Fatalf("stats path %q is not under the common .git directory", file)
	}
	// A custom Git directory inside the checkout could itself be staged.
	common := filepath.Join(repo, "inner-common.git")
	git(t, repo, "init", "--quiet", "--separate-git-dir", common, repo)
	clearInheritedGit(t)
	git(t, repo, "-C", repo, "config", "core.bare", "false")
	// Run from inside the repository so discovery uses it, not a parent.
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(repo); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(old)
	if _, err := Path("."); err == nil {
		t.Fatal("stats were allowed inside a trackable Git directory in the checkout")
	}
}

func TestWorktreesShareTheCommonStatsFile(t *testing.T) {
	repo := newRepo(t)
	worktree := filepath.Join(t.TempDir(), "tree")
	git(t, repo, "worktree", "add", "--detach", "--quiet", worktree)
	mainFile, err := Path(repo)
	if err != nil {
		t.Fatal(err)
	}
	treeFile, err := Path(worktree)
	if err != nil {
		t.Fatal(err)
	}
	if mainFile != treeFile {
		t.Fatalf("worktree stats path %q, want the common file %q", treeFile, mainFile)
	}
	t.Setenv(EnvVar, "1")
	if err := Record(repo, EventFor("brief check", []byte("same"), 4)); err != nil {
		t.Fatal(err)
	}
	if err := Record(worktree, EventFor("brief check", []byte("same"), 4)); err != nil {
		t.Fatal(err)
	}
	summary, err := Show(repo)
	if err != nil {
		t.Fatal(err)
	}
	check := summary.Commands["brief check"]
	if check == nil || check.Calls != 2 || check.Repeated != 1 || check.RepeatedBytes != 4 {
		t.Fatalf("worktree calls not added to the common summary: %+v", check)
	}
}

func TestRecordRefusesHardLinkedStatsFile(t *testing.T) {
	repo := newRepo(t)
	file, err := Path(repo)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0777); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.jsonl")
	if err := os.WriteFile(outside, nil, 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(outside, file); err != nil {
		t.Skipf("cannot create a hard link here: %v", err)
	}
	t.Setenv(EnvVar, "1")
	if err := Record(repo, EventFor("list", []byte("x"), 1)); err == nil {
		t.Fatal("Record wrote through a hard link")
	}
	data, err := os.ReadFile(outside)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 0 {
		t.Fatalf("wrote through a hard link: %s", data)
	}
}
