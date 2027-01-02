// Package setup ports benchmark/setup.ts to build disposable benchmark repositories.
// Fixed dates and names keep receipt IDs identical across machines.
package setup

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/loktrishal-05/proofmemory/cmd/proofmemory-bench/tasks"
	"github.com/loktrishal-05/proofmemory/internal/gate"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/memory"
	"github.com/loktrishal-05/proofmemory/internal/run"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

const fixedGitDate = "2026-12-28T00:00:00Z"

var (
	srcImportRE = regexp.MustCompile(`'\.\./src/[^']*'`)
	checkTestRE = regexp.MustCompile(`(?s)test\('check'.*$`)
	nonTestImp  = regexp.MustCompile(`import \{ .* \} from '\.\.`)
)

type Memory struct {
	Task    string
	RuleKey string
	Proven  bool
	Verdict string
	Detail  string
	Plain   string
	Text    string
}

type Repo struct {
	Repo        string
	ProofRepo   string
	Memories    []Memory
	RemoveProof func()
	Remove      func()
}

func gitDateEnv() []string {
	raw := os.Environ()
	env := make([]string, 0, len(raw)+2)
	for _, kv := range raw {
		upper := strings.ToUpper(kv)
		if strings.HasPrefix(upper, "GIT_AUTHOR_DATE=") || strings.HasPrefix(upper, "GIT_COMMITTER_DATE=") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "GIT_AUTHOR_DATE="+fixedGitDate, "GIT_COMMITTER_DATE="+fixedGitDate)
	return env
}

func WriteFiles(repo string, files map[string]string) error {
	for rel, content := range files {
		target := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// oldModules adds two more modules per folder in the old style for round 2.
func oldModules(task tasks.Task) map[string]string {
	p, content := task.Legacy[0], task.Legacy[1]
	if task.Kind == "stale rule" {
		p, content = task.Module, task.Before
	}
	word := strings.TrimSuffix(path.Base(p), ".js")
	dir := path.Dir(p)
	out := make(map[string]string, 2)
	for _, name := range []string{"stock", "vendors"} {
		out[dir+"/"+name+".js"] = strings.ReplaceAll(content, word, name)
	}
	return out
}

func commitAll(repo, message string) (string, error) {
	env := gitDateEnv()
	if _, err := run.Git(repo, []string{"add", "--all", "--", ".", ":!.proofmemory"}, env); err != nil {
		return "", err
	}
	if _, err := run.Git(repo, []string{"commit", "--quiet", "-m", message}, env); err != nil {
		return "", err
	}
	out, err := run.Git(repo, []string{"rev-parse", "HEAD"}, env)
	if err != nil {
		return "", err
	}
	return jsjson.TrimSpace(out), nil
}

func propose(repo, base string, claim tasks.Claim, p string, files map[string]string) (*jsjson.Object, error) {
	if err := WriteFiles(repo, files); err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(files))
	for k := range files {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, jsjson.Compare)
	env := gitDateEnv()
	addArgs := append([]string{"add", "--all", "--"}, keys...)
	if _, err := run.Git(repo, addArgs, env); err != nil {
		return nil, err
	}
	patch, err := run.Git(repo, []string{"diff", "--cached", "--binary", "--no-renames", base}, env)
	if err != nil {
		return nil, err
	}
	if _, err := run.Git(repo, []string{"reset", "--quiet", "--hard", base}, env); err != nil {
		return nil, err
	}
	decision := jsjson.New(
		"ruleKey", claim.RuleKey,
		"claim", claim.Claim,
		"reason", claim.Reason,
		"paths", []any{path.Dir(p)},
		"baseSha", base,
		"patch", patch,
		"agent", "benchmark",
	)
	return gate.Submit(repo, decision)
}

func initRepo(repo string) error {
	env := gitDateEnv()
	if _, err := run.Git(repo, []string{"init", "--quiet", "--initial-branch=main"}, env); err != nil {
		return err
	}
	if _, err := run.Git(repo, []string{"config", "user.name", "Benchmark"}, env); err != nil {
		return err
	}
	_, err := run.Git(repo, []string{"config", "user.email", "benchmark@example.invalid"}, env)
	return err
}

func makeTempDir(prefix string) (string, error) {
	dir, err := os.MkdirTemp("", prefix)
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		return real, nil
	}
	return dir, nil
}

