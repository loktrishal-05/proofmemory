package main

import (
	"os"

	"github.com/loktrishal-05/proofmemory/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
