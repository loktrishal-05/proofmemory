// Package cli implements the ProofMemory command-line interface.
package cli

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/loktrishal-05/proofmemory/internal/brief"
	"github.com/loktrishal-05/proofmemory/internal/codemap"
	contextfit "github.com/loktrishal-05/proofmemory/internal/context"
	"github.com/loktrishal-05/proofmemory/internal/counter"
	"github.com/loktrishal-05/proofmemory/internal/gate"
	"github.com/loktrishal-05/proofmemory/internal/handoff"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/mcp"
	"github.com/loktrishal-05/proofmemory/internal/meko"
	"github.com/loktrishal-05/proofmemory/internal/memory"
	"github.com/loktrishal-05/proofmemory/internal/run"
	"github.com/loktrishal-05/proofmemory/internal/safepath"
	"github.com/loktrishal-05/proofmemory/internal/security"
	"github.com/loktrishal-05/proofmemory/internal/stats"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

const usage = `Usage: proofmemory <command>

  submit --file decision.json     Test a decision and write a receipt
  list                            List receipts and their status
  show ID                         Print one receipt with its evidence and test
  export --out FILE               Write a redacted JSON bundle of receipts and their status
  dashboard --out FILE.html [--repo PATH...]
                                  Write an offline ledger and usage dashboard
  brief goal TEXT [--path P]... [--replace]
                                  Set the shared task goal and optional file scope
  brief add constraint|decision|done|next|question TEXT [--agent NAME] [--goal ID]
                                  Append an unproven working note
  brief close ID [--goal ID]      Finish an open next or question
  brief show [--max-bytes N]      Print the active task brief (default 2000 bytes)
  brief check                     List commits and changed files, exit 3 for changes outside scope
  resume [--since REF] [--max-bytes N]
                                  Show the goal, open work, rules replayed at HEAD and changed paths (default 4000 bytes)
  stats                           Print local usage totals as JSON
  map FILE [--ref REF]            Map static imports, importers, tests and ledger receipts (default HEAD)
  counter ID --patch FILE [--patch FILE...] [--ref REF]
                                  Check which changes the saved test catches (default HEAD)
  share ID [--memory-id ID] [--confirm]
                                  Preview promotion or an unconfirmed report. --confirm prompts at a terminal
  standards FILE... [--confirm]   Preview maintainer documents. --confirm prompts before upload
  recall (--query TEXT | --meko-answer -) [--ref REF] [--path FILE]... [--max-bytes N]
         [--brief] [--explain] [--max-response-bytes N]
                                  Prefer a direct search. For OAuth, pipe the whole knowledgebase_search JSON
                                  answer to stdin. Excerpts need a local text match to count as approved.
  review --base REF --head REF [--strict]
                                  Re-run proven rules. Strict checks all recorded seeds and completeness
  review --staged                  Check staged changes against HEAD
  handoff create --file tasks.json [--base REF] [--query TEXT]
                                  Print assignments with a shared base (default HEAD) and optional shared search
  handoff check --file assignments.json --results workers.json --head REF... [--base REF] [--resolve TOKEN]...
                                  Repeat --head in assignment order. Review each candidate independently
  hook install                     Install a pre-commit hook for staged review
  revoke ID --reason TEXT         Stop using a decision
  keygen --key FILE --pub FILE    Create an Ed25519 key pair outside the checkout
  sign ID --key FILE              Sign a receipt's ledger hash
  audit [--signatures --pub FILE] Check the receipt chain and optionally require signatures
  doctor                          Check Node, Git, the test limits, network isolation and Meko
  doctor --rules [--ref REF]      Check verified and shared rules offline (default HEAD)
  mcp-config                      Print stdio MCP configuration for this installation
  mcp                             Start the MCP server for agents

Exit codes: 0 ok, 1 error, 2 bad input, 3 rejected, rule broken or patch survived, 4 Meko unavailable, 5 inconclusive`

const maxSafeInt = 9007199254740991

type briefSpec struct {
	args  int
	flags []string
}

var (
	briefCommands = map[string]briefSpec{
		"goal":  {args: 3, flags: []string{"path", "replace"}},
		"add":   {args: 4, flags: []string{"agent", "goal"}},
		"close": {args: 3, flags: []string{"goal"}},
		"show":  {args: 2, flags: []string{"max-bytes"}},
		"check": {args: 2, flags: []string{}},
	}
	digitsRE     = regexp.MustCompile(`^[0-9]+$`)
	notGitRepoRE = regexp.MustCompile(`(?i)not a git repository`)
)

func verdictCode(verdict string) int {
	switch verdict {
	case "verified":
		return 0
	case "rejected":
		return 3
	case "inconclusive":
		return 5
	default:
		return 1
	}
}

func clearGitOverrides() {
	_ = os.Unsetenv("GIT_INDEX_FILE")
	_ = os.Unsetenv("GIT_DIR")
	_ = os.Unsetenv("GIT_WORK_TREE")
	_ = os.Unsetenv("GIT_COMMON_DIR")
	// Injected config or object folders can hide edits from git status.
	for _, item := range os.Environ() {
		key, _, _ := strings.Cut(item, "=")
		upper := strings.ToUpper(key)
		if strings.HasPrefix(upper, "GIT_CONFIG") || upper == "GIT_OBJECT_DIRECTORY" || upper == "GIT_ALTERNATE_OBJECT_DIRECTORIES" {
			_ = os.Unsetenv(key)
		}
	}
}

