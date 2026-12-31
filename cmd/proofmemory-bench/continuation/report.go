package continuation

import (
	"fmt"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/loktrishal-05/proofmemory/cmd/proofmemory-bench/agents"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

type reportRow struct {
	block        Block
	phase        Phase
	result       *jsjson.Object
	measurements *jsjson.Object
	passed       []bool
	count        int
}

func parsePlan(root string) (PlanData, error) {
	obj, err := ReadObject(filepath.Join(root, "plan.json"))
	if err != nil {
		return PlanData{}, err
	}
	rawBlocks, _ := obj.Get("blocks").([]any)
	blocks := make([]Block, 0, len(rawBlocks))
	for _, raw := range rawBlocks {
		b, ok := raw.(*jsjson.Object)
		if !ok || b == nil {
			continue
		}
		rawOrder, _ := b.Get("order").([]any)
		order := make([]Condition, len(rawOrder))
		for i, v := range rawOrder {
			order[i] = Condition(v.(string))
		}
		rawLabels, _ := b.Get("labels").([]any)
		labels := make([]string, len(rawLabels))
		for i, v := range rawLabels {
			labels[i] = v.(string)
		}
		rep := 0
		if f, ok := b.Get("repeat").(float64); ok {
			rep = int(f)
		}
		blocks = append(blocks, Block{
			Key:    b.String("key"),
			Task:   Scenario(b.String("task")),
			First:  agents.Agent(b.String("first")),
			Second: agents.Agent(b.String("second")),
			Repeat: rep,
			Order:  order,
			Labels: labels,
		})
	}
	slots := 0
	if f, ok := obj.Get("slots").(float64); ok {
		slots = int(f)
	}
	return PlanData{
		Fake:        obj.Get("fake") == true,
		Blocks:      blocks,
		Slots:       slots,
		ClaudeModel: obj.String("claudeModel"),
		CodexModel:  obj.String("codexModel"),
		Fingerprint: obj.String("fingerprint"),
	}, nil
}

// interrupted recovers usage from raw.json when a crash happened after the CLI exited.
func interrupted(slotPath string, block Block, phase Phase) (*jsjson.Object, error) {
	file := filepath.Join(slotPath, "raw.json")
	if !pathExists(file) {
		return jsjson.New(), nil
	}
	raw, err := ReadObject(file)
	if err != nil {
		return nil, err
	}
	agent := block.Second
	if phase == PhaseStart {
		agent = block.First
	}
	inTok, outTok := agents.Usage(agent, raw.String("output"))
	request, err := ReadObject(filepath.Join(slotPath, "request.json"))
	if err != nil {
		return nil, err
	}
	var inVal, outVal any
	if inTok != nil {
		inVal = float64(*inTok)
	}
	if outTok != nil {
		outVal = float64(*outTok)
	}
	return jsjson.New(
		"promptBytes", request.Get("promptBytes"),
		"contextBytes", request.Get("contextBytes"),
		"seconds", raw.Get("seconds"),
		"inputTokens", inVal,
		"outputTokens", outVal,
	), nil
}

func loadRow(root string, block Block, phase Phase) (reportRow, error) {
	slotPath := Slot(root, block, phase)
	result, err := Recorded(slotPath)
	if err != nil {
		return reportRow{}, err
	}
	measurements := result
	if result == nil {
		measurements, err = interrupted(slotPath, block, phase)
		if err != nil {
			return reportRow{}, err
		}
	}
	passed := make([]bool, len(block.Labels))
	count := 0
	var rawPassed []any
	if result != nil {
		rawPassed, _ = result.Get("passed").([]any)
	}
	finished := result != nil && result.Get("finished") == true
	for i := range block.Labels {
		if finished && i < len(rawPassed) && rawPassed[i] == true {
			passed[i] = true
			count++
		}
	}
	return reportRow{
		block:        block,
		phase:        phase,
		result:       result,
		measurements: measurements,
		passed:       passed,
		count:        count,
	}, nil
}

// toFixed2 matches JavaScript's Number.prototype.toFixed(2) rounding on the
// exact binary64 value (ties away from zero, rather than Go's round-half-to-even).
func toFixed2(x float64) string {
	switch {
	case math.IsNaN(x):
		return "NaN"
	case math.IsInf(x, 1):
		return "Infinity"
	case math.IsInf(x, -1):
		return "-Infinity"
	case math.Abs(x) >= 1e21:
		return jsjson.Stringify(x, 0)
	}
	sign := ""
	if x < 0 {
		sign = "-"
		x = -x
	}
	hundred := big.NewInt(100)
	r := new(big.Rat).SetFloat64(x)
	num := new(big.Int).Mul(r.Num(), hundred)
	q, rem := new(big.Int).QuoRem(num, r.Denom(), new(big.Int))
	if new(big.Int).Lsh(rem, 1).Cmp(r.Denom()) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	whole, frac := new(big.Int).QuoRem(q, hundred, new(big.Int))
	return fmt.Sprintf("%s%s.%02d", sign, whole.String(), frac.Int64())
}

func mean(rows []reportRow, field string) string {
	var sum float64
	n := 0
	for _, r := range rows {
		if f, ok := r.measurements.Get(field).(float64); ok {
			sum += f
			n++
		}
	}
	if n == 0 {
		return "missing (0)"
	}
	return fmt.Sprintf("%s (%d)", toFixed2(sum/float64(n)), n)
}

func Summary(root string) (string, error) {
	plan, err := parsePlan(root)
	if err != nil {
		return "", err
	}
	var attempts []reportRow
	var matched [][]reportRow
	pending := 0
	excluded := 0
	for _, block := range plan.Blocks {
		if !pathExists(Slot(root, block, PhaseStart)) {
			pending += 1 + len(block.Order)
			continue
		}
		first, err := loadRow(root, block, PhaseStart)
		if err != nil {
			return "", err
		}
		attempts = append(attempts, first)
		if first.result == nil || first.result.Get("finished") != true {
			excluded++
			continue
		}
		var group []reportRow
		for _, cond := range Conditions {
			phase := Phase(cond)
			if pathExists(Slot(root, block, phase)) {
				r, err := loadRow(root, block, phase)
				if err != nil {
					return "", err
				}
				group = append(group, r)
			}
		}
		attempts = append(attempts, group...)
		pending += len(Conditions) - len(group)
		if len(group) == len(Conditions) {
			matched = append(matched, group)
		}
	}
	missing := 0
	interruptedCount := 0
	for _, r := range attempts {
		if r.phase == PhaseStart && r.result != nil && r.result.Get("finished") == true && r.result.String("brief") == "" {
			missing++
		}
		if r.result == nil {
			interruptedCount++
		}
	}
	title := "# Continuation benchmark"
	if plan.Fake {
		title = "# Fake rehearsal only — no agent results"
	}
	lines := []string{
		title,
		"",
		"Small synthetic handoffs. No inference about real-world prevalence or same-session compaction.",
		"",
		fmt.Sprintf("Models: Claude %s, Codex %s (low effort).", plan.ClaudeModel, plan.CodexModel),
		"",
		fmt.Sprintf("%d/%d slots reserved, %d pending, %d interrupted. %d unfinished starts excluded (%d takeovers skipped). %d finished starts with missing or unreadable briefs.",
			len(attempts), plan.Slots, pending, interruptedCount, excluded, excluded*3, missing),
		"",
		fmt.Sprintf("## Checks passed in %d matched blocks", len(matched)),
		"",
		"Unfinished takeovers score zero. A block needs all three reservations to enter the comparison.",
		"",
		"| Group | repo | history | brief |",
		"|---|---|---|---|",
	}
	var scored []reportRow
	for _, g := range matched {
		scored = append(scored, g...)
	}
	scores := func(label string, rows []reportRow, index int) {
		cells := make([]string, len(Conditions))
		for ci, cond := range Conditions {
			phase := Phase(cond)
			total := 0
			passed := 0
			selected := 0
			for _, r := range rows {
				if r.phase != phase {
					continue
				}
				selected++
				if index < 0 {
					for _, ok := range r.passed {
						total++
						if ok {
							passed++
						}
					}
				} else {
					total++
					if index < len(r.passed) && r.passed[index] {
						passed++
					}
				}
			}
			if selected == 0 {
				cells[ci] = "—"
			} else {
				cells[ci] = fmt.Sprintf("%d/%d", passed, total)
			}
		}
		lines = append(lines, fmt.Sprintf("| %s | %s |", label, strings.Join(cells, " | ")))
	}
	scores("All", scored, -1)

	seenFirst := map[agents.Agent]bool{}
	for _, block := range plan.Blocks {
		if seenFirst[block.First] {
			continue
		}
		seenFirst[block.First] = true
		var rows []reportRow
		for _, r := range scored {
			if r.block.First == block.First {
				rows = append(rows, r)
			}
		}
		scores(string(block.First)+" → "+string(block.Second), rows, -1)
	}

	var taskOrder []Scenario
	taskLabels := map[Scenario][]string{}
	for _, block := range plan.Blocks {
		if _, ok := taskLabels[block.Task]; !ok {
			taskOrder = append(taskOrder, block.Task)
		}
		taskLabels[block.Task] = block.Labels
	}
	for _, task := range taskOrder {
		var rows []reportRow
		for _, r := range scored {
			if r.block.Task == task {
				rows = append(rows, r)
			}
		}
		scores(string(task), rows, -1)
		for i, label := range taskLabels[task] {
			scores(string(task)+" / "+label, rows, i)
		}
	}

	lines = append(lines, "", "| Brief vs | Difference in checks | Wins | Ties | Losses |", "|---|---|---|---|---|")
	countFor := func(group []reportRow, cond Condition) int {
		phase := Phase(cond)
		for _, r := range group {
			if r.phase == phase {
				return r.count
			}
		}
		return 0
	}
	for _, baseline := range []Condition{Repo, HistoryCond} {
		wins, ties, losses, total := 0, 0, 0, 0
		for _, group := range matched {
			change := countFor(group, Brief) - countFor(group, baseline)
			total += change
			if change > 0 {
				wins++
			} else if change == 0 {
				ties++
			} else {
				losses++
			}
		}
		delta := "—"
		if len(matched) > 0 {
			if total > 0 {
				delta = "+" + strconv.Itoa(total)
			} else {
				delta = strconv.Itoa(total)
			}
		}
		lines = append(lines, fmt.Sprintf("| %s | %s | %d | %d | %d |", baseline, delta, wins, ties, losses))
	}

	lines = append(lines, "", "## All attempts, including failures", "",
		"| Phase | Attempts | Unfinished | Seconds | Prompt bytes | Context bytes | Input tokens | Output tokens |",
		"|---|---|---|---|---|---|---|---|")
	phases := []Phase{PhaseStart, Phase(Repo), Phase(HistoryCond), Phase(Brief)}
	fields := []string{"seconds", "promptBytes", "contextBytes", "inputTokens", "outputTokens"}
	for _, phase := range phases {
		var rows []reportRow
		unfinished := 0
		for _, r := range attempts {
			if r.phase != phase {
				continue
			}
			rows = append(rows, r)
			if r.result == nil || r.result.Get("finished") != true {
				unfinished++
			}
		}
		means := make([]string, len(fields))
		for i, field := range fields {
			means[i] = mean(rows, field)
		}
		lines = append(lines, fmt.Sprintf("| %s | %d | %d | %s |", phase, len(rows), unfinished, strings.Join(means, " | ")))
	}
	lines = append(lines, "",
		"Means show the number observed in parentheses. Missing measurements are omitted individually.",
		"Input includes reported cache usage. Bytes measure supplied UTF-8 text, excluding file reads.",
		"The shared start is charged once. These comparisons measure takeover cost only.",
		"")
	return strings.Join(lines, "\n"), nil
}

func Report(root string) (string, error) {
	markdown, err := Summary(root)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(root, "summary.md"), []byte(markdown), 0o644); err != nil {
		return "", err
	}
	return markdown, nil
}
