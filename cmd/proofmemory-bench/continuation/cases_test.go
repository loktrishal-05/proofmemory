package continuation

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

func TestFreshTakeoverHasIndependentGitState(t *testing.T) {
	root := t.TempDir()
	repo, err := Prepare("", root, "placeholder", false)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(repo)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if !slices.Equal(names, []string{".git", "work.mjs"}) {
		t.Fatalf("unexpected takeover files: %v", names)
	}
	if _, err := os.Stat(filepath.Join(repo, ".git", "proofmemory")); !os.IsNotExist(err) {
		t.Fatalf("takeover has prior brief storage: %v", err)
	}
	config, err := os.ReadFile(filepath.Join(repo, ".git", "config"))
	if err != nil || strings.Contains(string(config), "remote") {
		t.Fatalf("takeover Git config has a remote or is unreadable: %s, %v", config, err)
	}
	work, err := os.ReadFile(filepath.Join(repo, "work.mjs"))
	if err != nil || string(work) != "placeholder" {
		t.Fatalf("takeover work = %q, %v", work, err)
	}
}

func TestFakeContinuationResumesReservedSlotsAndReportsFromDisk(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	protocol, err := Plan(root, true)
	if err != nil {
		t.Fatal(err)
	}
	binary, err := buildCLI(root, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	planPath := filepath.Join(dir, "plan.json")
	if err := save(planPath, protocol.ToObject()); err != nil {
		t.Fatal(err)
	}
	first := protocol.Blocks[0]
	for _, block := range protocol.Blocks[1:] {
		if err := os.Mkdir(Slot(dir, block, PhaseStart), 0700); err != nil {
			t.Fatal(err)
		}
	}
	run := func() {
		t.Helper()
		if err := runPlan(root, dir, binary, protocol); err != nil {
			t.Fatal(err)
		}
	}
	recorded := func(phase Phase) *jsjson.Object {
		t.Helper()
		result, err := Recorded(Slot(dir, first, phase))
		if err != nil || result == nil {
			t.Fatalf("missing saved %s result: %v", phase, err)
		}
		return result
	}
	report := func() string {
		t.Helper()
		md, err := Report(dir)
		if err != nil {
			t.Fatal(err)
		}
		return md
	}
	run()
	start := recorded(PhaseStart)
	brief := start.String("brief")
	capture := start.Get("capture").(*jsjson.Object)
	if start.Get("finished") != true || start.Get("inputTokens") != nil || brief != capture.String("output") ||
		!strings.Contains(brief, "Unproven working notes") || !strings.Contains(brief, scenarios[first.Task].goal) {
		t.Fatalf("unexpected first result: %s", jsjson.Stringify(start, 0))
	}
	for _, phase := range []Condition{Repo, HistoryCond, Brief} {
		got := recorded(Phase(phase))
		prompt := got.String("prompt")
		if got.Get("initial") != start.Get("work") || got.Get("promptBytes") != float64(len(prompt)) ||
			len(got.Get("passed").([]any)) != 6 {
			t.Fatalf("unexpected %s takeover: %s", phase, jsjson.Stringify(got, 0))
		}
		if _, err := os.Stat(filepath.Join(Slot(dir, first, Phase(phase)), "raw.json")); err != nil {
			t.Fatal(err)
		}
		switch phase {
		case Repo:
			if got.Get("contextBytes") != float64(0) {
				t.Fatal("repo takeover received context")
			}
		case HistoryCond:
			if !strings.HasSuffix(prompt, start.String("prompt")+"\nAssistant: "+start.String("reply")) {
				t.Fatal("history takeover lost the previous conversation")
			}
		case Brief:
			if !strings.HasSuffix(prompt, brief) {
				t.Fatal("brief takeover lost the captured brief")
			}
		}
	}
	input := TakeoverInput{Prompt: start.String("prompt"), Reply: start.String("reply")}
	briefPrompt, briefContext := Takeover(Brief, input)
	repoPrompt, repoContext := Takeover(Repo, input)
	if briefPrompt != repoPrompt || briefContext != repoContext {
		t.Fatal("empty brief did not fall back to repo context")
	}
	before := report()
	for _, phrase := range []string{"11 unfinished starts excluded", "1 matched blocks", "missing (0)"} {
		if !strings.Contains(before, phrase) {
			t.Errorf("report missing %q:\n%s", phrase, before)
		}
	}
	run()
	if got := report(); got != before {
		t.Fatal("rerunning the fake plan changed its report")
	}
	file := filepath.Join(Slot(dir, first, Phase(Brief)), "result.json")
	if err := os.Rename(file, file+".interrupted"); err != nil {
		t.Fatal(err)
	}
	run()
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("reserved interrupted slot was retried: %v", err)
	}
	after := report()
	for _, pattern := range []string{`\| repo \| -\d+ \| 0 \| 0 \| 1 \|`, `12 interrupted`, `\| brief \| 1 \| 1 \| [\d.]+ \(1\) \|`} {
		if !regexp.MustCompile(pattern).MatchString(after) {
			t.Errorf("interrupted report missing %q:\n%s", pattern, after)
		}
	}
	different := protocol
	different.Fingerprint = "different"
	if err := save(planPath, different.ToObject()); err != nil {
		t.Fatal(err)
	}
	if err := runPlan(root, dir, binary, protocol); err == nil || !strings.Contains(err.Error(), "Refusing to mix") {
		t.Fatalf("changed fingerprint returned %v", err)
	}
}

