// Package store implements the append-only receipt ledger and its audit rules.
package store

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/ledger"
)

func LedgerPath(repo string) string {
	return filepath.Join(repo, ".proofmemory", "ledger.jsonl")
}

func ProofRuns(flaky bool) int {
	if flaky {
		return 20
	}
	return 3
}

var identity = []string{"ruleKey", "claim", "reason", "paths", "baseSha", "patchHash", "policy"}

func ReceiptID(receipt *jsjson.Object) string {
	fields := jsjson.New("flaky", receipt.Get("flaky"))
	for _, key := range identity {
		fields.Set(key, receipt.Get(key))
	}
	return "PM-" + ledger.SHA256(jsjson.CanonicalJSON(fields))[:16]
}

func CheckReceipt(receipt *jsjson.Object) string {
	complete := true
	for _, key := range identity {
		if receipt.Get(key) == jsjson.Undefined {
			complete = false
			break
		}
	}
	if complete && receipt.Get("id") != ReceiptID(receipt) {
		return "Receipt ID does not match its content"
	}
	if receipt.Get("verdict") != "verified" {
		return ""
	}
	flaky, ok := receipt.Get("flaky").(bool)
	if !ok && receipt.Get("flaky") != jsjson.Undefined {
		return "Invalid flaky flag"
	}
	evidence, _ := jsjson.ValueOf(receipt.Get("evidence")).(*jsjson.Object)
	before, _ := jsjson.ValueOf(evidence.Get("withoutChange")).([]any)
	after, _ := jsjson.ValueOf(evidence.Get("withChange")).([]any)
	if !validRuns(before, ProofRuns(flaky), "fail", flaky) {
		return "Verified receipt lacks valid failure evidence without the change"
	}
	if !validRuns(after, len(before), "pass", false) {
		return "Verified receipt lacks passing evidence with the change for every seed"
	}
	return ""
}

func validRuns(runs []any, count int, want string, allowPass bool) bool {
	if len(runs) != count {
		return false
	}
	matched := false
	for i, v := range runs {
		run, _ := jsjson.ValueOf(v).(*jsjson.Object)
		if run.Get("seed") != float64(i+1) && run.Get("seed") != i+1 {
			return false
		}
		if run.Get("outcome") == want {
			matched = true
		} else if !allowPass || run.Get("outcome") != "pass" {
			return false
		}
	}
	return matched
}

type Result struct {
	ledger.Verification
	Records     []any
	DroppedTail bool
}

func checkChain(repo string) (Result, error) {
	lines, err := ledger.LoadLines(LedgerPath(repo))
	if err != nil {
		var invalid *ledger.InvalidLedgerJSON
		if !errors.As(err, &invalid) {
			return Result{}, err
		}
		reason := ledger.VerifyChain(invalid.Records).Reason
		if reason == "" {
			reason = invalid.Error()
		}
		return Result{Verification: ledger.Verification{FirstBadSeq: invalid.FirstBadSeq, Reason: reason}, Records: invalid.Records}, nil
	}
	result := Result{ledger.VerifyChain(lines.Records), lines.Records, lines.DroppedTail}
	if result.OK && lines.DroppedTail {
		_, err := jsjson.Parse(lines.Tail)
		if strings.HasPrefix(lines.Tail, "{") && errors.Is(err, io.ErrUnexpectedEOF) {
			return result, nil
		}
		result.OK = false
		result.FirstBadSeq = len(result.Records) + 1
		result.Reason = "Invalid ledger JSON"
		if err == nil {
			result.Reason = "Complete ledger record missing its final newline"
		}
	}
	return result, nil
}

func readRecords(repo string) ([]any, error) {
	result, err := checkChain(repo)
	if err != nil {
		return nil, err
	}
	if !result.OK {
		return nil, fmt.Errorf("The ledger was changed at line %d: %s. Run \"proofmemory audit\"", result.FirstBadSeq, result.Reason)
	}
	return result.Records, nil
}

func Record(repo string, entry any, shouldAppend func() bool) (*jsjson.Object, error) {
	path := LedgerPath(repo)
	var written *jsjson.Object
	err := WithFileLock(path, func() error {
		if _, err := readRecords(repo); err != nil {
			return err
		}
		if shouldAppend != nil && !shouldAppend() {
			return nil
		}
		var err error
		written, err = ledger.AppendLine(path, entry, nil, nil)
		return err
	})
	return written, err
}

