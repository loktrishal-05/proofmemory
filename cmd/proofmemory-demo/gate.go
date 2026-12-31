// Shows the gate, the rejections, the branch review and the audit on a temporary repository.
// It does not contact Meko or any agent.
package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/loktrishal-05/proofmemory/internal/gate"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/memory"
	"github.com/loktrishal-05/proofmemory/internal/run"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

func runGate() error {
	repo, base, remove, err := createShop()
	if err != nil {
		return err
	}
	defer remove()

	fmt.Println("1. Submit a decision with a test that needs the change")
	decision, err := decide(repo, base, goodChange, nil)
	if err != nil {
		return err
	}
	receipt, err := gate.Submit(repo, decision)
	if err != nil {
		return err
	}
	if receipt.String("verdict") != "verified" {
		return fmt.Errorf("expected verified verdict, got %s: %s", receipt.String("verdict"), receipt.String("detail"))
	}
	evidence, _ := receipt.Get("evidence").(*jsjson.Object)
	fmt.Printf("   %s: %s\n", receipt.String("verdict"), receipt.String("id"))
	fmt.Printf("   without the change: %s\n", evidence.String("failure"))

	fmt.Println("2. Submit bad decisions")
	for _, entry := range badChanges {
		badDecision, err := decide(repo, base, entry.files, nil)
		if err != nil {
			return err
		}
		bad, err := gate.Submit(repo, badDecision)
		if err != nil {
			return err
		}
		if bad.String("verdict") != "rejected" {
			return fmt.Errorf("expected rejected verdict for %q, got %s", entry.name, bad.String("verdict"))
		}
		fmt.Printf("   %s: %s. %s\n", bad.String("verdict"), entry.name, bad.String("detail"))
	}

	fmt.Println("3. Merge the good change, then review a branch that breaks the rule")
	if _, err := commit(repo, goodChange, "Use coded errors"); err != nil {
		return err
	}
	if _, err := run.Git(repo, []string{"switch", "--quiet", "-c", "refunds"}, nil); err != nil {
		return err
	}
	if _, err := commit(repo, oldStyleHandler, "Add refunds"); err != nil {
		return err
	}
	report, err := memory.Review(repo, "main", "refunds", false)
	if err != nil {
		return err
	}
	findings, _ := report.Get("findings").([]any)
	if len(findings) != 1 {
		return fmt.Errorf("expected 1 finding, got %d", len(findings))
	}
	finding, ok := findings[0].(*jsjson.Object)
	if !ok || finding == nil {
		return errors.New("expected finding object")
	}
	fmt.Printf("   broken rule: %s. %s\n", finding.String("id"), finding.String("problem"))

	fmt.Println("4. Edit one receipt by hand")
	file := store.LedgerPath(repo)
	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	tampered := strings.Replace(string(raw), `"rejected"`, `"verified"`, 1)
	if err := os.WriteFile(file, []byte(tampered), 0o644); err != nil {
		return err
	}
	result, err := store.Audit(repo, nil)
	if err != nil {
		return err
	}
	if result.OK {
		return errors.New("expected audit to fail after tampering")
	}
	fmt.Printf("   audit: line %d, %s\n", result.FirstBadSeq, result.Reason)
	return nil
}
