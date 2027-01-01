package continuation

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/loktrishal-05/proofmemory/cmd/proofmemory-bench/agents"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

type Phase string

const PhaseStart Phase = "start"

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func ReadObject(file string) (*jsjson.Object, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	parsed, err := jsjson.Parse(jsjson.DecodeBytes(data))
	if err != nil {
		return nil, err
	}
	obj, ok := parsed.(*jsjson.Object)
	if !ok || obj == nil {
		return nil, errors.New("Expected JSON object in " + file)
	}
	return obj, nil
}

func save(file string, value *jsjson.Object) error {
	tmp := file + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, writeErr := f.WriteString(jsjson.Stringify(value, 2) + "\n")
	var syncErr error
	if writeErr == nil {
		syncErr = f.Sync()
	}
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	if syncErr != nil {
		return syncErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp, file)
}

func Slot(root string, block Block, phase Phase) string {
	return filepath.Join(root, block.Key+"-"+string(phase))
}

func Recorded(slotPath string) (*jsjson.Object, error) {
	file := filepath.Join(slotPath, "result.json")
	if !pathExists(file) {
		return nil, nil
	}
	return ReadObject(file)
}

func failed(block Block, phase Phase, raw agents.ProcessResult) bool {
	if raw.Code == nil || *raw.Code != 0 || raw.TimedOut {
		return true
	}
	agent := block.Second
	if phase == PhaseStart {
		agent = block.First
	}
	if agent == agents.Codex {
		for _, ev := range agents.Events(raw.Output) {
			if obj, ok := ev.(*jsjson.Object); ok && obj != nil && obj.Get("type") == "turn.failed" {
				return true
			}
		}
		return false
	}
	parsed, err := jsjson.Parse(raw.Output)
	if err != nil {
		return true
	}
	obj, ok := parsed.(*jsjson.Object)
	if !ok || obj == nil {
		return true
	}
	return obj.Get("is_error") == true
}

