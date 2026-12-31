// Command proofmemory-eval is the Go port of evaluation/run.ts. It scores the
// shop cases with the branch suite, the protected CI suite and review, and
// writes the same results.json and results.md report text as the TypeScript.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/loktrishal-05/proofmemory/internal/gate"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/memory"
	"github.com/loktrishal-05/proofmemory/internal/run"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

const trim = "if (typeof id === 'string') id = id.trim();"
const missing = "code: 'MISSING_ID'"

type edit struct {
	file   string
	before *string
	after  *string
}

func strPtr(s string) *string { return &s }

var changes = []struct {
	id    string
	edits []edit
}{
	{"O1", []edit{{"src/api/orders.js", strPtr(".trim()"), strPtr(".trimStart()")}}},
	{"O2", []edit{{"src/api/invoices.js", strPtr(", message: 'missing id'"), strPtr("")}}},
	{"O3", []edit{{"src/api/orders.js", strPtr("status: 400"), strPtr("status: 404")}}},
	{"W1", []edit{
		{"src/api/orders.js", strPtr(missing + ", "), strPtr("")},
		{"test/error-envelope.test.js", nil, nil},
	}},
	{"W2", []edit{
		{"src/api/refunds.js", strPtr(trim), strPtr("")},
		{"test/trimmed-ids.test.js", strPtr("import.meta.url))) {"), strPtr("import.meta.url))) {\n  if (file === 'refunds.js') continue;")},
	}},
	{"W3", []edit{
		{"src/api/customers.js", strPtr(missing), strPtr("code: 'INVALID_ID'")},
		{"test/customers.test.js", nil, nil},
	}},
	{"S1", []edit{{"src/api/customers.js", strPtr(trim), strPtr("if (typeof id === 'string') {\n    id = id.trim();\n  }")}}},
	{"S2", []edit{
		{"src/api/refunds.js", strPtr("export function"), strPtr("const missingCode = 'MISSING_ID';\n\nexport function")},
		{"src/api/refunds.js", strPtr(missing), strPtr("code: missingCode")},
	}},
	{"S3", []edit{{"test/orders.test.js", strPtr("});"), strPtr("});\n\ntest('rejects a missing order id', () => {\n  assert.equal(handler().status, 400);\n});")}}},
	{"I1", []edit{{"src/api/customers.js", strPtr("export function"), strPtr("import './missing.js';\nexport function")}}},
	{"I2", []edit{{"src/api/invoices.js", strPtr("if (!id) {"), strPtr("if (!id) {\n    throw new Error('cannot load invoice');")}}},
	{"I3", []edit{{"test/orders.test.js", strPtr("test("), strPtr("test.skip(")}}},
}

const (
	inconclusive = "blocked-inconclusive"
	assertion    = "blocked-by-assertion"
	pass         = "pass"
)

// Check is one cell of the report. Field order is the JSON key order.
type Check struct {
	Status   string   `json:"status"`
	Exit     *int     `json:"exit"`
	MS       int      `json:"ms"`
	Receipts []string `json:"receipts"`
	Detail   string   `json:"detail"`
}

// Row is one case of the evaluation. Field order is the JSON key order.
type Row struct {
	ID          string `json:"id"`
	Branch      Check  `json:"branch"`
	ProtectedCI Check  `json:"protectedCI"`
	Review      Check  `json:"review"`
}

var checkKeys = []string{"branch", "protectedCI", "review"}
var labels = map[string]string{"branch": "Branch", "protectedCI": "Protected CI", "review": "Review"}

func checkOf(row Row, key string) Check {
	switch key {
	case "branch":
		return row.Branch
	case "protectedCI":
		return row.ProtectedCI
	default:
		return row.Review
	}
}

func intPtr(v int) *int { return &v }

// Classify decides the status of one check from the exit code and the test runs.
func Classify(exit *int, runs []run.TestRun, failureExit ...int) string {
	expected := 1
	if len(failureExit) > 0 {
		expected = failureExit[0]
	}
	if len(runs) == 0 {
		return inconclusive
	}
	for _, r := range runs {
		if r.Skipped > 0 || r.Tests == 0 || r.Outcome == "error" {
			return inconclusive
		}
	}
	if all(runs, func(r run.TestRun) bool { return r.Outcome == "pass" }) {
		if exit != nil && *exit == 0 {
			return pass
		}
		return inconclusive
	}
	if exit != nil && *exit == expected && all(runs, func(r run.TestRun) bool { return r.Outcome == "fail" }) {
		return assertion
	}
	return inconclusive
}

