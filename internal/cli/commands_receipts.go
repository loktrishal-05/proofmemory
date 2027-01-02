package cli

import (
	"io"
	"slices"

	"github.com/loktrishal-05/proofmemory/internal/gate"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/memory"
	"github.com/loktrishal-05/proofmemory/internal/run"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

func commandSubmit(repo string, values parsedArgs, stdout io.Writer) (int, error) {
	file, err := required(values.file, "--file")
	if err != nil {
		return 0, err
	}
	decision, err := readJSON(file, "The decision file", 2<<20)
	if err != nil {
		return 0, err
	}
	receipt, err := gate.Submit(repo, decision)
	if err != nil {
		return 0, err
	}
	out := receipt.Without("tests")
	rawTests, _ := receipt.Get("tests").([]any)
	paths := make([]any, len(rawTests))
	for i, item := range rawTests {
		if obj, ok := item.(*jsjson.Object); ok {
			paths[i] = obj.Get("path")
		}
	}
	out.Set("tests", paths)
	if err := printJSON(stdout, out); err != nil {
		return 1, err
	}
	return verdictCode(receipt.String("verdict")), nil
}

func commandList(repo string, stdout io.Writer) (int, error) {
	states, err := store.ReceiptsOrdered(repo)
	if err != nil {
		return 0, err
	}
	items := make([]any, len(states))
	for i, state := range states {
		row := jsjson.New("id", state.Receipt.Get("id"), "status", state.Status)
		if state.ConfirmedBy != "" {
			row.Set("confirmedBy", state.ConfirmedBy)
		}
		row.Set("ruleKey", state.Receipt.Get("ruleKey"))
		row.Set("claim", state.Receipt.Get("claim"))
		row.Set("detail", state.Receipt.Get("detail"))
		items[i] = row
	}
	if err := printJSON(stdout, items); err != nil {
		return 1, err
	}
	return 0, nil
}

func commandShow(repo, id string, stdout io.Writer) (int, error) {
	reqID, err := required(id, "ID")
	if err != nil {
		return 0, err
	}
	state, err := memory.ReceiptDetails(repo, reqID)
	if err != nil {
		return 0, err
	}
	if err := printJSON(stdout, state.JSON()); err != nil {
		return 1, err
	}
	return 0, nil
}

func commandExport(repo, cwd string, values parsedArgs) (int, error) {
	path, err := required(values.out, "--out")
	if err != nil {
		return 0, err
	}
	return 0, exportReceipts(repo, fromDir(cwd, path))
}

func commandDashboard(repo, cwd string, values parsedArgs) (int, error) {
	path, err := required(values.out, "--out")
	if err != nil {
		return 0, err
	}
	repos := []string{repo}
	for _, dir := range values.repos {
		root, err := run.RepoRoot(fromDir(cwd, dir))
		if err != nil {
			return 0, err
		}
		if !slices.Contains(repos, root) {
			repos = append(repos, root)
		}
	}
	return 0, writeDashboard(repos, fromDir(cwd, path))
}

func commandRevoke(repo, id string, values parsedArgs, stdout io.Writer) (int, error) {
	reqID, err := required(id, "ID")
	if err != nil {
		return 0, err
	}
	reason, err := required(values.reason, "--reason")
	if err != nil {
		return 0, err
	}
	res, err := memory.Revoke(repo, reqID, reason)
	if err != nil {
		return 0, err
	}
	if err := printJSON(stdout, res); err != nil {
		return 1, err
	}
	return 0, nil
}

func commandKeygen(repo string, values parsedArgs) (int, error) {
	if values.key == "" || values.pub == "" {
		return 0, &gate.InvalidInput{Message: "keygen requires --key and --pub"}
	}
	return 0, generateKeys(repo, values.key, values.pub)
}

func commandSign(repo, id string, values parsedArgs) (int, error) {
	if id == "" || values.key == "" {
		return 0, &gate.InvalidInput{Message: "sign requires ID and --key"}
	}
	return 0, signReceipt(repo, id, values.key)
}

func commandAudit(repo string, values parsedArgs, stdout io.Writer) (int, error) {
	if values.signatures != (values.pub != "") {
		return 0, &gate.InvalidInput{Message: "Use --signatures and --pub together"}
	}
	found := store.History{}
	res, err := store.Audit(repo, found)
	if err != nil {
		return 0, err
	}
	out := jsjson.New("ok", res.OK)
	if res.OK && values.signatures {
		if err := store.VerifySignatures(repo, found, values.pub); err != nil {
			out.Set("ok", false)
			out.Set("reason", err.Error())
			res.OK = false
		}
	}
	if res.Reason != "" {
		out.Set("firstBadSeq", res.FirstBadSeq)
		out.Set("reason", res.Reason)
	}
	out.Set("records", len(res.Records))
	out.Set("droppedTail", res.DroppedTail)
	if err := printJSON(stdout, out); err != nil {
		return 1, err
	}
	if res.OK {
		return 0, nil
	}
	return 1, nil
}
