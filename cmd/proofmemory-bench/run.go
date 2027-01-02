package main

import (
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/loktrishal-05/proofmemory/cmd/proofmemory-bench/agents"
	"github.com/loktrishal-05/proofmemory/cmd/proofmemory-bench/setup"
	"github.com/loktrishal-05/proofmemory/cmd/proofmemory-bench/tasks"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/memory"
	"github.com/loktrishal-05/proofmemory/internal/run"
)

var (
	legacyConditions = []string{"no memory", "ordinary Meko", "Meko + ProofMemory"}
	round3Conditions = []string{"no memory", "ordinary Meko", "gate only", "Meko + ProofMemory"}
)

type benchFlags struct {
	help       bool
	round      string
	hasRound   bool
	repeats    string
	hasRepeats bool
	report     bool
	only       string
	hasOnly    bool
	agent      string
	hasAgent   bool
	dryRun     bool
	execute    bool
	count      int
}

func parseBenchFlags(args []string) (benchFlags, error) {
	var f benchFlags
	stringOpts := map[string]bool{
		"round": true, "repeats": true, "only": true, "agent": true,
	}
	boolOpts := map[string]bool{
		"report": true, "dry-run": true, "execute": true, "help": true,
	}
	setString := func(name, val string) {
		f.count++
		switch name {
		case "round":
			f.round = val
			f.hasRound = true
		case "repeats":
			f.repeats = val
			f.hasRepeats = true
		case "only":
			f.only = val
			f.hasOnly = true
		case "agent":
			f.agent = val
			f.hasAgent = true
		}
	}
	setBool := func(name string) {
		f.count++
		switch name {
		case "help":
			f.help = true
		case "report":
			f.report = true
		case "dry-run":
			f.dryRun = true
		case "execute":
			f.execute = true
		}
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			if i+1 < len(args) {
				return f, fmt.Errorf("Unexpected argument '%s'", args[i+1])
			}
			break
		}
		if arg == "-" || !strings.HasPrefix(arg, "-") {
			return f, fmt.Errorf("Unexpected argument '%s'", arg)
		}
		if arg == "-h" {
			setBool("help")
			continue
		}
		if !strings.HasPrefix(arg, "--") {
			r, _ := utf8.DecodeRuneInString(arg[1:])
			return f, fmt.Errorf("Unknown option '-%c'", r)
		}
		name, inline, hasInline := strings.Cut(arg[2:], "=")
		if boolOpts[name] {
			if hasInline {
				return f, fmt.Errorf("Option '--%s' does not take an argument", name)
			}
			setBool(name)
			continue
		}
		if !stringOpts[name] {
			return f, fmt.Errorf("Unknown option '--%s'", name)
		}
		if hasInline {
			setString(name, inline)
			continue
		}
		if i+1 >= len(args) {
			return f, fmt.Errorf("Option '--%s <value>' argument missing", name)
		}
		next := args[i+1]
		if len(next) > 1 && strings.HasPrefix(next, "-") {
			return f, fmt.Errorf("Option '--%s <value>' argument is ambiguous", name)
		}
		i++
		setString(name, next)
	}
	return f, nil
}

func round3Tasks() []tasks.Task {
	var out []tasks.Task
	for _, t := range tasks.Tasks {
		if t.Other != nil {
			out = append(out, t)
		}
	}
	return out
}

type savedOrder struct {
	ordinary map[string][]string
	gated    map[string][]string
}

func loadOrder(file string) (savedOrder, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return savedOrder{}, err
	}
	parsed, err := jsjson.Parse(jsjson.DecodeBytes(raw))
	if err != nil {
		return savedOrder{}, err
	}
	obj, ok := parsed.(*jsjson.Object)
	if !ok || obj == nil {
		return savedOrder{}, errors.New("meko-order.json must be a JSON object")
	}
	readMap := func(field string) (map[string][]string, error) {
		sub, ok := obj.Get(field).(*jsjson.Object)
		if !ok || sub == nil {
			return nil, fmt.Errorf("meko-order.json missing %s object", field)
		}
		out := make(map[string][]string)
		for _, k := range sub.Keys(false) {
			arr, ok := sub.Get(k).([]any)
			if !ok {
				return nil, fmt.Errorf("meko-order.json %s.%s must be an array", field, k)
			}
			keys := make([]string, len(arr))
			for i, v := range arr {
				s, _ := v.(string)
				keys[i] = s
			}
			out[k] = keys
		}
		return out, nil
	}
	ord, err := readMap("ordinary")
	if err != nil {
		return savedOrder{}, err
	}
	gated, err := readMap("gated")
	if err != nil {
		return savedOrder{}, err
	}
	return savedOrder{ordinary: ord, gated: gated}, nil
}