type State struct {
	Receipt     *jsjson.Object
	Status      string
	ConfirmedBy string
	Successor   string
	ShareHash   string
}

func (state *State) JSON() *jsjson.Object {
	out := jsjson.New("receipt", state.Receipt, "status", state.Status)
	if state.ConfirmedBy != "" {
		out.Set("confirmedBy", state.ConfirmedBy)
	}
	if state.Successor != "" {
		out.Set("successor", state.Successor)
	}
	return out
}

type History map[string]*State

// Invalid transitions leave the current state intact. Audit reports the
// first failure, while Receipts keeps replaying later events.
func (found History) apply(entry *jsjson.Object) string {
	kind := entry.String("type")
	if kind == "receipt" {
		id := entry.String("id")
		verdict := entry.String("verdict")
		if id == "" || (verdict != "verified" && verdict != "rejected" && verdict != "inconclusive") {
			return "Invalid receipt ID or verdict"
		}
		if prior := found[id]; prior != nil && prior.Status != "inconclusive" {
			return "Duplicate receipt after " + prior.Status
		}
		found[id] = &State{Receipt: entry, Status: verdict}
		return ""
	}
	if kind == "note" && entry.Get("receiptId") == jsjson.Undefined {
		return ""
	}
	id, validID := entry.Get("receiptId").(string)
	target := found[id]
	if !validID || target == nil {
		return "Event refers to an unknown receipt"
	}
	if kind == "revoked" {
		if target.Status == "revoked" {
			return "Receipt already revoked"
		}
		target.Status = "revoked"
		return ""
	}
	if kind != "shared" {
		return "Unknown receipt event"
	}
	if target.Status != "verified" {
		return "Cannot share a " + target.Status + " receipt"
	}
	for _, other := range found {
		if other.Status == "shared" && sameRule(other.Receipt, target.Receipt) {
			other.Status = "superseded"
			other.Successor = id
		}
	}
	target.Status = "shared"
	target.ShareHash = entry.String("hash")
	target.ConfirmedBy = "reported"
	if entry.Get("confirmedBy") == "meko" {
		target.ConfirmedBy = "meko"
	}
	return ""
}

func sameRule(a, b *jsjson.Object) bool {
	// Distinct objects/arrays parsed on different lines are never ===.
	if _, ok := a.Get("ruleKey").([]any); ok {
		return false
	}
	return a.Get("ruleKey") == b.Get("ruleKey")
}

func Audit(repo string, found History) (Result, error) {
	chain, err := checkChain(repo)
	if err != nil || !chain.OK {
		return chain, err
	}
	if found == nil {
		found = History{}
	}
	for i, v := range chain.Records {
		entry := v.(*jsjson.Object)
		reason := found.apply(entry)
		if reason == "" && entry.Get("type") == "receipt" {
			reason = CheckReceipt(entry)
		}
		if reason != "" {
			chain.OK = false
			chain.FirstBadSeq = i + 1
			chain.Reason = reason
			break
		}
	}
	return chain, nil
}

func Receipts(repo string) (History, error) {
	found, _, err := readHistory(repo)
	return found, err
}

// ReceiptsOrdered preserves first insertion order, including when an
// inconclusive receipt is retried and replaced by a new record.
func ReceiptsOrdered(repo string) ([]*State, error) {
	found, order, err := readHistory(repo)
	if err != nil {
		return nil, err
	}
	states := make([]*State, len(order))
	for i, id := range order {
		states[i] = found[id]
	}
	return states, nil
}

func readHistory(repo string) (History, []string, error) {
	records, err := readRecords(repo)
	if err != nil {
		return nil, nil, err
	}
	found := History{}
	var order []string
	pub := os.Getenv("PROOFMEMORY_PUB")
	var verifyShare func(string) bool
	if pub != "" {
		verifyShare = shareVerifier(repo, pub)
	}
	for _, v := range records {
		entry := v.(*jsjson.Object)
		if verifyShare != nil && entry.String("type") == "shared" && !verifyShare(entry.String("hash")) {
			continue
		}
		id := entry.String("id")
		prior := found[id]
		found.apply(entry)
		if prior == nil && found[id] != nil {
			order = append(order, id)
		}
	}
	return found, order, nil
}

func FindReceipt(repo, id string) (*jsjson.Object, error) {
	found, err := Receipts(repo)
	if found[id] == nil {
		return nil, err
	}
	return found[id].Receipt, nil
}
