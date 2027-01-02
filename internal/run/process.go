package run

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

const maxOutput = 8 * 1024 * 1024
const testTimeout = 60 * time.Second

type CommandError struct {
	Command  string
	Code     string
	ExitCode int
	Signal   string
	Killed   bool
	Stdout   string
	Stderr   string
	message  string
	cause    error
}

func (e *CommandError) Error() string { return e.message }

func (e *CommandError) Unwrap() error { return e.cause }

type outputBuffer struct {
	buffer   bytes.Buffer
	limit    int
	exceeded func()
}

func (b *outputBuffer) Write(p []byte) (int, error) {
	if b.limit < 0 {
		return b.buffer.Write(p)
	}
	n := min(len(p), b.limit-b.buffer.Len())
	b.buffer.Write(p[:n])
	if n < len(p) {
		b.exceeded()
	}
	return len(p), nil
}

func execute(cmd *exec.Cmd, name string, limit int, timeout time.Duration, tree bool) (string, error) {
	stdout, _, err := capture(cmd, name, limit, timeout, tree)
	return stdout, err
}

// CaptureNode captures both streams with Node's spawnSync default buffer limit.
func CaptureNode(cmd *exec.Cmd, timeout time.Duration) (string, string, error) {
	return capture(cmd, "node", 1024*1024, timeout, true)
}

func capture(cmd *exec.Cmd, name string, limit int, timeout time.Duration, tree bool) (string, string, error) {
	exceeded := make(chan string, 1)
	var once sync.Once
	mark := func(stream string) {
		once.Do(func() {
			exceeded <- stream
		})
	}
	stdout := &outputBuffer{limit: limit, exceeded: func() { mark("stdout") }}
	stderr := &outputBuffer{limit: limit, exceeded: func() { mark("stderr") }}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	kill, closeTree, err := startProcess(cmd, tree)
	if err != nil {
		code := processErrorCode(err)
		message := err.Error()
		if code != "" {
			message = "spawn " + name + " " + code
		}
		return "", "", &CommandError{Command: strings.Join(cmd.Args, " "), Code: code, ExitCode: -1, message: message, cause: err}
	}
	defer closeTree()

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var timer *time.Timer
	var deadline <-chan time.Time
	if timeout > 0 {
		timer = time.NewTimer(timeout)
		defer timer.Stop()
		deadline = timer.C
	}
	var stream string
	var killed bool
	select {
	case err = <-done:
		select {
		case stream = <-exceeded:
		default:
		}
	case stream = <-exceeded:
		_ = kill()
		err = <-done
	case <-deadline:
		killed = true
		_ = kill()
		err = <-done
	}

	out := jsjson.DecodeBytes(stdout.buffer.Bytes())
	diagnostic := jsjson.DecodeBytes(stderr.buffer.Bytes())
	if err == nil && stream == "" && !killed {
		return out, diagnostic, nil
	}
	command := strings.Join(cmd.Args, " ")
	failure := &CommandError{
		Command: command, ExitCode: cmd.ProcessState.ExitCode(), Signal: processSignal(cmd.ProcessState),
		Killed: killed, Stdout: out, Stderr: diagnostic, cause: err,
		message: fmt.Sprintf("Command failed: %s\n%s", command, diagnostic),
	}
	if stream != "" {
		failure.Code = "ERR_CHILD_PROCESS_STDIO_MAXBUFFER"
		failure.message = stream + " maxBuffer length exceeded"
	}
	return out, diagnostic, failure
}

func processErrorCode(err error) string {
	switch {
	case errors.Is(err, exec.ErrNotFound), errors.Is(err, os.ErrNotExist):
		return "ENOENT"
	case errors.Is(err, os.ErrPermission):
		return "EACCES"
	}
	return ""
}