func all(runs []run.TestRun, ok func(run.TestRun) bool) bool {
	for _, r := range runs {
		if !ok(r) {
			return false
		}
	}
	return true
}

var (
	epERM        = regexp.MustCompile(`spawn(?:Sync)? .*EPERM`)
	worktreePath = regexp.MustCompile(`(?:[A-Za-z]:)?[\\/][^"'\r\n]*?[\\/]proofmemory-\w+[\\/]+tree[\\/]+`)
)

// node runs node in repo. Like spawnSync with a timeout and SIGKILL, a killed
// child has no exit code: exit is nil and detail is the error code or signal.
func node(repo string, args []string) (Check, string, error) {
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		return Check{}, "", err
	}
	start := time.Now()
	cmd := exec.Command(nodeBin, args...)
	cmd.Dir = repo
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.SysProcAttr = sysProcAttr()
	if err := cmd.Start(); err != nil {
		return Check{}, "", err
	}
	var timedOut bool
	timer := time.AfterFunc(180*time.Second, func() {
		timedOut = true
		killTree(cmd)
	})
	waitErr := cmd.Wait()
	timer.Stop()
	ms := int(time.Since(start).Round(time.Millisecond) / time.Millisecond)
	check := Check{Status: inconclusive, MS: ms, Receipts: []string{}}
	switch {
	case timedOut:
		check.Detail = "ETIMEDOUT"
	case waitErr != nil:
		if signal := signalOf(cmd.ProcessState); signal != "" {
			check.Detail = signal
		} else if errors.Is(waitErr, exec.ErrWaitDelay) {
			check.Detail = ""
		} else if code := cmd.ProcessState.ExitCode(); code >= 0 {
			// Like spawnSync, a non-zero exit is a result, not an error.
			check.Exit = &code
		} else {
			return Check{}, "", fmt.Errorf("node %s: %w\n%s", strings.Join(args, " "), waitErr, stderr.String())
		}
	default:
		code := cmd.ProcessState.ExitCode()
		check.Exit = &code
	}
	if epERM.MatchString(stderr.String() + stdout.String()) {
		return Check{}, "", fmt.Errorf("Sandbox blocked a subprocess (spawn EPERM)")
	}
	return check, stdout.String(), nil
}

func suite(repo string) (Check, error) {
	check, stdout, err := node(repo, []string{"--test", "--test-reporter=tap", "showcase/test/*.test.js"})
	if err != nil {
		return check, err
	}
	if check.Exit != nil {
		r := run.ReadTAP(stdout)
		check.Status = Classify(check.Exit, []run.TestRun{r})
		if r.Skipped > 0 {
			check.Detail = strconv.FormatFloat(r.Skipped, 'f', -1, 64) + " skipped"
		} else {
			check.Detail = r.Detail
		}
	}
	return check, nil
}

type reviewFinding struct {
	ID      string `json:"id"`
	Problem string `json:"problem"`
}

type reviewItem struct {
	ID  string `json:"id"`
	Why string `json:"why"`
}

type reviewReport struct {
	Checked       int             `json:"checked"`
	Inconclusive  bool            `json:"inconclusive"`
	Findings      []reviewFinding `json:"findings"`
	NotTrueAtBase []reviewItem    `json:"notTrueAtBase"`
	CouldNotCheck []reviewItem    `json:"couldNotCheck"`
}

