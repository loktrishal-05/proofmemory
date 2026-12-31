package main

import (
	"fmt"
	"os"
)

const demoUsage = "Usage: proofmemory-demo <gate|brief|handoff|upgrade|story>"

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, demoUsage)
		os.Exit(2)
	}
	cmd := os.Args[1]
	if cmd == "-h" || cmd == "--help" {
		fmt.Println(demoUsage)
		return
	}
	if len(os.Args) > 2 {
		fmt.Fprintf(os.Stderr, "Unexpected argument: %s\n%s\n", os.Args[2], demoUsage)
		os.Exit(2)
	}
	var err error
	switch cmd {
	case "gate":
		err = runGate()
	case "brief":
		err = runBrief()
	case "handoff":
		err = runHandoff()
	case "upgrade":
		err = runUpgrade()
	case "story":
		err = runStory()
	default:
		fmt.Fprintf(os.Stderr, "Unknown subcommand: %s\n%s\n", cmd, demoUsage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