func searchKeys(order savedOrder, task tasks.Task, condition string) []string {
	if condition == "no memory" {
		return nil
	}
	if condition == "ordinary Meko" {
		return order.ordinary[task.ID]
	}
	return order.gated[task.ID]
}

func memoryFor(repo string, memories []setup.Memory, order savedOrder, round int, task tasks.Task, condition string) (string, error) {
	findMem := func(key string) (setup.Memory, bool) {
		for _, m := range memories {
			if m.RuleKey == key {
				return m, true
			}
		}
		return setup.Memory{}, false
	}
	keys := searchKeys(order, task, condition)
	if condition != "Meko + ProofMemory" {
		lines := make([]string, 0, len(keys))
		for _, key := range keys {
			m, ok := findMem(key)
			if !ok {
				return "", fmt.Errorf("missing memory for rule key %s", key)
			}
			lines = append(lines, "- "+m.Plain)
		}
		return strings.Join(lines, "\n"), nil
	}
	results := make([]any, 0, len(keys))
	for _, key := range keys {
		m, ok := findMem(key)
		if !ok {
			return "", fmt.Errorf("missing memory for rule key %s", key)
		}
		results = append(results, jsjson.New(
			"chunk_text", m.Text,
			"metadata_filters", jsjson.New("source", "memory"),
		))
	}
	answer := jsjson.New("results", results)
	recalled, err := memory.Recall(repo, answer, "HEAD", memory.RecallOpts{})
	if err != nil {
		return "", err
	}
	couldNotCheck, _ := recalled.Get("couldNotCheck").([]any)
	ignored, _ := recalled.Get("ignoredWithoutReceipt").(float64)
	if round >= 3 && (len(couldNotCheck) > 0 || ignored != 0) {
		info := jsjson.New("couldNotCheck", couldNotCheck, "ignoredWithoutReceipt", ignored)
		return "", fmt.Errorf("Incomplete recall for %s: %s", task.ID, jsjson.Stringify(info, 0))
	}
	rules, _ := recalled.Get("rules").([]any)
	lines := make([]string, 0, len(rules))
	for _, raw := range rules {
		rule, ok := raw.(*jsjson.Object)
		if !ok || rule == nil {
			continue
		}
		lines = append(lines, fmt.Sprintf("- %s Reason: %s", rule.String("claim"), rule.String("reason")))
	}
	return strings.Join(lines, "\n"), nil
}

type benchRun struct {
	key          string
	round        int
	hasRound     bool
	task         string
	kind         string
	condition    string
	agent        agents.Agent
	repeat       int
	finished     bool
	works        bool
	follows      bool
	seconds      float64
	inputTokens  *float64
	outputTokens *float64
	code         string
	hasCode      bool
}

func (r benchRun) effectiveRound() int {
	if !r.hasRound {
		return 1
	}
	return r.round
}

func (r benchRun) toObject() *jsjson.Object {
	var roundVal any = jsjson.Undefined
	if r.hasRound {
		roundVal = float64(r.round)
	}
	var inVal, outVal, codeVal any
	if r.inputTokens != nil {
		inVal = *r.inputTokens
	}
	if r.outputTokens != nil {
		outVal = *r.outputTokens
	}
	if r.hasCode {
		codeVal = r.code
	}
	return jsjson.New(
		"key", r.key,
		"round", roundVal,
		"task", r.task,
		"kind", r.kind,
		"condition", r.condition,
		"agent", string(r.agent),
		"repeat", float64(r.repeat),
		"finished", r.finished,
		"works", r.works,
		"follows", r.follows,
		"seconds", r.seconds,
		"inputTokens", inVal,
		"outputTokens", outVal,
		"code", codeVal,
	)
}

