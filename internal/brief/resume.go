package brief

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/loktrishal-05/proofmemory/internal/gate"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/ledger"
	"github.com/loktrishal-05/proofmemory/internal/memory"
	"github.com/loktrishal-05/proofmemory/internal/run"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

const ResumeBytes = 4000

// ResumeResult includes the complete report even for broken or inconclusive rules.
type ResumeResult struct {
	Text string
	Code int
}

// Resume pins replay to HEAD, independently of the cursor used for changed paths.
func Resume(repo string, since *string, maxBytes *int) (ResumeResult, error) {
	limit := ResumeBytes
	if maxBytes != nil {
		if err := memory.CheckBytes(maxBytes); err != nil {
			return ResumeResult{}, err
		}
		limit = *maxBytes
	}
	file, err := briefPath(repo)
	if err != nil {
		return ResumeResult{}, err
	}
	st, err := read(file)
	if err != nil {
		return ResumeResult{}, err
	}
	head, err := run.ResolveCommit(repo, "HEAD")
	if err != nil {
		return ResumeResult{}, err
	}
	cursor := head
	if st.goal != nil && since == nil {
		cursor, err = run.ResolveCommit(repo, st.goal.String("commit"))
		if err != nil {
			return ResumeResult{}, err
		}
	}
	if since != nil {
		if jsjson.TrimSpace(*since) == "" || strings.ContainsRune(*since, 0) {
			return ResumeResult{}, &gate.InvalidInput{Message: "since must be non-empty text without NUL"}
		}
		cursor, err = run.ResolveCommit(repo, *since)
		if err != nil {
			return ResumeResult{}, &gate.InvalidInput{Message: "since must resolve to a commit"}
		}
	}
	scope, err := st.goalPaths()
	if err != nil {
		return ResumeResult{}, err
	}
	active, err := auditedProofs(repo)
	if err != nil {
		return ResumeResult{}, err
	}
	runs, err := memory.ReplayProofs(repo, head, active)
	if err != nil {
		return ResumeResult{}, err
	}
	var drift string
	current, err := auditedProofs(repo)
	if err != nil {
		drift = "[warning] Ledger audit incomplete after replay.\n"
		current = nil
	} else if !slices.EqualFunc(active, current, sameProof) {
		drift = "[warning] Active proofs changed during replay.\n"
	}
	// Check the caller's tree after replay so edits made while tests ran are visible.
	files, dirty, err := changedFiles(repo, cursor, head)
	if err != nil {
		return ResumeResult{}, err
	}
	now, err := run.ResolveCommit(repo, "HEAD")
	if err != nil {
		return ResumeResult{}, err
	}
	if now != head {
		current = nil
		drift += "[warning] HEAD changed during replay.\n"
	}
	var report resumeReport
	report.goal = "(none - set with proofmemory brief goal)\n"
	if st.goal != nil {
		report.goal = mandatory(st.goal, st.active)
		for _, note := range slices.Backward(st.active) {
			if isOpen(note) {
				report.open.lines = append(report.open.lines, formatLine(note))
			}
		}
	}
	matches := append(files, scope...)
	if since != nil {
		scope = nil
	}
	if err := report.changedPaths(repo, cursor, head, files, dirty, scope); err != nil {
		return ResumeResult{}, err
	}
	code := report.rulesAt(head, active, current, runs, matches, len(dirty) > 0, drift)
	output, err := report.fit(limit)
	if err != nil {
		return ResumeResult{}, err
	}
	return ResumeResult{Text: output, Code: code}, nil
}