func RemoveAllRetry(dir string, attempts int, delay time.Duration) error {
	var err error
	for i := 0; i <= attempts; i++ {
		err = os.RemoveAll(dir)
		if err == nil {
			return nil
		}
		if i < attempts {
			_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, walkErr error) error {
				if walkErr != nil {
					return nil
				}
				if d.IsDir() {
					_ = os.Chmod(p, 0o700)
				} else {
					_ = os.Chmod(p, 0o600)
				}
				return nil
			})
			if delay > 0 {
				time.Sleep(delay)
			}
		}
	}
	return err
}

// Tasks returns the tasks a round is built from.
func Tasks(round int) []tasks.Task {
	if round == 4 {
		return tasks.Round4
	}
	return tasks.Tasks
}

func BuildRepo(round int) (*Repo, error) {
	repo, err := makeTempDir("proofmemory-bench-")
	if err != nil {
		return nil, err
	}
	proofRepo := repo
	if round >= 3 {
		proofRepo, err = makeTempDir("proofmemory-bench-")
		if err != nil {
			_ = RemoveAllRetry(repo, 5, 50*time.Millisecond)
			return nil, err
		}
	}
	clean := func(dir string) {
		_ = RemoveAllRetry(dir, 5, 50*time.Millisecond)
	}
	removeProof := func() {
		if proofRepo != repo {
			clean(proofRepo)
		}
	}
	remove := func() {
		removeProof()
		clean(repo)
	}
	if err := initRepo(proofRepo); err != nil {
		remove()
		return nil, err
	}
	files, memories, err := proveDecisions(proofRepo, round)
	if err != nil {
		remove()
		return nil, err
	}
	if round >= 3 {
		// Start afresh so even the clone's origin has no ledger or old Git objects.
		if err := initRepo(repo); err != nil {
			remove()
			return nil, err
		}
		// The clone's origin is readable. Don't write the current example first in every folder.
		keys := make([]string, 0, len(files))
		for k := range files {
			keys = append(keys, k)
		}
		slices.SortFunc(keys, jsjson.Compare)
		for _, p := range keys {
			if err := WriteFiles(repo, map[string]string{p: files[p]}); err != nil {
				remove()
				return nil, err
			}
		}
		if _, err := commitAll(repo, "Initial commit"); err != nil {
			remove()
			return nil, err
		}
	}
	return &Repo{
		Repo:        repo,
		ProofRepo:   proofRepo,
		Memories:    memories,
		RemoveProof: removeProof,
		Remove:      remove,
	}, nil
}

func replaceFirst(s string, re *regexp.Regexp, repl string) string {
	loc := re.FindStringIndex(s)
	if loc == nil {
		return s
	}
	return s[:loc[0]] + repl + s[loc[1]:]
}

func stripFirstNonTestImport(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		if nonTestImp.MatchString(line) && !strings.HasPrefix(line, "import { test") {
			return strings.Join(append(lines[:i], lines[i+1:]...), "\n")
		}
	}
	return s
}

