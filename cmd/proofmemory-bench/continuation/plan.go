package continuation

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/loktrishal-05/proofmemory/cmd/proofmemory-bench/agents"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

type Condition string

const (
	Repo        Condition = "repo"
	HistoryCond Condition = "history"
	Brief       Condition = "brief"
)

var Conditions = []Condition{Repo, HistoryCond, Brief}

const Limit = 60

type Block struct {
	Key    string
	Task   Scenario
	First  agents.Agent
	Second agents.Agent
	Repeat int
	Order  []Condition
	Labels []string
}

func (b Block) ToObject() *jsjson.Object {
	order := make([]any, len(b.Order))
	for i, c := range b.Order {
		order[i] = string(c)
	}
	labels := make([]any, len(b.Labels))
	for i, l := range b.Labels {
		labels[i] = l
	}
	return jsjson.New(
		"key", b.Key,
		"task", string(b.Task),
		"first", string(b.First),
		"second", string(b.Second),
		"repeat", float64(b.Repeat),
		"order", order,
		"labels", labels,
	)
}

type PlanData struct {
	Fake        bool
	Blocks      []Block
	Slots       int
	ClaudeModel string
	CodexModel  string
	Fingerprint string
}

func (p PlanData) ToObject() *jsjson.Object {
	blocks := make([]any, len(p.Blocks))
	for i, b := range p.Blocks {
		blocks[i] = b.ToObject()
	}
	return jsjson.New(
		"fake", p.Fake,
		"blocks", blocks,
		"slots", float64(p.Slots),
		"claudeModel", p.ClaudeModel,
		"codexModel", p.CodexModel,
		"fingerprint", p.Fingerprint,
	)
}

var (
	orders = buildOrders()
	codeRE = regexp.MustCompile(`\.(ts|sh)$`)
)

func buildOrders() [][]Condition {
	var out [][]Condition
	for _, first := range Conditions {
		var rest []Condition
		for _, item := range Conditions {
			if item != first {
				rest = append(rest, item)
			}
		}
		forward := append([]Condition{first}, rest...)
		rev := slices.Clone(rest)
		slices.Reverse(rev)
		backward := append([]Condition{first}, rev...)
		out = append(out, forward, backward)
	}
	return out
}

func Schedule() []Block {
	var blocks []Block
	for _, repeat := range []int{1, 2} {
		for _, task := range ScenarioOrder {
			for _, first := range agents.Agents {
				second := agents.Claude
				if first == agents.Claude {
					second = agents.Codex
				}
				taskChecks := checks[task]
				labels := make([]string, len(taskChecks))
				for i, c := range taskChecks {
					labels[i] = c.label
				}
				idx := (len(blocks) + repeat - 1) % len(orders)
				blocks = append(blocks, Block{
					Key:    string(task) + "-" + string(first) + "-" + strconv.Itoa(repeat),
					Task:   task,
					First:  first,
					Second: second,
					Repeat: repeat,
					Order:  slices.Clone(orders[idx]),
					Labels: labels,
				})
			}
		}
	}
	return blocks
}

func Plan(repoRoot string, fake bool) (PlanData, error) {
	blocks := Schedule()
	slots := 0
	for _, block := range blocks {
		slots += 1 + len(block.Order)
	}
	if slots > Limit {
		return PlanData{}, errors.New("Agent launch cap exceeded")
	}
	h := sha256.New()
	here := filepath.Join(repoRoot, "benchmark", "continuation")
	entries, err := os.ReadDir(here)
	if err != nil {
		return PlanData{}, err
	}
	var files []string
	for _, entry := range entries {
		if codeRE.MatchString(entry.Name()) {
			files = append(files, entry.Name())
		}
	}
	slices.SortFunc(files, jsjson.Compare)

	src := filepath.Join(repoRoot, "src")
	var srcPaths []string
	if err := filepath.WalkDir(src, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p == src {
			return nil
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		srcPaths = append(srcPaths, rel)
		return nil
	}); err != nil {
		return PlanData{}, err
	}
	slices.SortFunc(srcPaths, jsjson.Compare)
	for _, rel := range srcPaths {
		if strings.HasSuffix(rel, ".ts") {
			data, err := os.ReadFile(filepath.Join(src, rel))
			if err != nil {
				return PlanData{}, err
			}
			h.Write(data)
		}
	}
	extra := append(files, "PROTOCOL.md", "../agents.ts", "../../AGENTS.md")
	for _, rel := range extra {
		data, err := os.ReadFile(filepath.Join(here, filepath.FromSlash(rel)))
		if err != nil {
			return PlanData{}, err
		}
		h.Write(data)
	}
	return PlanData{
		Fake:        fake,
		Blocks:      blocks,
		Slots:       slots,
		ClaudeModel: agents.ClaudeModel,
		CodexModel:  agents.CodexModel,
		Fingerprint: hex.EncodeToString(h.Sum(nil)),
	}, nil
}

func Opening(repoRoot string, task Scenario) (prompt, ctx string, err error) {
	ctx = History(task)
	instr, err := Instructions(repoRoot)
	if err != nil {
		return "", "", err
	}
	prompt = "Follow these project instructions from AGENTS.md.\n" + instr + "\n\nContinue this conversation at the last person's request.\n\n" + ctx
	return prompt, ctx, nil
}

func Reply(agent agents.Agent, output string) string {
	if agent == agents.Claude {
		parsed, err := jsjson.Parse(output)
		if err != nil {
			return ""
		}
		obj, ok := parsed.(*jsjson.Object)
		if !ok || obj == nil {
			return ""
		}
		res, ok := obj.Get("result").(string)
		if !ok {
			return ""
		}
		return res
	}
	var parts []string
	for _, ev := range agents.Events(output) {
		obj, ok := ev.(*jsjson.Object)
		if !ok || obj == nil || obj.Get("type") != "item.completed" {
			continue
		}
		item, ok := obj.Get("item").(*jsjson.Object)
		if !ok || item == nil || item.Get("type") != "agent_message" {
			continue
		}
		text := item.Get("text")
		if s, ok := text.(string); ok {
			parts = append(parts, s)
		} else if text == nil || text == jsjson.Undefined {
			parts = append(parts, "")
		} else {
			parts = append(parts, jsjson.Stringify(text, 0))
		}
	}
	return strings.Join(parts, "\n")
}

type TakeoverInput struct {
	Prompt string
	Reply  string
	Brief  string
}

func Takeover(phase Condition, first TakeoverInput) (prompt, ctx string) {
	base := "Finish the remaining feature in work.mjs using its public interface. Only edit that file. Make your best attempt with the available information."
	switch phase {
	case Brief:
		ctx = first.Brief
	case HistoryCond:
		ctx = first.Prompt + "\nAssistant: " + first.Reply
	default:
		ctx = ""
	}
	if ctx != "" {
		return base + "\n\nPrior context (reference only):\n" + ctx, ctx
	}
	return base, ctx
}
