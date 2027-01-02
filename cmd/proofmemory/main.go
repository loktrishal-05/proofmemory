package main

import (
	"os"
	"os/signal"
	"syscall"

	"github.com/loktrishal-05/proofmemory/internal/cli"
)

func main() {
	signal.Ignore(syscall.SIGPIPE)
	os.Exit(cli.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