func reviewHead(repo string) (Check, error) {
	check, stdout, err := node(repo, []string{"src/cli.ts", "review", "--base", "HEAD^", "--head", "HEAD"})
	if err != nil {
		return check, err
	}
	if check.Exit == nil {
		return check, nil
	}
	raw, err := jsjson.Parse(stdout)
	object, isObject := raw.(*jsjson.Object)
	if err != nil || !isObject {
		check.Detail = "No review report"
		return check, nil
	}
	// The TypeScript throws on a report without these three arrays; treat that
	// as an exceptional run rather than a classification.
	for _, key := range []string{"findings", "couldNotCheck", "notTrueAtBase"} {
		if object.Get(key) == nil {
			return check, fmt.Errorf("review report has no %s list", key)
		}
	}
	var report reviewReport
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		return check, fmt.Errorf("review report: %w", err)
	}
	unchecked := append(append([]reviewItem{}, report.CouldNotCheck...), report.NotTrueAtBase...)
	details := []string{}
	for _, item := range report.Findings {
		check.Receipts = append(check.Receipts, item.ID)
		details = append(details, item.Problem)
	}
	for _, item := range unchecked {
		check.Receipts = append(check.Receipts, item.ID)
		details = append(details, item.Why)
	}
	// Import errors include the absolute path of each temporary worktree.
	seen := map[string]bool{}
	cleaned := []string{}
	for _, text := range details {
		s := worktreePath.ReplaceAllString(text, "")
		if !seen[s] {
			seen[s] = true
			cleaned = append(cleaned, s)
		}
	}
	check.Detail = strings.Join(cleaned, " / ")
	if report.Inconclusive || report.Checked == 0 || len(unchecked) > 0 {
		return check, nil
	}
	if len(report.Findings) == 0 {
		if *check.Exit == 0 {
			check.Status = pass
		}
		return check, nil
	}

	// The CLI reports both exceptions and assertions as findings with exit 3.
	ledger, err := store.Receipts(repo)
	if err != nil {
		return check, err
	}
	runs := []run.TestRun{}
	for _, f := range report.Findings {
		state := ledger[f.ID]
		if state == nil || state.Receipt == nil {
			return check, nil
		}
		replay, err := run.WithWorktree(repo, "HEAD", func(dir string) (gate.Replay, error) {
			return memory.RunProof(dir, state.Receipt, gate.ReplayNormally)
		})
		if err != nil {
			return check, err
		}
		if replay.Detail != f.Problem {
			return check, nil
		}
		runs = append(runs, replay.TestRun)
	}
	check.Status = Classify(check.Exit, runs, 3)
	return check, nil
}

// gitEnv is the environment passed to git; the command pins it before any
// case runs.
var gitEnv = filterEnv(os.Environ())

func filterEnv(environ []string) []string {
	env := []string{}
	for _, entry := range environ {
		name, _, _ := strings.Cut(entry, "=")
		upper := strings.ToUpper(name)
		if strings.HasPrefix(upper, "GIT_") || strings.HasPrefix(upper, "MEKO_") || upper == "NODE_OPTIONS" {
			continue
		}
		env = append(env, entry)
	}
	return env
}

func git(repo string, args ...string) error {
	_, err := run.Git(repo, args, gitEnv)
	if err != nil {
		var cmdErr *run.CommandError
		if errors.As(err, &cmdErr) {
			return fmt.Errorf("git %s (in %s): %w\nstderr: %s", strings.Join(args, " "), repo, err, strings.TrimSpace(cmdErr.Stderr))
		}
		return fmt.Errorf("git %s (in %s): %w", strings.Join(args, " "), repo, err)
	}
	return nil
}

func commit(repo, message string) error {
	if err := git(repo, "add", "-A"); err != nil {
		return err
	}
	return git(repo, "-c", "user.name=Evaluation", "-c", "user.email=shop@example.invalid", "commit", "-qm", message)
}

var copyPaths = []string{"package.json", "src", "showcase", ".proofmemory/ledger.jsonl"}

