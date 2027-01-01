package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

const timingUsage = "Usage: proofmemory-bench timing [--runs N] PATH_TO_PROOFMEMORY"

var timingCommands = [][]string{
	{"--help"},
	{"brief", "show"},
	{"audit"},
	{"recall", "--meko-answer", "-", "--brief", "--path", "showcase/src/api/invoices.js"},
	{"doctor", "--rules", "--ref", "HEAD"},
}

type timingSample struct {
	elapsed time.Duration
	exit    int
	bytes   int
}

func timeCommand(root, binary string, args []string, answer []byte) (timingSample, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir = root
	cmd.Stdin = bytes.NewReader(answer)
	start := time.Now()
	out, err := cmd.Output()
	elapsed := time.Since(start)
	if ctx.Err() != nil {
		return timingSample{}, ctx.Err()
	}
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		return timingSample{}, err
	}
	return timingSample{elapsed: elapsed, exit: cmd.ProcessState.ExitCode(), bytes: len(out)}, nil
}

func runTiming(root string, args []string, stdout io.Writer) error {
	flags := flag.NewFlagSet("timing", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	runs := flags.Int("runs", 15, "measurements per command")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			_, err := fmt.Fprintln(stdout, timingUsage)
			return err
		}
		return fmt.Errorf("%s\n%w", timingUsage, err)
	}
	if flags.NArg() != 1 || *runs < 1 {
		return errors.New(timingUsage)
	}
	binary, err := filepath.Abs(flags.Arg(0))
	if err != nil {
		return err
	}
	answer, err := os.ReadFile(filepath.Join(root, "results", "transfer", "meko-answer-1.json"))
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(stdout, "%s/%s, %d logical CPUs, %d runs each, median\n",
		runtime.GOOS, runtime.GOARCH, runtime.NumCPU(), *runs); err != nil {
		return err
	}
	for _, command := range timingCommands {
		var times []time.Duration
		var last timingSample
		for i := 0; i < *runs; i++ {
			last, err = timeCommand(root, binary, command, answer)
			if err != nil {
				return fmt.Errorf("%s: %w", strings.Join(command, " "), err)
			}
			times = append(times, last.elapsed)
		}
		slices.Sort(times)
		median := times[len(times)/2]
		if _, err := fmt.Fprintf(stdout, "%s | go %.0f ms | exit %d | output bytes %d\n",
			strings.Join(command, " "), float64(median)/float64(time.Millisecond), last.exit, last.bytes); err != nil {
			return err
		}
	}
	return nil
}