func printJSON(out io.Writer, value any) error {
	_, err := fmt.Fprintln(out, jsjson.Stringify(value, 2))
	return err
}

func isReaderTTY(r io.Reader) bool {
	f, ok := r.(*os.File)
	return ok && isTTY(f)
}

func isWriterTTY(w io.Writer) bool {
	if measured, ok := w.(*measuredOutput); ok {
		w = measured.out
	}
	f, ok := w.(*os.File)
	return ok && isTTY(f)
}

func readLine(r *bufio.Reader) (string, bool, error) {
	var buf []byte
	for {
		b, err := r.ReadByte()
		if err != nil {
			if err == io.EOF {
				if len(buf) == 0 {
					return "", false, nil
				}
				return jsjson.DecodeBytes(buf), true, nil
			}
			return "", false, err
		}
		if b == '\n' {
			return jsjson.DecodeBytes(buf), true, nil
		}
		if b == '\r' {
			if next, peekErr := r.Peek(1); peekErr == nil && len(next) == 1 && next[0] == '\n' {
				_, _ = r.ReadByte()
			}
			return jsjson.DecodeBytes(buf), true, nil
		}
		buf = append(buf, b)
	}
}

func readConfirmation(in io.Reader, out, errOut io.Writer, preview *jsjson.Object, name string) (string, bool, error) {
	if !isReaderTTY(in) || !isWriterTTY(out) || !isWriterTTY(errOut) {
		return "", false, &gate.InvalidInput{Message: "Confirmation requires a trusted interactive terminal"}
	}
	if err := printJSON(out, preview); err != nil {
		return "", false, err
	}
	_, _ = fmt.Fprintf(errOut, "Review the full preview. Type %s followed by a space and the digest, or Enter to cancel: ", name)
	return readLine(bufio.NewReader(in))
}

func byteBudget(name, value string, hasValue bool) (*int, error) {
	if !hasValue {
		return nil, nil
	}
	if !digitsRE.MatchString(value) {
		return nil, &gate.InvalidInput{Message: fmt.Sprintf("--%s must be a non-negative integer", name)}
	}
	n, err := strconv.ParseUint(value, 10, 64)
	if err != nil || n > maxSafeInt {
		return nil, &gate.InvalidInput{Message: fmt.Sprintf("--%s must be a non-negative integer", name)}
	}
	v := int(n)
	return &v, nil
}

// standardsSecret reports whether redacting the text would change it. The
// message names the file and never includes the secret.
func standardsSecret(file string, data []byte) error {
	if len(data) > store.MaxStandardSize {
		return &gate.InvalidInput{Message: "Standards must be at most 1 MiB per file"}
	}
	if !utf8.Valid(data) {
		return &gate.InvalidInput{Message: "Standards must be valid UTF-8 text. Save the document as UTF-8 and retry."}
	}
	text := string(data)
	redacted, err := security.Redact(text, security.Options{})
	if err != nil {
		return err
	}
	if redacted.(string) != text {
		name := filepath.Base(file)
		safeName, err := security.Redact(name, security.Options{})
		if err != nil || safeName != name {
			return &gate.InvalidInput{Message: "Check standard filenames and destination for secrets"}
		}
		return &gate.InvalidInput{Message: "Standard " + name + " contains a secret"}
	}
	return nil
}

func saveStandard(path string, data []byte) error {
	if err := safepath.Check(path); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(filepath.Dir(path)), ".standard-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if _, err := temp.Write(data); err != nil {
		return errors.Join(err, temp.Close())
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}

func required(value, name string) (string, error) {
	if value == "" {
		return "", &gate.InvalidInput{Message: name + " is required\n\n" + usage}
	}
	return value, nil
}

func readJSON(path, label string, limit int64) (any, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var reader io.Reader = f
	if limit > 0 {
		reader = io.LimitReader(f, limit+1)
	}
	raw, err := io.ReadAll(reader)
	if err == nil && limit > 0 && int64(len(raw)) > limit {
		return nil, &gate.InvalidInput{Message: fmt.Sprintf("%s exceeds %d MiB", label, limit>>20)}
	}
	if err != nil {
		return nil, err
	}
	text := strings.TrimPrefix(jsjson.DecodeBytes(raw), "\ufeff")
	parsed, err := jsjson.Parse(text)
	if err != nil {
		return nil, &gate.InvalidInput{Message: label + " is not valid JSON"}
	}
	return parsed, nil
}

func readStdinJSON(in io.Reader) (any, error) {
	raw, err := io.ReadAll(in)
	if err != nil {
		return nil, err
	}
	text := strings.TrimPrefix(jsjson.DecodeBytes(raw), "\ufeff")
	parsed, err := jsjson.Parse(text)
	if err != nil {
		return nil, &gate.InvalidInput{Message: "Expected the complete knowledgebase_search answer as JSON on stdin"}
	}
	return parsed, nil
}

func sha256Bytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func codeMapJSON(r codemap.Result) *jsjson.Object {
	receipts := make([]any, len(r.Receipts))
	for i, rc := range r.Receipts {
		receipts[i] = jsjson.New("id", rc.ID, "ruleKey", rc.RuleKey, "status", rc.Status)
	}
	return jsjson.New(
		"file", r.File,
		"ref", r.Ref,
		"imports", r.Imports,
		"importers", r.Importers,
		"tests", r.Tests,
		"receipts", receipts,
		"note", r.Note,
	)
}