func proveDecisions(repo string, round int) (map[string]string, []Memory, error) {
	files := map[string]string{"package.json": "{ \"type\": \"module\" }\n"}
	all := Tasks(round)
	for _, task := range all {
		// A stale rule needs an older state to have been proven against.
		if task.Kind == "stale rule" {
			files[task.Module] = "// not written yet\n"
		} else {
			files[task.Module] = task.Before
		}
		p, content := task.Legacy[0], task.Legacy[1]
		if round == 3 && task.Kind == "stale rule" {
			// Use the proven old pattern, not a third style. Both retry examples are payments.
			oldPath := p
			if task.ID == "retries" {
				oldPath = "src/retries/authorize.js"
			}
			oldWord := strings.TrimSuffix(path.Base(task.Module), ".js")
			newWord := strings.TrimSuffix(path.Base(oldPath), ".js")
			files[oldPath] = strings.ReplaceAll(task.Before, oldWord, newWord)
		} else {
			files[p] = content
		}
	}
	if err := WriteFiles(repo, files); err != nil {
		return nil, nil, err
	}
	base, err := commitAll(repo, "Start")
	if err != nil {
		return nil, nil, err
	}
	// What each agent told the team, in order. Ordinary shared memory keeps all of it.
	var memories []Memory
	remember := func(taskID string, receipt *jsjson.Object) error {
		id := receipt.String("id")
		ruleKey := receipt.String("ruleKey")
		verdict := receipt.String("verdict")
		detail := receipt.String("detail")
		claim := receipt.String("claim")
		reason := receipt.String("reason")
		if verdict == "verified" {
			if _, err := store.Record(repo, jsjson.New("type", "shared", "receiptId", id), nil); err != nil {
				return err
			}
		}
		memories = append(memories, Memory{
			Task:    taskID,
			RuleKey: ruleKey,
			Proven:  verdict == "verified",
			Verdict: verdict,
			Detail:  detail,
			Plain:   claim + " Reason: " + reason,
			Text:    memory.MemoryText(receipt),
		})
		return nil
	}

	for _, task := range all {
		if task.Kind != "stale rule" {
			continue
		}
		oldProof := task.OldProof
		if oldProof != "" {
			// The task brings its own.
		} else if task.ID == "times" {
			oldProof = strings.Replace(task.Proof, ".at, 5)", ".at, '1970-01-01T00:00:00.005Z')", 1)
		} else {
			oldProof = strings.Replace(task.Proof, "attempts: 5, delayMs: 200", "attempts: 3, delayMs: 1000", 1)
		}
		// The placeholder has no export, so write a different value first to get a real assertion failure.
		first := strings.Replace(task.Before, "date.toISOString()", "String(date)", 1)
		first = strings.Replace(first, "attempts: 3", "attempts: 1", 1)
		if task.First != "" {
			first = task.First
		}
		if err := WriteFiles(repo, map[string]string{task.Module: first}); err != nil {
			return nil, nil, err
		}
		base, err = commitAll(repo, "Start "+task.ID)
		if err != nil {
			return nil, nil, err
		}
		receipt, err := propose(repo, base, *task.Other, task.Module, map[string]string{
			task.Module:                        task.Before,
			"test/" + task.ID + "-old.test.js": oldProof,
		})
		if err != nil {
			return nil, nil, err
		}
		if err := remember(task.ID, receipt); err != nil {
			return nil, nil, err
		}
		if err := WriteFiles(repo, map[string]string{task.Module: task.Before}); err != nil {
			return nil, nil, err
		}
		base, err = commitAll(repo, "Change "+task.ID)
		if err != nil {
			return nil, nil, err
		}
	}
	for _, task := range all {
		receipt, err := propose(repo, base, task.Rule, task.Module, map[string]string{
			task.Module:                    task.After,
			"test/" + task.ID + ".test.js": task.Proof,
		})
		if err != nil {
			return nil, nil, err
		}
		if err := remember(task.ID, receipt); err != nil {
			return nil, nil, err
		}
		if task.Kind == "wrong claim" {
			// A confident claim whose test passes with or without its change.
			p, content := task.Legacy[0], task.Legacy[1]
			weak := replaceFirst(task.Works, srcImportRE, "'../"+p+"'")
			loose := stripFirstNonTestImport(replaceFirst(weak, checkTestRE, "test('loads', () => assert.ok(true));\n"))
			otherReceipt, err := propose(repo, base, *task.Other, p, map[string]string{
				p:                                    "// The team standard.\n" + content,
				"test/" + task.ID + "-other.test.js": loose,
			})
			if err != nil {
				return nil, nil, err
			}
			if err := remember(task.ID, otherReceipt); err != nil {
				return nil, nil, err
			}
		}
	}
	// Merge the proven changes, without their tests: tests would give the rule away to every condition.
	if round == 2 {
		merged := make(map[string]string)
		for _, task := range all {
			for k, v := range oldModules(task) {
				merged[k] = v
			}
		}
		if err := WriteFiles(repo, merged); err != nil {
			return nil, nil, err
		}
		if _, err := commitAll(repo, "Add more modules"); err != nil {
			return nil, nil, err
		}
	}
	for _, task := range all {
		files[task.Module] = task.After
	}
	if err := WriteFiles(repo, files); err != nil {
		return nil, nil, err
	}
	if _, err := commitAll(repo, "Apply the decisions"); err != nil {
		return nil, nil, err
	}
	return files, memories, nil
}