// Use the history populated by Audit so the replay input comes from the very
// same read, including revocations and supersessions. Keep ledger order.
func auditedProofs(repo string) ([]*store.State, error) {
	found := store.History{}
	audit, err := store.Audit(repo, found)
	if err != nil {
		return nil, err
	}
	if !audit.OK || audit.DroppedTail {
		return nil, errors.New("Incomplete or damaged receipt ledger. Run proofmemory audit for details.")
	}
	var states []*store.State
	for _, raw := range audit.Records {
		entry := raw.(*jsjson.Object)
		item := found[entry.String("id")]
		if item != nil && item.Receipt == entry {
			states = append(states, item)
		}
	}
	return memory.ActiveProofs(states), nil
}

func sameProof(a, b *store.State) bool {
	return a != nil && b != nil && a.Receipt.Get("id") == b.Receipt.Get("id") &&
		a.Receipt.Get("hash") == b.Receipt.Get("hash") &&
		a.Status == b.Status && a.ConfirmedBy == b.ConfirmedBy
}

func quoted(value any) string {
	return lineBreaks.Replace(jsjson.Stringify(value, 0))
}

func (r *resumeReport) changedPaths(repo, cursor, head string, files []string, dirty map[string]bool, scope []string) error {
	uncommitted := "none"
	if len(dirty) > 0 {
		uncommitted = "present"
	}
	header := fmt.Sprintf("CHANGED PATHS (since %s; uncommitted: %s", cursor, uncommitted)
	var tiers [3][]string
	outside := 0
	slices.Sort(files)
	for _, path := range files {
		clean, err := ledger.Scrub(path, nil)
		if err != nil {
			return err
		}
		line := quoted(clean)
		tier := 0
		if dirty[path] {
			tier++
			line += " [uncommitted]"
		}
		if len(scope) > 0 && !gate.MatchesPath(scope, path) {
			tier++
			outside++
			line += " [outside-scope]"
		}
		tiers[tier] = append(tiers[tier], line+"\n")
	}
	if len(scope) > 0 {
		header += fmt.Sprintf("; outside scope: %d", outside)
	}
	if cursor != head {
		_, err := run.Git(repo, []string{"merge-base", "--is-ancestor", cursor, head}, nil)
		if err != nil {
			var cmd *run.CommandError
			if !errors.As(err, &cmd) || cmd.ExitCode != 1 {
				return err
			}
			header += "; non-ancestor"
		}
	}
	r.paths.header = header + ")\n"
	for _, tier := range slices.Backward(tiers[:]) {
		r.paths.lines = append(r.paths.lines, tier...)
	}
	return nil
}

// Retain matching rules longest, then prioritize trust within each group.
func proofPriority(item *store.State, matches []string) (string, int) {
	label := "unshared"
	tier := 0
	if item.Status == "shared" {
		label = "shared/" + item.ConfirmedBy
		tier = 1
		if item.ConfirmedBy == "meko" {
			tier = 2
		}
	}
	paths := item.Receipt.Get("paths")
	scopes, _ := paths.([]any)
	// Local discovery reserves "." for explicit queries. Resume ranks root
	// scope against all changed files, just as the decision gate does.
	rootMatch := len(matches) > 0 && slices.Contains(scopes, any("."))
	if rootMatch || memory.ReceiptPathsOverlap(paths, matches, false) {
		tier += 3
	}
	return label, tier
}