func counterJSON(r counter.Result) *jsjson.Object {
	results := make([]any, len(r.Results))
	for i, item := range r.Results {
		results[i] = jsjson.New("patch", item.Patch, "outcome", item.Outcome, "why", item.Why)
	}
	return jsjson.New("id", r.ID, "ref", r.Ref, "results", results, "note", r.Note)
}

// Runs a real test that tries to break out, instead of trusting that the flags exist.
func checkLimits() (string, error) {
	parent, err := os.MkdirTemp("", "proofmemory-doctor-")
	if err != nil {
		return "", err
	}
	parent, err = filepath.EvalSymlinks(parent)
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(parent)
	probe := `
      import { test } from 'node:test';
      import assert from 'node:assert/strict';
      import { readFileSync, writeFileSync } from 'node:fs';
      import { spawnSync } from 'node:child_process';
      const denied = { code: 'ERR_ACCESS_DENIED' };
      test('limits', () => {
        assert.throws(() => readFileSync(process.execPath), denied);
        assert.throws(() => writeFileSync('x', 'x'), denied);
        assert.throws(() => spawnSync(process.execPath), denied);
      });`
	if err := os.WriteFile(filepath.Join(parent, "probe.test.mjs"), []byte(probe), 0666); err != nil {
		return "", err
	}
	result := run.RunTests(parent, []string{"probe.test.mjs"}, 1)
	if result.Outcome == "pass" {
		return "ok", nil
	}
	return "failed: " + result.Detail, nil
}

const nodeInstallHint = "Install Node.js 22.18+ and make sure it is on PATH."

var nodeVersionPattern = regexp.MustCompile(`^v([0-9]+)\.([0-9]+)\.[0-9]+(?:[-+].*)?$`)

func supportedNodeVersion(version string) bool {
	parts := nodeVersionPattern.FindStringSubmatch(version)
	if parts == nil {
		return false
	}
	major, majorErr := strconv.Atoi(parts[1])
	minor, minorErr := strconv.Atoi(parts[2])
	return majorErr == nil && minorErr == nil && (major > 22 || major == 22 && minor >= 18)
}

func runDoctor(repo string, out io.Writer) (int, error) {
	chain, err := store.Audit(repo, nil)
	if err != nil {
		return 0, err
	}
	nodeVer, nodeErr := run.NodeVersion()
	nodeOK := nodeErr == nil && supportedNodeVersion(nodeVer)
	network := run.TestNetworkState(nodeVer)
	if nodeErr != nil {
		nodeVer = "failed: Could not run node --version. " + nodeInstallHint
	} else if !nodeOK {
		nodeVer = "failed: Node.js version is unsupported or could not be determined. " + nodeInstallHint
	}
	ledgerText := fmt.Sprintf("ok, %d records", len(chain.Records))
	if !chain.OK {
		ledgerText = fmt.Sprintf("failed at line %d: %s", chain.FirstBadSeq, chain.Reason)
	}
	limits := "not checked"
	if nodeOK {
		limits, err = checkLimits()
		if err != nil {
			return 0, err
		}
		if limits != "ok" {
			limits += ". " + nodeInstallHint
		}
	}
	report := jsjson.New(
		"node", nodeVer,
		"repository", "ok",
		"ledger", ledgerText,
		"testLimits", limits,
		"network", network,
	)
	code := 0
	if !nodeOK || !chain.OK || limits != "ok" {
		code = 1
	}
	mekoText := "ok"
	client, err := meko.FromEnvironment()
	if err != nil {
		mekoText = "failed: " + err.Error()
	} else {
		problems, checkErr := client.CheckTools()
		if checkErr != nil {
			mekoText = "failed: " + checkErr.Error()
		} else if len(problems) > 0 {
			mekoText = "failed: " + strings.Join(problems, "; ")
		}
	}
	report.Set("meko", mekoText)
	if mekoText != "ok" && code == 0 {
		code = 4
	}
	if err := printJSON(out, report); err != nil {
		return 1, err
	}
	return code, nil
}

func exitCode(err error) int {
	var invalid *gate.InvalidInput
	var pErr *parseError
	if errors.As(err, &invalid) || errors.As(err, &pErr) {
		return 2
	}
	var policy *memory.PolicyError
	if errors.As(err, &policy) {
		return 3
	}
	var unavail *meko.MekoUnavailable
	if errors.As(err, &unavail) {
		return 4
	}
	return 1
}

// Run executes the ProofMemory CLI with the given arguments and streams,
// returning the process exit code.
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return RunInDir("", args, stdin, stdout, stderr)
}

// RunInDir uses dir to locate the repository. An empty dir uses the process working directory.
func RunInDir(dir string, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	code, err := execute(dir, args, stdin, stdout, stderr)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err.Error())
		if code == 1 {
			return code
		}
		return exitCode(err)
	}
	return code
}

type measuredOutput struct {
	out    io.Writer
	digest hash.Hash
	count  int64
}

func (w *measuredOutput) Write(p []byte) (int, error) {
	n, err := w.out.Write(p)
	_, _ = w.digest.Write(p[:n])
	w.count += int64(n)
	return n, err
}

// go run can execute from a temporary build directory or from the evictable Go build cache.
var goRunExecutable = regexp.MustCompile(`/(?:go-build[0-9]+/b[0-9]+/exe|[0-9a-f]{2}/[0-9a-f]{64}-d)/[^/]+$`)

func persistentExecutable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if goRunExecutable.MatchString(filepath.ToSlash(exe)) {
		return "", &gate.InvalidInput{Message: "This command needs a persistent ProofMemory executable. Run go install ./cmd/proofmemory, then retry with proofmemory."}
	}
	return exe, nil
}