func runSlot(repoRoot, root, binary string, block Block, phase Phase, first *jsjson.Object, fake bool) (*jsjson.Object, error) {
	slotPath := Slot(root, block, phase)
	if pathExists(slotPath) {
		return Recorded(slotPath)
	}
	agent := block.Second
	if phase == PhaseStart {
		agent = block.First
	}
	var prompt, ctx string
	var err error
	if phase == PhaseStart {
		prompt, ctx, err = Opening(repoRoot, block.Task)
		if err != nil {
			return nil, err
		}
	} else {
		prompt, ctx = Takeover(Condition(phase), TakeoverInput{
			Prompt: first.String("prompt"),
			Reply:  first.String("reply"),
			Brief:  first.String("brief"),
		})
	}
	initial := Starter(block.Task)
	if first != nil {
		if w, ok := first.Get("work").(string); ok {
			initial = w
		}
	}
	promptBytes := float64(len(jsjson.UTF8(prompt)))
	contextBytes := float64(len(jsjson.UTF8(ctx)))
	request := jsjson.New(
		"prompt", prompt,
		"initial", initial,
		"promptBytes", promptBytes,
		"contextBytes", contextBytes,
	)

	var result *jsjson.Object
	err = Disposable(func(dir string) error {
		repo, prepErr := Prepare(binary, dir, initial, phase == PhaseStart)
		if prepErr != nil {
			return prepErr
		}
		// An exclusive directory is a permanent debit, including on crash before stdout.
		entries, readErr := os.ReadDir(root)
		if readErr != nil {
			return readErr
		}
		dirs := 0
		for _, entry := range entries {
			if entry.IsDir() {
				dirs++
			}
		}
		if dirs >= Limit {
			return errors.New("Agent launch cap reached")
		}
		if mkErr := os.Mkdir(slotPath, 0o755); mkErr != nil {
			return mkErr
		}
		if saveErr := save(filepath.Join(slotPath, "request.json"), request); saveErr != nil {
			return saveErr
		}
		var raw agents.ProcessResult
		if fake {
			raw, prepErr = FakeAgent(repo, block.Task, agent, prompt, phase == PhaseStart)
			if prepErr != nil {
				return prepErr
			}
		} else {
			raw = Launch(repoRoot, dir, agent, prompt)
		}
		if saveErr := save(filepath.Join(slotPath, "raw.json"), raw.ToObject()); saveErr != nil {
			return saveErr
		}
		workPtr := Target(dir)
		var workVal any
		if workPtr != nil {
			workVal = *workPtr
		}
		inTok, outTok := agents.Usage(agent, raw.Output)
		var inVal, outVal any
		if inTok != nil {
			inVal = float64(*inTok)
		}
		if outTok != nil {
			outVal = float64(*outTok)
		}
		finished := !failed(block, phase, raw) && workPtr != nil && (phase != PhaseStart || *workPtr != initial)
		var codeVal any
		if raw.Code != nil {
			codeVal = *raw.Code
		}
		result = jsjson.New(
			"prompt", prompt,
			"initial", initial,
			"promptBytes", promptBytes,
			"contextBytes", contextBytes,
			"code", codeVal,
			"output", raw.Output,
			"stderr", raw.Stderr,
			"timedOut", raw.TimedOut,
			"seconds", raw.Seconds,
			"work", workVal,
			"inputTokens", inVal,
			"outputTokens", outVal,
			"finished", finished,
			"brief", "",
			"reply", Reply(agent, raw.Output),
		)
		if phase == PhaseStart {
			capRes, capErr := Capture(repoRoot, dir, fake)
			if capErr != nil {
				return capErr
			}
			result.Set("capture", capRes.ToObject())
			if capRes.Code != nil && *capRes.Code == 0 {
				result.Set("brief", capRes.Output)
			}
		} else if finished {
			evalRes, evalErr := Evaluate(repoRoot, block.Task, *workPtr, fake)
			if evalErr != nil {
				return evalErr
			}
			passed := make([]any, len(evalRes.Passed))
			for i, p := range evalRes.Passed {
				passed[i] = p
			}
			result.Set("probe", evalRes.Probe.ToObject())
			result.Set("passed", passed)
		}
		return save(filepath.Join(slotPath, "result.json"), result)
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func Run(repoRoot, root string, fake bool) error {
	if !fake {
		if err := checkIsolationHost(repoRoot); err != nil {
			return err
		}
		unlock, err := acquireLock()
		if err != nil {
			return err
		}
		defer unlock()
	}
	protocol, err := Plan(repoRoot, fake)
	if err != nil {
		return err
	}
	return Disposable(func(dir string) error {
		binary, err := buildCLI(repoRoot, dir)
		if err != nil {
			return err
		}
		if !fake {
			if err := preflight(repoRoot, binary); err != nil {
				return err
			}
		}
		return runPlan(repoRoot, root, binary, protocol)
	})
}

func runPlan(repoRoot, root, binary string, protocol PlanData) error {
	protocolObj := protocol.ToObject()
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	file := filepath.Join(root, "plan.json")
	if pathExists(file) {
		saved, err := ReadObject(file)
		if err != nil {
			return err
		}
		if jsjson.Stringify(saved, 0) != jsjson.Stringify(protocolObj, 0) {
			return errors.New("Saved protocol differs. Refusing to mix experiments.")
		}
	} else {
		entries, err := os.ReadDir(root)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.Name() != "plan.json.tmp" {
				return errors.New("Missing plan for existing results")
			}
		}
		if err := save(file, protocolObj); err != nil {
			return err
		}
	}
	for _, block := range protocol.Blocks {
		first, err := runSlot(repoRoot, root, binary, block, PhaseStart, nil, protocol.Fake)
		if err != nil {
			return err
		}
		if first == nil || first.Get("finished") != true {
			continue
		}
		for _, cond := range block.Order {
			if _, err := runSlot(repoRoot, root, binary, block, Phase(cond), first, protocol.Fake); err != nil {
				return err
			}
		}
	}
	return nil
}