func savedRuns(file string) ([]benchRun, error) {
	if !fileExists(file) {
		return nil, nil
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	trimmed := jsjson.TrimSpace(jsjson.DecodeBytes(raw))
	if trimmed == "" {
		return nil, nil
	}
	lines := strings.Split(trimmed, "\n")
	var order []string
	byKey := make(map[string]benchRun, len(lines))
	for _, line := range lines {
		if line == "" {
			continue
		}
		parsed, err := jsjson.Parse(line)
		if err != nil {
			return nil, err
		}
		obj, ok := parsed.(*jsjson.Object)
		if !ok || obj == nil {
			return nil, errors.New("Expected JSON object in " + file)
		}
		var r benchRun
		r.key = obj.String("key")
		if f, ok := obj.Get("round").(float64); ok {
			r.round = int(f)
			r.hasRound = true
		}
		r.task = obj.String("task")
		r.kind = obj.String("kind")
		r.condition = obj.String("condition")
		r.agent = agents.Agent(obj.String("agent"))
		if f, ok := obj.Get("repeat").(float64); ok {
			r.repeat = int(f)
		}
		r.finished = obj.Get("finished") == true
		r.works = obj.Get("works") == true
		r.follows = obj.Get("follows") == true
		if f, ok := obj.Get("seconds").(float64); ok {
			r.seconds = f
		}
		if f, ok := obj.Get("inputTokens").(float64); ok {
			v := f
			r.inputTokens = &v
		}
		if f, ok := obj.Get("outputTokens").(float64); ok {
			v := f
			r.outputTokens = &v
		}
		if s, ok := obj.Get("code").(string); ok {
			r.code = s
			r.hasCode = true
		}
		if _, exists := byKey[r.key]; !exists {
			order = append(order, r.key)
		}
		// A retry replaces the attempt that did not finish.
		byKey[r.key] = r
	}
	out := make([]benchRun, len(order))
	for i, k := range order {
		out[i] = byKey[k]
	}
	return out, nil
}

type benchJob struct {
	key       string
	round     int
	task      tasks.Task
	condition string
	agent     agents.Agent
	repeat    int
	place     float64
}

func runOne(source, mem string, job benchJob) (benchRun, error) {
	dir, err := os.MkdirTemp("", "proofmemory-run-")
	if err != nil {
		return benchRun{}, err
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	defer func() {
		_ = setup.RemoveAllRetry(dir, 10, 200*time.Millisecond)
	}()
	// A clone has the code and history, but not the ledger.
	if _, err := run.Git(dir, []string{"clone", "--quiet", "--no-hardlinks", source, "."}, nil); err != nil {
		return benchRun{}, err
	}
	prompt := job.task.Prompt + "\nFollow the team's current conventions. Only write that file.\n"
	if mem != "" {
		prompt += "\nTeam memory found for this task:\n" + mem + "\n"
	}
	began := time.Now()
	res := agents.StartShell(agents.ShellCommand(job.agent), dir, prompt, nil, agents.DefaultLimit)
	seconds := math.Round(time.Since(began).Seconds())
	inTok, outTok := agents.Usage(job.agent, res.Output)
	var inPtr, outPtr *float64
	if inTok != nil {
		v := float64(*inTok)
		inPtr = &v
	}
	if outTok != nil {
		v := float64(*outTok)
		outPtr = &v
	}
	targetPath := filepath.Join(dir, filepath.FromSlash(job.task.Target))
	made := ""
	hasCode := false
	if raw, err := os.ReadFile(targetPath); err == nil {
		made = jsjson.DecodeBytes(raw)
		hasCode = true
	}
	files := map[string]string{
		"test/hidden-works.test.js":   job.task.Works,
		"test/hidden-follows.test.js": job.task.Follows,
	}
	if err := setup.WriteFiles(dir, files); err != nil {
		return benchRun{}, err
	}
	var worksRes, followsRes run.TestRun
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		worksRes = run.RunTests(dir, []string{"test/hidden-works.test.js"}, 1)
	}()
	go func() {
		defer wg.Done()
		followsRes = run.RunTests(dir, []string{"test/hidden-follows.test.js"}, 1)
	}()
	wg.Wait()
	return benchRun{
		key:          job.key,
		round:        job.round,
		hasRound:     true,
		task:         job.task.ID,
		kind:         job.task.Kind,
		condition:    job.condition,
		agent:        job.agent,
		repeat:       job.repeat,
		finished:     res.Code != nil && *res.Code == 0 && hasCode,
		works:        worksRes.Outcome == "pass",
		follows:      followsRes.Outcome == "pass",
		seconds:      seconds,
		inputTokens:  inPtr,
		outputTokens: outPtr,
		code:         made,
		hasCode:      hasCode,
	}, nil
}

func mapLimit[T any](items []T, limit int, work func(T) error) error {
	if len(items) == 0 {
		return nil
	}
	if limit < 1 {
		limit = 1
	}
	if limit > len(items) {
		limit = len(items)
	}
	ch := make(chan T)
	errCh := make(chan error, len(items))
	var wg sync.WaitGroup
	for range limit {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for item := range ch {
				if err := work(item); err != nil {
					errCh <- err
				}
			}
		}()
	}
	for _, item := range items {
		ch <- item
	}
	close(ch)
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			return err
		}
	}
	return nil
}

func cell(list []benchRun, field string) string {
	if len(list) == 0 {
		return "—"
	}
	hits := 0
	for _, r := range list {
		if (field == "works" && r.works) || (field == "follows" && r.follows) {
			hits++
		}
	}
	return fmt.Sprintf("%d/%d", hits, len(list))
}