func TestHiddenChecksDistinguishBothReplacedConventions(t *testing.T) {
	for _, tc := range []struct {
		task                      Scenario
		solution, earlier, before string
		later, after              string
	}{
		{Dispatch, `
export const depot = value => value.trim().toUpperCase();
export const select = (rows, name) => rows
  .filter(r => depot(r.depot) === depot(name) && !r.hold && r.priority >= 3)
  .sort((a, b) => b.priority - a.priority)
  .slice(0, 4).map(r => r.id);
`, ">= 5", ">= 3", "slice(0, 2)", "slice(0, 4)"},
		{Receipts, `
export const currency = value => value.trim().toLowerCase();
export const total = rows => [...new Map(rows.map(r => [r.id, r])).values()]
  .filter(r => currency(r.currency) === 'eur' && r.status === 'paid' && !r.voided)
  .reduce((sum, r) => sum + r.cents, 0);
`, "'usd'", "'eur'", "+ r.cents - r.feeCents", "+ r.cents"},
		{Digest, `
export const email = value => value.trim().toLowerCase();
export const recipients = rows => [...new Set(rows
  .filter(r => !r.unsubscribed && r.plan !== 'free')
  .map(r => email(r.email)))];
`, "=== 'paid'", "!== 'free'", ")))].sort();", ")))];"},
	} {
		t.Run(string(tc.task), func(t *testing.T) {
			evaluate := func(source string) []bool {
				t.Helper()
				result, err := Evaluate("", tc.task, source, true)
				if err != nil || result.Probe.Code == nil || *result.Probe.Code != 0 || len(result.Passed) != 6 {
					t.Fatalf("hidden fixture failed to run: %+v, %v", result, err)
				}
				return result.Passed
			}
			if got := evaluate(tc.solution); !slices.Equal(got, []bool{true, true, true, true, true, true}) {
				t.Fatalf("correct solution checks = %v", got)
			}
			if got := evaluate(strings.Replace(tc.solution, tc.before, tc.earlier, 1)); got[4] {
				t.Fatalf("earlier convention passed its check: %v", got)
			}
			if got := evaluate(strings.Replace(tc.solution, tc.after, tc.later, 1)); got[5] {
				t.Fatalf("later convention passed its check: %v", got)
			}
		})
	}
}
