package continuation

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
)

// RunCLI ports benchmark/continuation/run.ts.
func RunCLI(repoRoot string, args []string, stdout io.Writer) error {
	if len(args) != 1 || (args[0] != "--dry-run" && args[0] != "--execute" && args[0] != "--report") {
		return errors.New("Choose exactly one of --dry-run, --execute or --report")
	}
	mode := args[0]
	root := filepath.Join(repoRoot, "results", "benchmark", "continuation")
	switch mode {
	case "--report":
		if pathExists(filepath.Join(root, "plan.json")) {
			md, err := Report(root)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(stdout, md)
			return err
		}
		_, err := fmt.Fprintln(stdout, "No real continuation results recorded.")
		return err
	case "--dry-run":
		return Disposable(func(dir string) error {
			if err := Run(repoRoot, dir, true); err != nil {
				return err
			}
			md, err := Report(dir)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(stdout, md)
			return err
		})
	default:
		if err := Preflight(repoRoot); err != nil {
			return err
		}
		unlock, err := acquireLock()
		if err != nil {
			return err
		}
		defer unlock()
		if err := Run(repoRoot, root, false); err != nil {
			return err
		}
		md, err := Report(root)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(stdout, md)
		return err
	}
}
