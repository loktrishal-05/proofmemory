// Package cli implements the ProofMemory command-line interface.
package cli

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/loktrishal-05/proofmemory/internal/gate"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/meko"
	"github.com/loktrishal-05/proofmemory/internal/memory"
	"github.com/loktrishal-05/proofmemory/internal/run"
	"github.com/loktrishal-05/proofmemory/internal/stats"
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
				// Usage recording is optional and independent of the command result.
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
		return commandMcpConfig(stdout)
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
		return commandStats(repo, stdout)
	case "resume":
		return commandResume(repo, values, stdout)
	case "brief":
		return commandBrief(repo, id, values, stdout)
	case "submit":
		return commandSubmit(repo, values, stdout)
	case "list":
		return commandList(repo, stdout)
	case "show":
		return commandShow(repo, id, stdout)
	case "export":
		return commandExport(repo, cwd, values)
	case "dashboard":
		return commandDashboard(repo, cwd, values)
	case "map":
		return commandMap(repo, id, values, stdout)
	case "counter":
		return commandCounter(repo, id, values, stdout)
	case "share":
		return commandShare(repo, id, values, stdin, stdout, stderr)
	case "standards":
		return commandStandards(repo, values, stdin, stdout, stderr)
	case "recall":
		return commandRecall(repo, values, stdin, stdout)
	case "handoff":
		return commandHandoff(repo, id, values, stdout)
	case "review":
		return commandReview(repo, values, stdout, stderr)
	case "hook":
		return commandHook(repo, id, values, stdout)
	case "revoke":
		return commandRevoke(repo, id, values, stdout)
	case "keygen":
		return commandKeygen(repo, values)
	case "sign":
		return commandSign(repo, id, values)
	case "audit":
		return commandAudit(repo, values, stdout)
	case "doctor":
		return commandDoctor(repo, values, stdout)
	case "mcp":
		return commandMcp(repo, stdin, stdout, loadRepoEnv)
	}
	return 1, fmt.Errorf("Unknown command: %s", command)
}