func execute(cwd string, args []string, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	started := time.Now()
	values, parseErr := parseArgs(args)
	var command, id string
	if len(values.positionals) > 0 {
		command = values.positionals[0]
	}
	if len(values.positionals) > 1 {
		id = values.positionals[1]
	}
	var hasBrief bool
	var briefSpecVal briefSpec
	if command == "brief" && id != "" {
		briefSpecVal, hasBrief = briefCommands[id]
	}
	briefFlags := []string{}
	if hasBrief {
		briefFlags = briefSpecVal.flags
	}
	handoffFlags := []string{"file", "base", "results", "head", "resolve"}
	if id == "create" {
		handoffFlags = []string{"file", "base", "query"}
	}
	doctorFlags := []string{}
	if values.rules {
		doctorFlags = []string{"rules", "ref"}
	}
	allowed := map[string][]string{
		"submit":     {"file"},
		"list":       {},
		"show":       {},
		"export":     {"out"},
		"dashboard":  {"out", "repo"},
		"brief":      briefFlags,
		"resume":     {"since", "max-bytes"},
		"stats":      {},
		"map":        {"ref"},
		"counter":    {"patch", "ref"},
		"share":      {"confirm", "memory-id"},
		"standards":  {"confirm"},
		"recall":     {"query", "meko-answer", "ref", "path", "brief", "explain", "max-bytes", "max-response-bytes"},
		"handoff":    handoffFlags,
		"review":     {"base", "head", "staged", "strict"},
		"hook":       {},
		"revoke":     {"reason"},
		"keygen":     {"key", "pub"},
		"sign":       {"key"},
		"audit":      {"signatures", "pub"},
		"doctor":     doctorFlags,
		"mcp-config": {},
		"mcp":        {},
	}
	cmdAllowed, known := allowed[command]
	var repo string
	if known && !values.help && command != "mcp" && command != "mcp-config" && parseErr == nil && stats.Enabled() {
		name := command
		switch {
		case hasBrief, command == "handoff" && (id == "create" || id == "check"), command == "hook" && id == "install":
			name += " " + id
		}
		output := &measuredOutput{out: stdout, digest: sha256.New()}
		stdout = output
		defer func() {
			event := stats.Event{
				Command:    name,
				Bytes:      output.count,
				Millis:     time.Since(started).Milliseconds(),
				OutputHash: hex.EncodeToString(output.digest.Sum(nil)),
			}
			if repo != "" {
				_ = stats.Record(repo, event)
			}
		}()
	}
	if parseErr != nil {
		return 0, parseErr
	}
	if values.help || command == "" {
		_, _ = fmt.Fprintln(stdout, usage)
		if values.help {
			return 0, nil
		}
		return 2, nil
	}
	if !known {
		return 0, &gate.InvalidInput{Message: fmt.Sprintf("Unknown command: %s\n\n%s", command, usage)}
	}
	takesArgument := slices.Contains([]string{"show", "map", "counter", "share", "handoff", "hook", "revoke", "sign"}, command)
	maxArgs := 1
	if hasBrief {
		maxArgs = briefSpecVal.args
	} else if takesArgument {
		maxArgs = 2
	}
	if command != "standards" && len(values.positionals) > maxArgs {
		last := values.positionals[len(values.positionals)-1]
		return 0, &gate.InvalidInput{Message: fmt.Sprintf("Unexpected argument for %s: %s", command, last)}
	}
	seen := map[string]bool{}
	for _, tok := range values.tokens {
		if !slices.Contains(cmdAllowed, tok.name) {
			if command == "doctor" && tok.name == "ref" {
				return 0, &gate.InvalidInput{Message: "Unexpected --ref for doctor. Use doctor --rules --ref REF."}
			}
			return 0, &gate.InvalidInput{Message: fmt.Sprintf("Unexpected --%s for %s", tok.name, command)}
		}
		repeatable := tok.name == "patch" || tok.name == "path" || tok.name == "resolve" || tok.name == "repo" || (tok.name == "head" && command == "handoff")
		if seen[tok.name] && !repeatable {
			return 0, &gate.InvalidInput{Message: "Duplicate --" + tok.name}
		}
		if tok.hasValue && jsjson.TrimSpace(tok.value) == "" {
			return 0, &gate.InvalidInput{Message: "--" + tok.name + " must not be empty"}
		}
		seen[tok.name] = true
	}
	if command == "mcp-config" {
		exe, err := persistentExecutable()
		if err != nil {
			return 0, err
		}
		proofmemory := jsjson.New("command", exe, "args", []any{"mcp"})
		if err := printJSON(stdout, jsjson.New("mcpServers", jsjson.New("proofmemory", proofmemory))); err != nil {
			return 1, err
		}
		return 0, nil
	}
	local := slices.Contains([]string{"counter", "map", "handoff", "brief", "resume", "stats", "export", "dashboard", "keygen", "sign"}, command) || values.signatures
	if local || command == "mcp" {
		clearGitOverrides()
	}
	var err error
	if cwd == "" {
		cwd, err = os.Getwd()
		if err != nil {
			return 0, err
		}
	}
	repoDir := cwd
	if command == "dashboard" && len(values.repos) > 0 {
		repoDir = fromDir(cwd, values.repos[0])
		values.repos = values.repos[1:]
	}
	repo, err = run.RepoRoot(repoDir)
	if err != nil {
		if notGitRepoRE.MatchString(err.Error()) {
			if command == "brief" && id == "show" {
				return 0, nil
			}
			return 0, errors.New("Not a Git repository. Run inside a Git repository.")
		}
		return 0, err
	}
	// An unstaged .env must not select a different Git index or hooks directory.
	search := command == "handoff" && id == "create" && values.hasQuery
	writingBrief := hasBrief && id != "show" && id != "check"
	loadEnv := !local || search || writingBrief
	envFile := filepath.Join(repo, ".env")
	loadRepoEnv := func() error {
		if err := loadEnvFile(envFile); err != nil {
			return err
		}
		if writingBrief || command == "mcp" {
			clearGitOverrides()
		}
		return nil
	}
	if command != "hook" && command != "mcp" && loadEnv && !values.staged && !values.rules {
		if err := loadRepoEnv(); err != nil {
			return 0, err
		}
	}

	switch command {
	case "stats":
		summary, err := stats.Show(repo)
		if err != nil {
			return 0, err
		}
		return 0, json.NewEncoder(stdout).Encode(summary)
	case "resume":
		budget, err := byteBudget("max-bytes", values.maxBytes, values.hasMaxBytes)
		if err != nil {
			return 0, err
		}
		result, err := brief.Resume(repo, values.since, budget)
		if err != nil {
			return 0, err
		}
		_, err = io.WriteString(stdout, result.Text)
		return result.Code, err
	case "brief":
		var value, text string
		if len(values.positionals) > 2 {
			value = values.positionals[2]
		}
		if len(values.positionals) > 3 {
			text = values.positionals[3]
		}
		switch id {
		case "goal":
			goalText, err := required(value, "TEXT")
			if err != nil {
				return 0, err
			}
			entryID, err := brief.SetGoal(repo, goalText, values.paths, values.replace)
			if err != nil {
				return 0, err
			}
			_, _ = fmt.Fprintln(stdout, entryID)
			return 0, nil
		case "add":
			kind, err := required(value, "KIND")
			if err != nil {
				return 0, err
			}
			noteText, err := required(text, "TEXT")
			if err != nil {
				return 0, err
			}
			agent := "cli"
			if values.hasAgent {
				agent = values.agent
			}
			entryID, err := brief.AddNote(repo, kind, noteText, agent, values.goalID)
			if err != nil {
				return 0, err
			}
			_, _ = fmt.Fprintln(stdout, entryID)
			return 0, nil
		case "close":
			targetID, err := required(value, "ID")
			if err != nil {
				return 0, err
			}
			entryID, err := brief.CloseNote(repo, targetID, "cli", values.goalID)
			if err != nil {
				return 0, err
			}
			_, _ = fmt.Fprintln(stdout, entryID)
			return 0, nil
		case "show":
			budget, err := byteBudget("max-bytes", values.maxBytes, values.hasMaxBytes)
			if err != nil {
				return 0, err
			}
			output, err := brief.ShowBrief(repo, budget)
			if err != nil {
				return 0, err
			}
			_, _ = io.WriteString(stdout, output)
			return 0, nil
		case "check":
			result, err := brief.CheckBrief(repo)
			if err != nil {
				return 0, err
			}
			_, _ = io.WriteString(stdout, result.Output)
			if len(result.Outside) > 0 {
				return 3, nil
			}
			return 0, nil
		}
		return 0, &gate.InvalidInput{Message: "Use brief goal, add, close, show or check"}

	case "submit":
		file, err := required(values.file, "--file")
		if err != nil {
			return 0, err
		}
		decision, err := readJSON(file, "The decision file", 2<<20)
		if err != nil {
			return 0, err
		}
		receipt, err := gate.Submit(repo, decision)
		if err != nil {
			return 0, err
		}
		out := receipt.Without("tests")
		rawTests, _ := receipt.Get("tests").([]any)
		paths := make([]any, len(rawTests))
		for i, item := range rawTests {
			if obj, ok := item.(*jsjson.Object); ok {
				paths[i] = obj.Get("path")
			}
		}
		out.Set("tests", paths)
		if err := printJSON(stdout, out); err != nil {
			return 1, err
		}
		return verdictCode(receipt.String("verdict")), nil

	case "list":
		states, err := store.ReceiptsOrdered(repo)
		if err != nil {
			return 0, err
		}
		items := make([]any, len(states))
		for i, state := range states {
			row := jsjson.New("id", state.Receipt.Get("id"), "status", state.Status)
			if state.ConfirmedBy != "" {
				row.Set("confirmedBy", state.ConfirmedBy)
			}
			row.Set("ruleKey", state.Receipt.Get("ruleKey"))
			row.Set("claim", state.Receipt.Get("claim"))
			row.Set("detail", state.Receipt.Get("detail"))
			items[i] = row
		}
		if err := printJSON(stdout, items); err != nil {
			return 1, err
		}
		return 0, nil

	case "show":
		reqID, err := required(id, "ID")
		if err != nil {
			return 0, err
		}
		state, err := memory.ReceiptDetails(repo, reqID)
		if err != nil {
			return 0, err
		}
		if err := printJSON(stdout, state.JSON()); err != nil {
			return 1, err
		}
		return 0, nil

	case "export":
		path, err := required(values.out, "--out")
		if err != nil {
			return 0, err
		}
		return 0, exportReceipts(repo, fromDir(cwd, path))

	case "dashboard":
		path, err := required(values.out, "--out")
		if err != nil {
			return 0, err
		}
		repos := []string{repo}
		for _, dir := range values.repos {
			root, err := run.RepoRoot(fromDir(cwd, dir))
			if err != nil {
				return 0, err
			}
			if !slices.Contains(repos, root) {
				repos = append(repos, root)
			}
		}
		return 0, writeDashboard(repos, fromDir(cwd, path))

	case "map":
		file, err := required(id, "FILE")
		if err != nil {
			return 0, err
		}
		ref := "HEAD"
		if values.hasRef {
			ref = values.ref
		}
		mapped, err := codemap.CodeMap(repo, file, ref)
		if err != nil {
			return 0, err
		}
		if _, err := fmt.Fprintln(stdout, jsjson.Stringify(codeMapJSON(mapped), 0)); err != nil {
			return 1, err
		}
		return 0, nil

	case "counter":
		firstPatch := ""
		if len(values.patches) > 0 {
			firstPatch = values.patches[0]
		}
		if _, err := required(firstPatch, "--patch"); err != nil {
			return 0, err
		}
		reqID, err := required(id, "ID")
		if err != nil {
			return 0, err
		}
		ref := "HEAD"
		if values.hasRef {
			ref = values.ref
		}
		report, err := counter.Counter(repo, reqID, values.patches, ref)
		if err != nil {
			return 0, err
		}
		if err := printJSON(stdout, counterJSON(report)); err != nil {
			return 1, err
		}
		hasUnchecked := false
		for _, item := range report.Results {
			if item.Outcome == "survived" {
				return 3, nil
			}
			if item.Outcome == "unchecked" {
				hasUnchecked = true
			}
		}
		if hasUnchecked {
			return 5, nil
		}
		return 0, nil

	case "share":
		name, err := required(id, "ID")
		if err != nil {
			return 0, err
		}
		var memID *string
		if values.hasMemoryID {
			m := values.memoryID
			memID = &m
		}
		var dp *string
		if trimmed := jsjson.TrimSpace(os.Getenv("MEKO_DATAPACK_ID")); trimmed != "" {
			dp = &trimmed
		}
		preview, err := memory.Publication(repo, name, dp, memID)
		if err != nil {
			return 0, err
		}
		if preview.String("status") == "shared" {
			if err := printJSON(stdout, jsjson.New(
				"id", name,
				"status", preview.Get("status"),
				"confirmedBy", preview.Get("confirmedBy"),
				"note", "Already shared",
			)); err != nil {
				return 1, err
			}
			return 0, nil
		}
		if !values.confirm {
			if err := printJSON(stdout, preview); err != nil {
				return 1, err
			}
			return 2, nil
		}
		reader := func(plan *jsjson.Object) (string, bool, error) {
			return readConfirmation(stdin, stdout, stderr, plan, name)
		}
		var result *jsjson.Object
		if memID == nil {
			client, err := meko.FromEnvironment()
			if err != nil {
				return 0, err
			}
			result, err = memory.Share(repo, name, client, reader)
			if err != nil {
				return 0, err
			}
		} else {
			dpVal := ""
			if dp != nil {
				dpVal = *dp
			}
			result, err = memory.ShareReport(repo, name, memory.Report{MemoryID: *memID, DatapackID: dpVal}, reader)
			if err != nil {
				return 0, err
			}
		}
		if err := printJSON(stdout, result); err != nil {
			return 1, err
		}
		return 0, nil

	case "standards":
		files := values.positionals[1:]
		firstFile := ""
		if len(files) > 0 {
			firstFile = files[0]
		}
		if _, err := required(firstFile, "FILE"); err != nil {
			return 0, err
		}
		var dpVal any
		dpStr := ""
		if trimmed := jsjson.TrimSpace(os.Getenv("MEKO_DATAPACK_ID")); trimmed != "" {
			dpVal = trimmed
			dpStr = trimmed
		}
		documents := make([]any, len(files))
		digests := make([]string, len(files))
		for i, file := range files {
			data, err := os.ReadFile(file)
			if err != nil {
				return 0, err
			}
			d := sha256Bytes(data)
			digests[i] = d
			documents[i] = jsjson.New("filename", filepath.Base(file), "digest", d)
			if err := standardsSecret(file, data); err != nil {
				return 0, err
			}
		}
		fields := jsjson.New("mode", "maintainer standards", "datapackId", dpVal, "documents", documents)
		rawFields := jsjson.Stringify(fields, 0)
		redacted, err := security.Redact(fields, security.Options{})
		if err != nil {
			return 0, err
		}
		if rawFields != jsjson.Stringify(redacted, 0) {
			return 0, &gate.InvalidInput{Message: "Check standard filenames and destination for secrets"}
		}
		previewDigest := sha256Bytes([]byte(rawFields))
		preview := jsjson.New("mode", "maintainer standards", "datapackId", dpVal, "documents", documents, "digest", previewDigest)
		if !values.confirm {
			if err := printJSON(stdout, preview); err != nil {
				return 1, err
			}
			return 2, nil
		}
		client, err := meko.FromEnvironment()
		if err != nil {
			return 0, err
		}
		line, ok, err := readConfirmation(stdin, stdout, stderr, preview, "standards")
		if err != nil {
			return 0, err
		}
		if !ok || line != "standards "+previewDigest {
			return 0, &gate.InvalidInput{Message: "Upload cancelled or confirmation mismatched"}
		}
		contents := make([][]byte, len(files))
		changed := client.DatapackID() != dpStr
		for i, file := range files {
			data, err := os.ReadFile(file)
			if err != nil {
				return 0, err
			}
			contents[i] = data
			if sha256Bytes(data) != digests[i] {
				changed = true
			}
		}
		if changed {
			return 0, &memory.PolicyError{Message: "Standards changed. Review a fresh preview"}
		}
		for i, file := range files {
			if err := standardsSecret(file, contents[i]); err != nil {
				return 0, err
			}
		}
		dir := store.StandardsDir(repo)
		if err := safepath.Check(dir); err != nil {
			return 0, err
		}
		if err := os.MkdirAll(dir, 0777); err != nil {
			return 0, err
		}
		for i, file := range files {
			filename := filepath.Base(file)
			target := filepath.Join(dir, filename)
			if err := safepath.Check(target); err != nil {
				return 0, err
			}
			status, err := client.UploadDocument(filename, contents[i])
			if err != nil {
				return 0, &meko.MekoUnavailable{Message: err.Error() + " Check the destination in the Meko portal and reconcile the datapack before retrying."}
			}
			if err := saveStandard(target, contents[i]); err != nil {
				return 0, fmt.Errorf("uploaded %s but could not save the approved copy: %w", filename, err)
			}
			if err := printJSON(stdout, jsjson.New("filename", filename, "status", status)); err != nil {
				return 1, err
			}
		}
		return 0, nil

	case "recall":
		maxBytes, err := byteBudget("max-bytes", values.maxBytes, values.hasMaxBytes)
		if err != nil {
			return 0, err
		}
		maxResponseBytes, err := byteBudget("max-response-bytes", values.maxResponseBytes, values.hasMaxRespBytes)
		if err != nil {
			return 0, err
		}
		var mekoAnswer any
		hasMekoAnswer := false
		if values.hasMekoAnswer {
			if values.mekoAnswer != "-" || values.hasQuery {
				return 0, &gate.InvalidInput{Message: "Use --meko-answer - without --query to read JSON from stdin"}
			}
			mekoAnswer, err = readStdinJSON(stdin)
			if err != nil {
				return 0, err
			}
			hasMekoAnswer = true
		}
		var query *string
		if values.hasQuery {
			q := values.query
			query = &q
		}
		var ref *string
		if values.hasRef {
			r := values.ref
			ref = &r
		}
		var explain *bool
		if values.explain {
			b := true
			explain = &b
		}
		answer, err := memory.RecallDecisions(repo, memory.RecallRequest{
			Query:            query,
			MekoAnswer:       mekoAnswer,
			HasMekoAnswer:    hasMekoAnswer,
			Ref:              ref,
			Paths:            values.paths,
			Brief:            values.brief,
			Explain:          explain,
			MaxBytes:         maxBytes,
			MaxResponseBytes: maxResponseBytes,
		})
		if err != nil {
			return 0, err
		}
		serialized := contextfit.SerializeRecall(answer)
		if answer.String("commit") == "" {
			serialized += "\n"
		}
		if _, err := io.WriteString(stdout, serialized); err != nil {
			return 1, err
		}
		return 0, nil

	case "handoff":
		if id != "create" && id != "check" {
			return 0, &gate.InvalidInput{Message: "Use handoff create or handoff check"}
		}
		file, err := required(values.file, "--file")
		if err != nil {
			return 0, err
		}
		tasks, err := readJSON(file, file, 0)
		if err != nil {
			return 0, err
		}
		base := "HEAD"
		if values.hasBase {
			base = values.base
		}
		if id == "create" {
			var query *string
			if values.hasQuery {
				q := values.query
				query = &q
			}
			assignments, err := handoff.CreateHandoff(repo, tasks, base, query)
			if err != nil {
				return 0, err
			}
			if _, err := fmt.Fprintln(stdout, jsjson.Stringify(assignments, 0)); err != nil {
				return 1, err
			}
			return 0, nil
		}
		resultsFile, err := required(values.results, "--results")
		if err != nil {
			return 0, err
		}
		results, err := readJSON(resultsFile, resultsFile, 0)
		if err != nil {
			return 0, err
		}
		report, err := handoff.CheckHandoff(repo, tasks, results, values.heads, base, values.resolves)
		if err != nil {
			return 0, err
		}
		if err := printJSON(stdout, report); err != nil {
			return 1, err
		}
		return verdictCode(report.String("verdict")), nil

	case "review":
		if values.staged && (values.hasBase || len(values.heads) > 0 || values.strict) {
			return 0, &gate.InvalidInput{Message: "Use --staged without --base, --head or --strict"}
		}
		var base, head string
		if values.staged {
			base, err = run.ResolveCommit(repo, "HEAD")
			if err != nil {
				return 0, err
			}
			head, err = run.StagedCommit(repo, base)
			if err != nil {
				return 0, err
			}
		} else {
			base, err = required(values.base, "--base")
			if err != nil {
				return 0, err
			}
			headArg := ""
			if len(values.heads) > 0 {
				headArg = values.heads[0]
			}
			head, err = required(headArg, "--head")
			if err != nil {
				return 0, err
			}
		}
		// The hook's index belongs to the pending commit. Review worktrees need their own.
		_ = os.Unsetenv("GIT_INDEX_FILE")
		report, err := memory.Review(repo, base, head, values.strict)
		if err != nil {
			return 0, err
		}
		if err := printJSON(stdout, report); err != nil {
			return 1, err
		}
		findings, _ := report.Get("findings").([]any)
		inconclusive := report.Get("inconclusive") == true
		if values.strict {
			if len(findings) > 0 {
				return 3, nil
			}
			if inconclusive {
				return 5, nil
			}
			return 0, nil
		}
		if inconclusive {
			_, _ = fmt.Fprintln(stderr, "Review inconclusive. No rule reached the second check. See couldNotCheck for base test errors or skips.")
			return 5, nil
		}
		if len(findings) == 0 {
			return 0, nil
		}
		return 3, nil

	case "hook":
		if id != "install" || len(values.positionals) != 2 {
			return 0, &gate.InvalidInput{Message: "Usage: proofmemory hook install"}
		}
		// Our git helper disables hooks, so ask Git directly for the configured path.
		cmd := exec.Command("git", "rev-parse", "--path-format=absolute", "--git-path", "hooks/pre-commit")
		cmd.Dir = repo
		out, err := cmd.Output()
		if err != nil {
			return 0, err
		}
		hook := jsjson.TrimSpace(jsjson.DecodeBytes(out))
		exe, err := persistentExecutable()
		if err != nil {
			return 0, err
		}
		quote := func(p string) string {
			return "'" + strings.ReplaceAll(strings.ReplaceAll(p, string(os.PathSeparator), "/"), "'", "'\\''") + "'"
		}
		check := quote(exe) + " review --staged || exit $?"
		if err := os.MkdirAll(filepath.Dir(hook), 0777); err != nil {
			return 0, err
		}
		f, err := os.OpenFile(hook, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0755)
		if err != nil {
			if errors.Is(err, os.ErrExist) {
				return 0, &gate.InvalidInput{Message: fmt.Sprintf("%s already exists. Add this line by hand:\n%s", hook, check)}
			}
			return 0, err
		}
		_, writeErr := io.WriteString(f, "#!/bin/sh\n"+check+"\n")
		closeErr := f.Close()
		if writeErr != nil {
			return 0, writeErr
		}
		if closeErr != nil {
			return 0, closeErr
		}
		_, _ = fmt.Fprintf(stdout, "Installed %s\n", hook)
		return 0, nil

	case "revoke":
		reqID, err := required(id, "ID")
		if err != nil {
			return 0, err
		}
		reason, err := required(values.reason, "--reason")
		if err != nil {
			return 0, err
		}
		res, err := memory.Revoke(repo, reqID, reason)
		if err != nil {
			return 0, err
		}
		if err := printJSON(stdout, res); err != nil {
			return 1, err
		}
		return 0, nil

	case "keygen":
		if values.key == "" || values.pub == "" {
			return 0, &gate.InvalidInput{Message: "keygen requires --key and --pub"}
		}
		return 0, generateKeys(repo, values.key, values.pub)

	case "sign":
		if id == "" || values.key == "" {
			return 0, &gate.InvalidInput{Message: "sign requires ID and --key"}
		}
		return 0, signReceipt(repo, id, values.key)

	case "audit":
		if values.signatures != (values.pub != "") {
			return 0, &gate.InvalidInput{Message: "Use --signatures and --pub together"}
		}
		found := store.History{}
		res, err := store.Audit(repo, found)
		if err != nil {
			return 0, err
		}
		out := jsjson.New("ok", res.OK)
		if res.OK && values.signatures {
			if err := store.VerifySignatures(repo, found, values.pub); err != nil {
				out.Set("ok", false)
				out.Set("reason", err.Error())
				res.OK = false
			}
		}
		if res.Reason != "" {
			out.Set("firstBadSeq", res.FirstBadSeq)
			out.Set("reason", res.Reason)
		}
		out.Set("records", len(res.Records))
		out.Set("droppedTail", res.DroppedTail)
		if err := printJSON(stdout, out); err != nil {
			return 1, err
		}
		if res.OK {
			return 0, nil
		}
		return 1, nil

	case "doctor":
		if !values.rules {
			return runDoctor(repo, stdout)
		}
		ref := "HEAD"
		if values.hasRef {
			ref = values.ref
		}
		states, err := store.ReceiptsOrdered(repo)
		if err != nil {
			return 0, err
		}
		active := memory.ActiveProofs(states)
		runs, err := memory.ReplayProofs(repo, ref, active)
		if err != nil {
			return 0, err
		}
		holds := []any{}
		broken := []any{}
		couldNotCheck := []any{}
		for _, state := range active {
			rid := state.Receipt.String("id")
			ruleKey := state.Receipt.Get("ruleKey")
			claim := state.Receipt.Get("claim")
			result := runs[rid]
			why := result.Detail
			if result.Outcome == "pass" {
				why = "Proof test passed"
			}
			rule := jsjson.New("id", rid, "ruleKey", ruleKey, "claim", claim, "why", why)
			if result.Outcome == "pass" {
				holds = append(holds, rule)
			} else if result.Outcome == "error" {
				couldNotCheck = append(couldNotCheck, rule)
			} else {
				ruleKeyStr := state.Receipt.String("ruleKey")
				rule.Set("nextSteps", []any{
					fmt.Sprintf(`proofmemory revoke %s --reason "Rule no longer holds"`, rid),
					fmt.Sprintf("For a replacement, run proofmemory submit --file decision.json with the same ruleKey (%s).", ruleKeyStr),
				})
				broken = append(broken, rule)
			}
		}
		if err := printJSON(stdout, jsjson.New("ref", ref, "holds", holds, "broken", broken, "couldNotCheck", couldNotCheck)); err != nil {
			return 1, err
		}
		if len(broken) > 0 {
			return 3, nil
		}
		if len(couldNotCheck) > 0 {
			return 5, nil
		}
		return 0, nil

	case "mcp":
		return 0, mcp.ServeWithEnv(repo, stdin, stdout, loadRepoEnv)
	}
	return 1, fmt.Errorf("Unknown command: %s", command)
}