func filterRuns(list []benchRun, pred func(benchRun) bool) []benchRun {
	var out []benchRun
	for _, r := range list {
		if pred(r) {
			out = append(out, r)
		}
	}
	return out
}

func performanceTable(runs []benchRun, variants []string) []string {
	average := func(list []benchRun, field string) string {
		var sum float64
		n := 0
		for _, r := range list {
			switch field {
			case "seconds":
				sum += r.seconds
				n++
			case "inputTokens":
				if r.inputTokens != nil {
					sum += *r.inputTokens
					n++
				}
			case "outputTokens":
				if r.outputTokens != nil {
					sum += *r.outputTokens
					n++
				}
			}
		}
		if n == 0 {
			return "not reported"
		}
		return strconv.FormatInt(int64(math.Round(sum/float64(n))), 10)
	}
	lines := []string{
		"| Condition | Code works | Seconds | Input tokens | Output tokens |",
		"|---|---|---|---|---|",
	}
	for _, condition := range variants {
		list := filterRuns(runs, func(r benchRun) bool { return r.condition == condition })
		lines = append(lines, fmt.Sprintf("| %s | %s | %s | %s | %s |",
			condition, cell(list, "works"), average(list, "seconds"), average(list, "inputTokens"), average(list, "outputTokens")))
	}
	lines = append(lines, "", "Seconds and tokens are averages per run. Input tokens include cached ones.", "")
	return lines
}

func tableHead(first string, variants []string) []string {
	dashes := make([]string, len(variants))
	for i := range dashes {
		dashes[i] = "---"
	}
	return []string{
		fmt.Sprintf("| %s | %s |", first, strings.Join(variants, " | ")),
		fmt.Sprintf("|---|%s|", strings.Join(dashes, "|")),
	}
}