func (r *resumeReport) rulesAt(head string, active, current []*store.State, runs map[string]gate.Replay, matches []string, dirty bool, drift string) int {
	valid := map[string]*store.State{}
	for _, item := range current {
		valid[item.Receipt.String("id")] = item
	}
	var warnings strings.Builder
	var broken, unknown bool
	// Three trust levels for each of unmatched and matched proofs.
	var tiers [6][]string
	for _, item := range active {
		proof := item.Receipt
		id := proof.String("id")
		displayID := id
		if !receiptID.MatchString(id) {
			displayID = quoted(id)
		}
		key := quoted(proof.Get("ruleKey"))
		result := runs[id]
		switch result.Outcome {
		case "fail":
			broken = true
			fmt.Fprintf(&warnings, "[not-true] %s (%s) Assertion failed\n", displayID, key)
		case "pass":
			if !sameProof(item, valid[id]) {
				continue
			}
			label, tier := proofPriority(item, matches)
			row := fmt.Sprintf("[passed] %s (%s; %s) %s paths=%s\n", displayID, key, label, quoted(proof.Get("claim")), quoted(proof.Get("paths")))
			tiers[tier] = append(tiers[tier], row)
		default:
			unknown = true
			reason := "Proof test error"
			if result.Skipped > 0 {
				reason = "Proof test skipped cases"
			}
			fmt.Fprintf(&warnings, "[unknown] %s (%s) %s\n", displayID, key, reason)
		}
	}
	for _, tier := range slices.Backward(tiers[:]) {
		r.rules.lines = append(r.rules.lines, tier...)
	}
	r.matched = len(tiers[3]) + len(tiers[4]) + len(tiers[5])
	r.rules.required = warnings.String() + drift
	tree := "clean"
	status := "verified"
	code := 0
	if dirty {
		tree = "dirty"
		status = "unverified - uncommitted changes not replayed"
		code = 5
	} else if len(active) == 0 || unknown || drift != "" {
		status = "inconclusive"
		code = 5
	}
	if broken {
		status = "broken"
		if dirty {
			status += ", unverified - uncommitted changes not replayed"
		}
		code = 3
	}
	r.rules.header = fmt.Sprintf("RULES (HEAD %s; tree: %s; status: %s)\n", head, tree, status)
	return code
}

type resumeReport struct {
	goal               string
	open, rules, paths section
	matched            int
}

type section struct {
	name     string
	header   string
	lines    []string
	required string
	omitted  int
}

func (s *section) footer() string {
	if s.omitted > 0 {
		return fmt.Sprintf("%d %s omitted\n", s.omitted, s.name)
	}
	if len(s.lines) == 0 && s.required == "" {
		return "(none)\n"
	}
	return ""
}

func (r *resumeReport) render() string {
	var b strings.Builder
	b.WriteString("GOAL\n")
	b.WriteString(r.goal)
	for _, s := range []*section{&r.open, &r.rules, &r.paths} {
		b.WriteByte('\n')
		b.WriteString(s.header)
		for _, line := range s.lines {
			b.WriteString(line)
		}
		b.WriteString(s.footer())
		b.WriteString(s.required)
	}
	return b.String()
}

// Each section is in retention order. Charge the change in counter width
// on every removal, including the first and the transition from 9 to 10.
func (r *resumeReport) fit(limit int) (string, error) {
	r.open.header = "OPEN WORK\n"
	r.open.name = "open"
	r.rules.name = "rules"
	r.paths.name = "paths"
	size := len("GOAL\n") + len(jsjson.UTF8(r.goal))
	for _, s := range []*section{&r.open, &r.rules, &r.paths} {
		size += 1 + len(s.header) + len(s.footer()) + len(jsjson.UTF8(s.required))
		for _, line := range s.lines {
			size += len(jsjson.UTF8(line))
		}
	}
	trim := func(s *section, keep int) {
		before, lines, omitted := size, s.lines, s.omitted
		for size > limit && len(s.lines) > keep {
			last := len(s.lines) - 1
			size -= len(jsjson.UTF8(s.lines[last]))
			size -= len(s.footer())
			s.lines = s.lines[:last]
			s.omitted++
			size += len(s.footer())
		}
		// Short lines can be smaller than the counter that replaces them.
		if size > before {
			size, s.lines, s.omitted = before, lines, omitted
		}
	}
	trim(&r.paths, 0)
	trim(&r.rules, r.matched)
	trim(&r.open, 0)
	trim(&r.rules, 0)
	if size > limit {
		return "", &gate.InvalidInput{Message: fmt.Sprintf("maxBytes is too small for mandatory resume sections and warnings. Use at least %d bytes.", size)}
	}
	return r.render(), nil
}