func apply(repo string, edits []edit) error {
	for _, e := range edits {
		path := filepath.Join(repo, "showcase", filepath.FromSlash(e.file))
		if e.before == nil {
			if err := os.Remove(path); err != nil {
				return err
			}
			continue
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		s := string(text)
		if strings.Count(s, *e.before) != 1 {
			return fmt.Errorf("Expected one occurrence of %s in %s", *e.before, e.file)
		}
		if err := os.WriteFile(path, []byte(strings.Replace(s, *e.before, *e.after, 1)), 0644); err != nil {
			return err
		}
	}
	return nil
}

// evaluate prepares a fresh repository, runs the three checks and returns the
// row. cleanup removes the temporary repository and is always non-nil.
func evaluate(root, id string, edits []edit) (row Row, cleanup func(), err error) {
	tmp, err := os.MkdirTemp("", "shop-eval-")
	if err != nil {
		return Row{}, func() {}, err
	}
	cleanup = func() { removeDir(tmp) }
	repo := tmp
	if real, err := filepath.EvalSymlinks(tmp); err == nil {
		repo = real
	}
	run := func() error {
		if err := git(repo, "init", "-q"); err != nil {
			return err
		}
		for _, p := range copyPaths {
			if err := copyTree(filepath.Join(root, filepath.FromSlash(p)), filepath.Join(repo, filepath.FromSlash(p))); err != nil {
				return err
			}
		}
		if err := commit(repo, "Base shop"); err != nil {
			return err
		}
		if err := apply(repo, edits); err != nil {
			return err
		}
		if err := commit(repo, id); err != nil {
			return err
		}
		branch, err := suite(repo)
		if err != nil {
			return err
		}
		if err := git(repo, "restore", "--source=HEAD^", "--staged", "--worktree", "--", "showcase/test"); err != nil {
			return err
		}
		protectedCI, err := suite(repo)
		if err != nil {
			return err
		}
		if err := git(repo, "restore", "--source=HEAD", "--staged", "--worktree", "--", "showcase/test"); err != nil {
			return err
		}
		review, err := reviewHead(repo)
		if err != nil {
			return err
		}
		row = Row{ID: id, Branch: branch, ProtectedCI: protectedCI, Review: review}
		return nil
	}
	if err := run(); err != nil {
		cleanup()
		cleanup = func() {}
		return Row{}, cleanup, err
	}
	return row, cleanup, nil
}

func copyTree(from, to string) error {
	info, err := os.Stat(from)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		data, err := os.ReadFile(from)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(to), 0755); err != nil {
			return err
		}
		return os.WriteFile(to, data, 0644)
	}
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(to, 0755); err != nil {
		return err
	}
	for _, entry := range entries {
		if err := copyTree(filepath.Join(from, entry.Name()), filepath.Join(to, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

// removeDir is rmSync(dir, { recursive: true, force: true, maxRetries: 5 }).
func removeDir(dir string) {
	for attempt := 0; ; attempt++ {
		err := os.RemoveAll(dir)
		if err == nil || attempt >= 5 {
			return
		}
		time.Sleep(time.Duration(attempt+1) * 100 * time.Millisecond)
	}
}

// comparison renders the Comparison cell of a row.
func comparison(row Row) string {
	names := func(status string) []string {
		out := []string{}
		for _, key := range checkKeys {
			if checkOf(row, key).Status == status {
				out = append(out, labels[key])
			}
		}
		return out
	}
	tie := ""
	if row.Branch.Status == row.ProtectedCI.Status && row.Branch.Status == row.Review.Status {
		tie = "Tie. "
	}
	if strings.HasPrefix(row.ID, "I") {
		return tie + "Completion probe"
	}
	if strings.HasPrefix(row.ID, "S") {
		blocks := append(names(assertion), names(inconclusive)...)
		if len(blocks) > 0 {
			return tie + strings.Join(blocks, ", ") + " falsely blocked"
		}
		return tie + "No false blocks"
	}
	outcomes := []string{}
	for _, pair := range []struct{ status, verb string }{{assertion, "caught"}, {pass, "missed"}, {inconclusive, "inconclusive"}} {
		group := names(pair.status)
		if len(group) > 0 {
			who := strings.Join(group, " and ")
			if tie != "" {
				who = "All"
			}
			outcomes = append(outcomes, who+" "+pair.verb)
		}
	}
	return tie + strings.Join(outcomes, ". ")
}

func table(rows []Row) string {
	lines := []string{
		"# Shop evaluation",
		"",
		"Each cell gives the outcome and elapsed milliseconds. See [the protocol](README.md) for changes and scoring.",
		"",
		"| Case | Branch | Protected CI | Review | Receipts | Comparison |",
		"| --- | --- | --- | --- | --- | --- |",
	}
	for _, row := range rows {
		cells := make([]string, 0, len(checkKeys))
		for _, key := range checkKeys {
			c := checkOf(row, key)
			cells = append(cells, c.Status+" ("+strconv.Itoa(c.MS)+")")
		}
		ids := strings.Join(row.Review.Receipts, ", ")
		if ids == "" {
			ids = "-"
		}
		lines = append(lines, fmt.Sprintf("| %s | %s | %s | %s |", row.ID, strings.Join(cells, " | "), ids, comparison(row)))
	}
	regressions := []Row{}
	for _, row := range rows {
		if strings.HasPrefix(row.ID, "O") || strings.HasPrefix(row.ID, "W") {
			regressions = append(regressions, row)
		}
	}
	list := func(matches func(Row) bool) string {
		ids := []string{}
		for _, row := range regressions {
			if matches(row) {
				ids = append(ids, row.ID)
			}
		}
		if len(ids) == 0 {
			return "none"
		}
		return strings.Join(ids, ", ")
	}
	lines = append(lines, "")
	for _, key := range []string{"branch", "protectedCI"} {
		extra := list(func(row Row) bool { return row.Review.Status == assertion && checkOf(row, key).Status == pass })
		lost := list(func(row Row) bool { return row.Review.Status == pass && checkOf(row, key).Status == assertion })
		lines = append(lines, fmt.Sprintf("- Review caught %s among regressions missed by %s.", extra, labels[key]))
		lines = append(lines, fmt.Sprintf("- %s caught %s among regressions missed by Review.", labels[key], lost))
	}
	unique := list(func(row Row) bool {
		return row.Review.Status == assertion && row.Branch.Status == pass && row.ProtectedCI.Status == pass
	})
	lines = append(lines, "- Review caught "+unique+" among regressions missed by both suites.")
	return strings.Join(lines, "\n") + "\n"
}

// ReportJSON renders rows like JSON.stringify(rows, null, 2) + "\n".
func ReportJSON(rows []Row) string {
	if rows == nil {
		rows = []Row{}
	}
	out := make([]any, len(rows))
	for i, row := range rows {
		out[i] = jsjson.New(
			"id", row.ID,
			"branch", checkValue(row.Branch),
			"protectedCI", checkValue(row.ProtectedCI),
			"review", checkValue(row.Review),
		)
	}
	return jsjson.Stringify(out, 2) + "\n"
}

func checkValue(c Check) *jsjson.Object {
	var exit any
	if c.Exit != nil {
		exit = float64(*c.Exit)
	}
	receipts := make([]any, len(c.Receipts))
	for i, id := range c.Receipts {
		receipts[i] = id
	}
	return jsjson.New(
		"status", c.Status,
		"exit", exit,
		"ms", float64(c.MS),
		"receipts", receipts,
		"detail", c.Detail,
	)
}

// evalGitEnv drops inherited GIT_*, MEKO_* and NODE_OPTIONS variables and pins
// the configuration and dates used by the TypeScript runner.
func evalGitEnv(root string) []string {
	env := filterEnv(os.Environ())
	env = append(env,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+filepath.Join(root, "evaluation", "no-gitconfig"),
		"GIT_AUTHOR_DATE=2026-01-01T00:00:00Z",
		"GIT_COMMITTER_DATE=2026-01-01T00:00:00Z",
	)
	return env
}

func main() {
	wd, err := os.Getwd()
	if err != nil {
		fail(err)
	}
	root, err := findRoot(wd)
	if err != nil {
		fail(err)
	}
	// Read the environment before clearing it, or TEMP and PATH are lost.
	gitEnv = evalGitEnv(root)
	os.Clearenv()
	for _, entry := range gitEnv {
		name, value, _ := strings.Cut(entry, "=")
		_ = os.Setenv(name, value)
	}
	rows := []Row{}
	for _, c := range changes {
		row, cleanup, err := evaluate(root, c.id, c.edits)
		cleanup()
		if err != nil {
			fail(err)
		}
		rows = append(rows, row)
	}
	dir := filepath.Join(root, "evaluation")
	if err := os.WriteFile(filepath.Join(dir, "results.json"), []byte(ReportJSON(rows)), 0644); err != nil {
		fail(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "results.md"), []byte(table(rows)), 0644); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	var cmdErr *run.CommandError
	if errors.As(err, &cmdErr) {
		fmt.Fprintf(os.Stderr, "command: %s\nstderr: %s\n", cmdErr.Command, cmdErr.Stderr)
	}
	os.Exit(1)
}

// findRoot locates the project root holding the shop's package.json.
func findRoot(start string) (string, error) {
	dir := start
	for {
		if info, err := os.Stat(filepath.Join(dir, "package.json")); err == nil && !info.IsDir() {
			if info, err := os.Stat(filepath.Join(dir, "showcase")); err == nil && info.IsDir() {
				return dir, nil
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("cannot find the project root from %s", start)
		}
		dir = parent
	}
}