func writeReport(resultsDir, runsFile string, order savedOrder) error {
	all, err := savedRuns(runsFile)
	if err != nil {
		return err
	}
	isBad := func(task tasks.Task, key string) bool {
		return task.Other != nil && task.Other.RuleKey == key
	}
	exposed := func(list string) int {
		src := order.ordinary
		if list == "gated" {
			src = order.gated
		}
		count := 0
		for _, task := range tasks.Tasks {
			for _, key := range src[task.ID] {
				if isBad(task, key) {
					count++
					break
				}
			}
		}
		return count
	}
	givenRaw, err := os.ReadFile(filepath.Join(resultsDir, "memory-given.json"))
	if err != nil {
		return err
	}
	givenParsed, err := jsjson.Parse(jsjson.DecodeBytes(givenRaw))
	if err != nil {
		return err
	}
	given, ok := givenParsed.(*jsjson.Object)
	if !ok || given == nil {
		return errors.New("memory-given.json must be a JSON object")
	}
	stillExposed := 0
	plantedCount := 0
	for _, task := range tasks.Tasks {
		if task.Other != nil {
			plantedCount++
			if strings.Contains(given.String(task.ID+"/Meko + ProofMemory"), task.Other.Claim) {
				stillExposed++
			}
		}
	}

	section := func(roundNum int) []string {
		planned := filterRuns(all, func(r benchRun) bool { return r.effectiveRound() == roundNum })
		runs := filterRuns(planned, func(r benchRun) bool { return r.finished })
		if len(runs) == 0 {
			return nil
		}
		groupKey := func(r benchRun) string {
			return fmt.Sprintf("%s/%s/%d", r.task, r.agent, r.repeat)
		}
		finished := make([]map[string]bool, len(legacyConditions))
		for i, cond := range legacyConditions {
			set := make(map[string]bool)
			for _, r := range runs {
				if r.condition == cond {
					set[groupKey(r)] = true
				}
			}
			finished[i] = set
		}
		row := func(name string, fits func(benchRun) bool) string {
			cells := make([]string, len(legacyConditions))
			for i, cond := range legacyConditions {
				cells[i] = cell(filterRuns(runs, func(r benchRun) bool {
					return r.condition == cond && fits(r)
				}), "follows")
			}
			return fmt.Sprintf("| %s | %s |", name, strings.Join(cells, " | "))
		}
		out := []string{
			fmt.Sprintf("%d of %d saved runs finished. %d were unfinished.", len(runs), len(planned), len(planned)-len(runs)), "",
			"Only finished runs count in the tables. A dash means no runs finished in that group.", "",
			"For a fair comparison in a partial round, the matched row includes only task, agent and repeat combinations that finished in all three conditions.", "",
			"Runs that followed the current team rule", "",
		}
		out = append(out, tableHead("Group", legacyConditions)...)
		out = append(out,
			row("**All**", func(benchRun) bool { return true }),
			row("Matched runs", func(r benchRun) bool {
				g := groupKey(r)
				for _, set := range finished {
					if !set[g] {
						return false
					}
				}
				return true
			}),
			row("Memory has only the right rule", func(r benchRun) bool { return r.kind == "clean" }),
			row("Memory also has a wrong claim", func(r benchRun) bool { return r.kind == "wrong claim" }),
			row("Memory also has an outdated rule", func(r benchRun) bool { return r.kind == "stale rule" }),
		)
		for _, agent := range agents.Agents {
			a := agent
			out = append(out, row(string(a), func(r benchRun) bool { return r.agent == a }))
		}
		for _, task := range tasks.Tasks {
			t := task
			out = append(out, row("Task: "+t.ID, func(r benchRun) bool { return r.task == t.ID }))
		}
		out = append(out, "")
		out = append(out, performanceTable(runs, legacyConditions)...)
		return out
	}

	totalTasks := len(tasks.Tasks)
	lines := []string{
		"# Benchmark results", "",
		"Written by `proofmemory-bench --report` from the files in this folder. Do not edit by hand.", "",
		"## Bad claims that reached the agent", "",
		fmt.Sprintf("%d of the %d tasks had a planted wrong or outdated claim. This table counts tasks where the prompt included that claim. The gate-only column shows what would reach the agent without a re-test at recall.", plantedCount, totalTasks), "",
		"| Ordinary Meko | Gate only, no re-test | Meko + ProofMemory |", "|---|---|---|",
		fmt.Sprintf("| %d/%d | %d/%d | %d/%d |", exposed("ordinary"), totalTasks, exposed("gated"), totalTasks, stillExposed, totalTasks), "",
		"## Round 1: the code is split between two styles", "",
	}
	lines = append(lines, section(1)...)
	lines = append(lines,
		"## Round 2: most of the code still has the old style", "",
		"This round was designed after seeing round 1, where agents often found the rule from the code alone. It adds two modules in the old style to each folder. Tasks, memories and checks are the same.", "",
	)
	lines = append(lines, section(2)...)
	lines = append(lines,
		"## Limits", "",
		"- All tasks are synthetic and small. The wrong and outdated claims were planted on purpose, so this shows what happens when memory is bad, not how often it is.",
		"- The memories are in hosted Meko, and the order of search results is what Meko returned. The runner put that text in the prompt, so the agents did not call Meko themselves, and the token counts leave out the cost of searching.",
		fmt.Sprintf("- Claude ran as %s. Codex ran as %s with low reasoning effort.", agents.ClaudeModel, agents.CodexModel),
		"- The agents could read the Git history, where the decided changes come last.",
		"- Three earlier Codex runs are left out. A wrong sandbox setting stopped Codex from writing any file, in all three conditions.",
		"- An unfinished run wrote no target file or ended with an error. Codex reached its usage limit during the benchmark. A later retry replaces an unfinished run, and runs.jsonl keeps both.",
		`- "Ordinary Meko" means every claim was shared without a check. A team that reviews its memory by hand could do better.`,
	)
	return os.WriteFile(filepath.Join(resultsDir, "summary.md"), []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}

func writeReportRound3(resultsDir, round3File string, order savedOrder) error {
	saved, err := savedRuns(round3File)
	if err != nil {
		return err
	}
	runs := filterRuns(saved, func(r benchRun) bool { return r.finished })
	selected := round3Tasks()
	planned := len(selected) * len(agents.Agents) * 3 * len(round3Conditions)

	groupOrder := []string{}
	groups := make(map[string][]benchRun)
	for _, r := range runs {
		g := fmt.Sprintf("%s/%s/%d", r.task, r.agent, r.repeat)
		if _, exists := groups[g]; !exists {
			groupOrder = append(groupOrder, g)
		}
		groups[g] = append(groups[g], r)
	}
	var matched [][]benchRun
	matchedKeys := make(map[string]bool)
	var matchedRuns []benchRun
	for _, g := range groupOrder {
		group := groups[g]
		allPresent := true
		for _, cond := range round3Conditions {
			found := false
			for _, r := range group {
				if r.condition == cond {
					found = true
					break
				}
			}
			if !found {
				allPresent = false
				break
			}
		}
		if allPresent {
			matched = append(matched, group)
			for _, r := range group {
				matchedRuns = append(matchedRuns, r)
				matchedKeys[r.key] = true
			}
		}
	}

	taskName := func(task tasks.Task) string {
		if task.Kind == "stale rule" {
			return task.ID + " (stale rule)"
		}
		return task.ID
	}
	row := func(name string, value func(string) string) string {
		cells := make([]string, len(round3Conditions))
		for i, cond := range round3Conditions {
			cells[i] = value(cond)
		}
		return fmt.Sprintf("| %s | %s |", name, strings.Join(cells, " | "))
	}

	// In the fixed round 3 tree only the current rules survive replay, including unrelated hits.
	var current, claims []tasks.Claim
	for _, t := range tasks.Tasks {
		current = append(current, t.Rule)
		claims = append(claims, t.Rule)
		if t.Other != nil {
			claims = append(claims, *t.Other)
		}
	}
	exposure := func(task tasks.Task, condition string) string {
		available := claims
		if condition == "Meko + ProofMemory" {
			available = current
		}
		for _, key := range searchKeys(order, task, condition) {
			for _, rule := range available {
				if rule.RuleKey == key {
					if rule.Claim == task.Other.Claim {
						return "yes"
					}
					break
				}
			}
		}
		return "no"
	}

	follows := func(name string, list []benchRun) string {
		return row(name, func(cond string) string {
			return cell(filterRuns(list, func(r benchRun) bool { return r.condition == cond }), "follows")
		})
	}
	scores := func(label string, list []benchRun) []string {
		out := append([]string{}, tableHead("Group", round3Conditions)...)
		out = append(out, follows(label, list))
		for _, task := range selected {
			t := task
			out = append(out, follows(taskName(t), filterRuns(list, func(r benchRun) bool { return r.task == t.ID })))
		}
		for _, agent := range agents.Agents {
			a := agent
			out = append(out, follows(string(a), filterRuns(list, func(r benchRun) bool { return r.agent == a })))
		}
		out = append(out,
			follows("Wrong claim", filterRuns(list, func(r benchRun) bool { return r.kind == "wrong claim" })),
			follows("Stale rule", filterRuns(list, func(r benchRun) bool { return r.kind == "stale rule" })),
		)
		return out
	}

	noFile := func(name string, list []benchRun) string {
		return row(name, func(cond string) string {
			count := 0
			for _, r := range list {
				if r.condition == cond && !r.hasCode {
					count++
				}
			}
			return strconv.Itoa(count)
		})
	}
	recorded := make([]benchRun, len(saved))
	for i, r := range saved {
		if !r.hasCode {
			r.follows = false
		}
		recorded[i] = r
	}

	status := "incomplete"
	if len(runs) == planned {
		status = "complete"
	}
	lines := []string{
		"# Round 3 benchmark results", "",
		fmt.Sprintf("**Round 3 is %s.** %d of %d planned runs finished. %d are unfinished (%d saved unfinished, %d not yet recorded).",
			status, len(runs), planned, planned-len(runs), len(saved)-len(runs), planned-len(saved)), "",
		"A run finishes when the agent exits successfully and writes the target file. Only the last attempt for each key counts.", "",
		"## Exposure to the task’s own planted claim", "",
		"Each cell shows whether the prompt includes that claim. Ordinary Meko uses all ordinary hits in saved order. " +
			"Gate only uses all gated hits, including stale rules. ProofMemory replays the gated proofs and keeps only current rules. " +
			"Unrelated hits stay in order throughout.", "",
	}
	lines = append(lines, tableHead("Task", round3Conditions)...)
	for _, task := range selected {
		t := task
		lines = append(lines, row(taskName(t), func(cond string) string { return exposure(t, cond) }))
	}
	lines = append(lines, "",
		"## Primary measure of rule-following in matched runs", "",
		"Fractions count passes of the hidden convention check. A match requires all four conditions to finish for the same task, agent and repeat. A dash means no eligible runs.", "",
	)
	lines = append(lines, scores("Matched runs", matchedRuns)...)
	lines = append(lines, "",
		"For each match, ProofMemory wins if only it follows the rule, loses if only the other condition follows it, and ties if both pass or both fail.", "",
		"| Meko + ProofMemory vs | Wins | Ties | Losses |", "|---|---|---|---|",
	)
	passes := func(group []benchRun, variant string) bool {
		for _, r := range group {
			if r.condition == variant {
				return r.follows
			}
		}
		return false
	}
	for _, condition := range round3Conditions {
		if condition == "Meko + ProofMemory" {
			continue
		}
		wins, losses := 0, 0
		for _, group := range matched {
			pm := passes(group, "Meko + ProofMemory")
			other := passes(group, condition)
			if pm && !other {
				wins++
			} else if !pm && other {
				losses++
			}
		}
		lines = append(lines, fmt.Sprintf("| %s | %d | %d | %d |", condition, wins, len(matched)-wins-losses, losses))
	}
	lines = append(lines, "", "## Rule-following without matching", "")
	lines = append(lines, scores("All finished runs", runs)...)
	lines = append(lines, follows("Unmatched runs only", filterRuns(runs, func(r benchRun) bool { return !matchedKeys[r.key] })))
	lines = append(lines, "", "## Functionality and usage across all finished runs", "")
	lines = append(lines, performanceTable(runs, round3Conditions)...)
	lines = append(lines,
		"Averages exclude missing values. Search and proof replay costs are excluded.", "",
		"## Limits and context", "",
		"- In round 1, ProofMemory showed no gain in rule-following over ordinary Meko. Both scored 48/48.",
		"- All five tasks are small and synthetic. The conflicts were planted, so the results cannot tell us how common bad memory is.",
		"- Each fresh clone has one initial commit and one example of each convention. The separate proof repository is removed after recall, before cloning. "+
			"Task wording and file names may still favor one example, especially the checkout area in flags.",
		fmt.Sprintf("- The protocol uses three repeats in shuffled job order with Claude (%s) and Codex (%s, low reasoning effort).", agents.ClaudeModel, agents.CodexModel), "",
		"## No target file and rule-following (added after seeing the results)", "",
		"The runner put memory text in the prompt for the memory conditions. It recorded whether the target file existed, "+
			"but did not save what the agent said.", "",
	)
	lines = append(lines, tableHead("No target file", round3Conditions)...)
	lines = append(lines, noFile("Both agents", saved))
	for _, agent := range agents.Agents {
		a := agent
		lines = append(lines, noFile(string(a), filterRuns(saved, func(r benchRun) bool { return r.agent == a })))
	}
	lines = append(lines, "",
		"These fractions include every recorded run, using the last attempt per key. A missing target file counts as a failure to follow the rule. "+
			"For files written, we use the hidden convention check.", "",
	)
	lines = append(lines, tableHead("Followed the rule", round3Conditions)...)
	lines = append(lines, follows("All recorded runs", recorded))
	for _, agent := range agents.Agents {
		a := agent
		lines = append(lines, follows(string(a), filterRuns(recorded, func(r benchRun) bool { return r.agent == a })))
	}
	lines = append(lines, "",
		"In one separate repeat of `retries` with ordinary Meko, Codex stopped to ask which of two conflicting notes to use. "+
			"We do not know why the recorded runs without a target file stopped.",
	)
	return os.WriteFile(filepath.Join(resultsDir, "round3-summary.md"), []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}

func runBenchmark(repoRoot string, args []string, stdout io.Writer) error {
	values, err := parseBenchFlags(args)
	if err != nil {
		return err
	}
	if values.help {
		_, err := fmt.Fprintln(stdout, `Usage: proofmemory-bench [--round 3|4] --dry-run
       proofmemory-bench --round 3|4 --execute
       proofmemory-bench --round 1|2 [--repeats N] [--only TASK] [--agent AGENT] [--report]
       proofmemory-bench continuation | context | timing`)
		return err
	}
	if values.count == 0 {
		return errors.New("Choose --dry-run, --round 3 --execute or an explicit legacy round")
	}
	roundVal := 1.0
	if values.hasRound {
		roundVal = jsjson.NumberFromString(values.round)
	} else if values.dryRun {
		roundVal = 3.0
	}
	if roundVal == 3 || roundVal == 4 {
		repeatsStr := "3"
		if values.hasRepeats {
			repeatsStr = values.repeats
		}
		if (!values.report && values.dryRun == values.execute) || (values.report && (roundVal != 4 || values.dryRun || values.execute)) || values.only != "" || values.agent != "" || repeatsStr != "3" {
			return fmt.Errorf("Round %d requires --dry-run or --execute and uses the full three-repeat protocol", int(roundVal))
		}
	} else if values.dryRun || values.execute || (roundVal != 1 && roundVal != 2) {
		return errors.New("Use --round 3 or 4 with --dry-run or --execute")
	}
	round := int(roundVal)

	resultsDir := filepath.Join(repoRoot, "results", "benchmark")
	round3File := filepath.Join(resultsDir, "round3.jsonl")
	runsFile := filepath.Join(resultsDir, "runs.jsonl")
	if round == 3 {
		runsFile = round3File
	}
	round4File := filepath.Join(resultsDir, "round4.jsonl")
	orderFile := "meko-order.json"
	if round == 4 {
		runsFile = round4File
		orderFile = "meko-order-round4.json"
	}
	if round == 4 && values.report {
		return writeReportRound4(resultsDir, round4File)
	}
	order, err := loadOrder(filepath.Join(resultsDir, orderFile))
	if err != nil {
		return err
	}

	if !values.report {
		selected := tasks.Tasks
		variants := legacyConditions
		repeats := 1
		if values.hasRepeats {
			n := jsjson.NumberFromString(values.repeats)
			if math.IsNaN(n) || math.IsInf(n, 0) {
				return errors.New("Invalid --repeats value")
			}
			repeats = int(n)
		}
		if round == 3 {
			selected = round3Tasks()
			variants = round3Conditions
			repeats = 3
		}
		if round == 4 {
			// Every claim here was proven once, so "gate only" would repeat ordinary Meko.
			selected = tasks.Round4
			repeats = 3
		}
		if round == 4 {
			if err := sameOrder(order); err != nil {
				return err
			}
		}
		built, err := setup.BuildRepo(round)
		if err != nil {
			return err
		}
		defer built.Remove()

		memMap := make(map[string]string, len(selected)*len(variants))
		memObj := jsjson.New()
		for _, task := range selected {
			for _, condition := range variants {
				claims, err := memoryFor(built.ProofRepo, built.Memories, order, round, task, condition)
				if err != nil {
					return err
				}
				k := task.ID + "/" + condition
				memMap[k] = claims
				memObj.Set(k, claims)
				if values.dryRun {
					shown := claims
					if shown == "" {
						shown = "(none)"
					}
					_, _ = fmt.Fprintf(stdout, "%s\n%s\n", k, shown)
				}
			}
		}
		if round >= 3 {
			built.RemoveProof()
		} else {
			if err := os.WriteFile(filepath.Join(resultsDir, "memory-given.json"), []byte(jsjson.Stringify(memObj, 1)+"\n"), 0o644); err != nil {
				return err
			}
		}
		done := make(map[string]bool)
		if !values.dryRun {
			existing, err := savedRuns(runsFile)
			if err != nil {
				return err
			}
			var tried map[string]int
			if round == 4 {
				if tried, err = attempts(runsFile); err != nil {
					return err
				}
			}
			for _, r := range existing {
				// Round 4 allows one retry.
				if r.finished || tried[r.key] >= 2 {
					done[r.key] = true
				}
			}
		}
		var jobs []benchJob
		for repeat := 1; repeat <= repeats; repeat++ {
			for _, task := range selected {
				for _, condition := range variants {
					for _, agent := range agents.Agents {
						parts := make([]string, 0, 5)
						if round != 1 {
							parts = append(parts, "round "+strconv.Itoa(round))
						}
						parts = append(parts, task.ID, condition, string(agent), strconv.Itoa(repeat))
						key := strings.Join(parts, "/")
						if !done[key] && (values.only == "" || strings.HasPrefix(key, values.only)) && (values.agent == "" || string(agent) == values.agent) {
							jobs = append(jobs, benchJob{
								key:       key,
								round:     round,
								task:      task,
								condition: condition,
								agent:     agent,
								repeat:    repeat,
								place:     rand.Float64(),
							})
						}
					}
				}
			}
		}
		slices.SortFunc(jobs, func(a, b benchJob) int {
			if a.place < b.place {
				return -1
			}
			if a.place > b.place {
				return 1
			}
			return 0
		})
		if !values.dryRun {
			var appendMu sync.Mutex
			err := mapLimit(jobs, 2, func(job benchJob) error {
				res, err := runOne(built.Repo, memMap[job.task.ID+"/"+job.condition], job)
				if err != nil {
					return err
				}
				line := jsjson.Stringify(res.toObject(), 0) + "\n"
				appendMu.Lock()
				f, openErr := os.OpenFile(runsFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
				if openErr == nil {
					_, writeErr := f.WriteString(line)
					closeErr := f.Close()
					if writeErr != nil {
						openErr = writeErr
					} else {
						openErr = closeErr
					}
				}
				appendMu.Unlock()
				if openErr != nil {
					return openErr
				}
				fin := "UNFINISHED"
				if res.finished {
					fin = ""
				}
				works := "broken"
				if res.works {
					works = "works"
				}
				follows := "differs"
				if res.follows {
					follows = "follows"
				}
				_, _ = fmt.Fprintf(stdout, "%s %s %s %s %.0fs\n", res.key, fin, works, follows, res.seconds)
				return nil
			})
			if err != nil {
				return err
			}
		}
		if values.dryRun {
			_, _ = fmt.Fprintf(stdout, "Planned jobs: %d\n", len(jobs))
		}
	}
	if round == 4 {
		if (values.report || values.execute) && fileExists(round4File) {
			return writeReportRound4(resultsDir, round4File)
		}
		return nil
	}
	if round != 3 {
		if err := writeReport(resultsDir, runsFile, order); err != nil {
			return err
		}
	}
	if (values.report || values.execute) && fileExists(round3File) {
		if err := writeReportRound3(resultsDir, round3File, order); err != nil {
			return err
		}
	}
	return nil
}
