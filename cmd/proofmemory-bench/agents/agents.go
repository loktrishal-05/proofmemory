// Package agents ports benchmark/agents.ts for running and parsing agent CLIs.
package agents

import (
	"bytes"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

type Agent string

const (
	Claude Agent = "claude"
	Codex  Agent = "codex"

	ClaudeModel = "claude-sonnet-5-6"
	CodexModel  = "gpt-6.2-sol"

	tools          = "Read,Write,Edit,Glob,Grep"
	maxSafeInteger = 9007199254740991
	DefaultLimit   = 240 * time.Second
)

var Agents = []Agent{Claude, Codex}

func Command(agent Agent, isolated bool) []string {
	if agent == Claude {
		allowed := tools
		if isolated {
			allowed = tools + ",Bash"
		}
		return []string{
			"claude", "-p", "--model", ClaudeModel, "--output-format", "json", "--strict-mcp-config",
			"--setting-sources", "", "--disable-slash-commands", "--no-session-persistence",
			"--tools", allowed, "--allowedTools", allowed,
		}
	}
	// The outer Linux jail must allow brief writes inside .git, which workspace-write protects.
	sandbox := []string{"-s", "workspace-write", "-c", "windows.sandbox=unelevated"}
	if isolated {
		sandbox = []string{"-s", "danger-full-access"}
	}
	args := []string{"codex", "exec", "--json", "--ephemeral", "--ignore-user-config"}
	args = append(args, sandbox...)
	args = append(args, "-c", "model="+CodexModel, "-c", "model_reasoning_effort=low", "-")
	return args
}

// ShellCommand matches legacy rounds, which use a shell for Windows command shims.
// Only constant arguments go here.
func ShellCommand(agent Agent) string {
	parts := Command(agent, false)
	out := make([]string, len(parts))
	for i, word := range parts {
		if word == "" {
			out[i] = `""`
		} else {
			out[i] = word
		}
	}
	return strings.Join(out, " ")
}

type ProcessResult struct {
	Code     *int    `json:"code"`
	Output   string  `json:"output"`
	Stderr   string  `json:"stderr"`
	TimedOut bool    `json:"timedOut"`
	Seconds  float64 `json:"seconds"`
}

func (r ProcessResult) ToObject() *jsjson.Object {
	var code any
	if r.Code != nil {
		code = *r.Code
	}
	return jsjson.New(
		"code", code,
		"output", r.Output,
		"stderr", r.Stderr,
		"timedOut", r.TimedOut,
		"seconds", r.Seconds,
	)
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return jsjson.DecodeBytes(b.buf.Bytes())
}

// Start executes argv directly (no shell) with stdin input, env, and timeout.
func Start(argv []string, cwd, input string, env []string, limit time.Duration) ProcessResult {
	if len(argv) == 0 {
		return ProcessResult{Stderr: "empty command"}
	}
	file := argv[0]
	// exec.Command searches the parent PATH before cmd.Env is assigned.
	if env != nil && filepath.Base(file) == file {
		var resolved string
		for _, pair := range env {
			path, ok := strings.CutPrefix(pair, "PATH=")
			if !ok {
				continue
			}
			for _, dir := range filepath.SplitList(path) {
				if !filepath.IsAbs(dir) {
					continue
				}
				if exe, err := exec.LookPath(filepath.Join(dir, file)); err == nil {
					resolved = exe
					break
				}
			}
			break
		}
		if resolved == "" {
			return ProcessResult{Stderr: "spawn " + file + " ENOENT"}
		}
		file = resolved
	}
	cmd := exec.Command(file, argv[1:]...)
	configureCmd(cmd)
	return runProcess(cmd, cwd, input, env, limit)
}

// StartShell executes a constant command string via the platform shell.
func StartShell(command, cwd, input string, env []string, limit time.Duration) ProcessResult {
	cmd := configureShellCmd(command)
	return runProcess(cmd, cwd, input, env, limit)
}

func runProcess(cmd *exec.Cmd, cwd, input string, env []string, limit time.Duration) ProcessResult {
	began := time.Now()
	if limit <= 0 {
		limit = DefaultLimit
	}
	cmd.Dir = cwd
	if env == nil {
		cmd.Env = os.Environ()
	} else {
		cmd.Env = env
	}
	var stdout bytes.Buffer
	var stderr syncBuffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	stdin, pipeErr := cmd.StdinPipe()
	if pipeErr != nil {
		_, _ = stderr.Write([]byte(pipeErr.Error()))
	}
	if err := cmd.Start(); err != nil {
		if stdin != nil {
			_ = stdin.Close()
		}
		_, _ = stderr.Write([]byte(err.Error()))
		return ProcessResult{
			Code:     nil,
			Output:   "",
			Stderr:   stderr.String(),
			TimedOut: false,
			Seconds:  time.Since(began).Seconds(),
		}
	}
	var stdinDone chan struct{}
	if stdin != nil {
		stdinDone = make(chan struct{})
		go func() {
			defer close(stdinDone)
			if input != "" {
				if _, err := stdin.Write([]byte(jsjson.UTF8(input))); err != nil {
					_, _ = stderr.Write([]byte(err.Error()))
				}
			}
			if err := stdin.Close(); err != nil {
				_, _ = stderr.Write([]byte(err.Error()))
			}
		}()
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	timer := time.NewTimer(limit)
	defer timer.Stop()
	var err error
	timedOut := false
	select {
	case err = <-done:
	case <-timer.C:
		timedOut = true
		killTree(cmd)
		err = <-done
	}
	if stdinDone != nil {
		<-stdinDone
	}
	var code *int
	if err == nil {
		zero := 0
		code = &zero
	} else {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			if exitErr.Exited() && exitErr.ExitCode() >= 0 {
				c := exitErr.ExitCode()
				code = &c
			}
		} else {
			_, _ = stderr.Write([]byte(err.Error()))
		}
	}
	return ProcessResult{
		Code:     code,
		Output:   jsjson.DecodeBytes(stdout.Bytes()),
		Stderr:   stderr.String(),
		TimedOut: timedOut,
		Seconds:  time.Since(began).Seconds(),
	}
}

// Events parses each JSONL line of output, skipping lines that are not valid JSON.
func Events(output string) []any {
	lines := strings.Split(output, "\n")
	out := make([]any, 0, len(lines))
	for _, line := range lines {
		parsed, err := jsjson.Parse(line)
		if err == nil {
			out = append(out, parsed)
		}
	}
	return out
}

func safeTokens(value any) (int64, bool) {
	f, ok := value.(float64)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 || f > maxSafeInteger || math.Trunc(f) != f {
		return 0, false
	}
	return int64(f), true
}

func int64Ptr(v int64) *int64 {
	return &v
}

// Usage extracts (inputTokens, outputTokens) from Claude JSON or Codex JSONL output.
// Input tokens include cached reads and creations for Claude.
func Usage(agent Agent, output string) (*int64, *int64) {
	if agent == Claude {
		parsed, err := jsjson.Parse(output)
		if err != nil {
			return nil, nil
		}
		root, ok := parsed.(*jsjson.Object)
		if !ok || root == nil {
			return nil, nil
		}
		used, ok := root.Get("usage").(*jsjson.Object)
		if !ok || used == nil {
			return nil, nil
		}
		var total int64
		allValid := true
		for _, field := range []string{"input_tokens", "cache_read_input_tokens", "cache_creation_input_tokens"} {
			n, valid := safeTokens(used.Get(field))
			if !valid {
				allValid = false
				break
			}
			total += n
		}
		var inPtr *int64
		if allValid && total <= maxSafeInteger {
			inPtr = int64Ptr(total)
		}
		var outPtr *int64
		if n, valid := safeTokens(used.Get("output_tokens")); valid {
			outPtr = int64Ptr(n)
		}
		return inPtr, outPtr
	}
	evts := Events(output)
	var used *jsjson.Object
	for i := len(evts) - 1; i >= 0; i-- {
		obj, ok := evts[i].(*jsjson.Object)
		if ok && obj != nil && obj.Get("type") == "turn.completed" {
			u, ok := obj.Get("usage").(*jsjson.Object)
			if !ok || u == nil {
				return nil, nil
			}
			used = u
			break
		}
	}
	if used == nil {
		return nil, nil
	}
	var inPtr, outPtr *int64
	if n, valid := safeTokens(used.Get("input_tokens")); valid {
		inPtr = int64Ptr(n)
	}
	if n, valid := safeTokens(used.Get("output_tokens")); valid {
		outPtr = int64Ptr(n)
	}
	return inPtr, outPtr
}
