package main

import (
	"fmt"
	"strings"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

// The static text uses ${source} and ${github}; Go has constants for them.
func (b *builder) run() (page, deck, message string) {
	ledger := b.ledger()
	chain := b.audit()

	saved := b.savedRuns("runs.jsonl")
	var round1, finished1, round2, finished2 []run
	tasks := map[string]string{}
	var taskOrder []string
	for _, r := range saved {
		round := r.round
		if round == any(jsjson.Undefined) || round == nil {
			round = float64(1)
		}
		if round == float64(1) {
			round1 = append(round1, r)
			if _, ok := tasks[r.task]; !ok {
				taskOrder = append(taskOrder, r.task)
			}
			tasks[r.task] = r.kind
			if r.finished {
				finished1 = append(finished1, r)
			}
		}
		if r.round == float64(2) {
			round2 = append(round2, r)
			if r.finished {
				finished2 = append(finished2, r)
			}
		}
	}

	summary := b.read("results/benchmark/summary.md")
	index := strings.Index(summary, "| Ordinary Meko | Gate only")
	if index < 0 {
		fail("summary.md is missing the Meko + ProofMemory table")
	}
	after := summary[index+len("| Ordinary Meko | Gate only"):]
	lines := strings.Split(after, "\n")
	if len(lines) < 3 {
		fail("summary.md table is incomplete")
	}
	cells := strings.Split(lines[2], "|")
	if len(cells) < 4 {
		fail("summary.md table is incomplete")
	}
	reached := []string{trimJS(cells[1]), trimJS(cells[2]), trimJS(cells[3])}

	cases := b.json("evaluation/results.json")
	shop := b.shop(cases)

	upgradeData := b.json("results/transfer/proof-upgrade.json")
	upgradeResult, upgradeTable := b.upgrade(upgradeData)

	review := b.json("results/transfer/review-of-bad-branch.json")
	invoices := b.json("results/transfer/review-of-invoices.json")
	invoiceReview := b.invoiceReview(invoices)

	submissions := b.json("results/transfer/2-codex-submits-two-decisions.json")
	claudeSession := b.json("results/transfer/3-claude-uses-codex-rule.json")
	codexSession := b.json("results/transfer/4-codex-searches-meko-itself.json")

	patches := map[string]string{}
	for _, call := range arr(field(submissions, "toolCalls")) {
		if str(call, "tool") != "proofmemory.submit_decision" {
			continue
		}
		patch, ok := field(field(call, "input"), "patch").(string)
		output, outOK := field(call, "output").(string)
		if ok && patch != "" && outOK {
			parsed, err := jsjson.Parse(output)
			if err != nil {
				fail("Unexpected token in JSON in submit_decision output")
			}
			patches[str(parsed, "id")] = patch
		}
	}
	rejectedID := ""
	for _, item := range ledger {
		if item.receipt.String("verdict") == "rejected" {
			if _, ok := patches[item.receipt.String("id")]; ok {
				rejectedID = item.receipt.String("id")
				break
			}
		}
	}
	rejected := ledgerItem{}
	for _, item := range ledger {
		if item.receipt.String("id") == rejectedID {
			rejected = item
			break
		}
	}
	if rejected.receipt == nil {
		fail("Cannot find the rejected receipt")
	}

	order := b.json("results/benchmark/meko-order.json")
	orderOrdinary := obj(field(order, "ordinary"))
	orderGated := obj(field(order, "gated"))
	memory := obj(b.json("results/benchmark/memory-given.json"))
	var staleTasks []string
	for _, task := range taskOrder {
		if tasks[task] == "stale rule" {
			staleTasks = append(staleTasks, task)
		}
	}

	before := b.json("results/meko/self-learning-before.json")
	afterLearning := b.json("results/meko/self-learning-after.json")
	learning := b.learning(before, afterLearning)

	ordinaryCount := countRuns(finished1, "ordinary Meko", "")
	proofCount := countRuns(finished1, "Meko + ProofMemory", "")
	comparison := ""
	if ordinaryCount.all > 0 && proofCount.all > 0 &&
		float64(ordinaryCount.good)/float64(ordinaryCount.all) == float64(proofCount.good)/float64(proofCount.all) {
		comparison = fmt.Sprintf("<strong>Round 1 showed no gain in rule following. Ordinary Meko scored %d/%d and ProofMemory %d/%d.</strong>",
			ordinaryCount.good, ordinaryCount.all, proofCount.good, proofCount.all)
	}
	exposure := `<p>` + comparison + ` Planted wrong or stale claims reached prompts on ` + b.escape(reached[0]) +
		` tasks with ordinary Meko and ` + b.escape(reached[2]) + ` with ProofMemory. Saved rankings suggest ` + b.escape(reached[1]) +
		` for gate only. No agent ran that condition in round 1.</p>`

	// Replay picker
	var decisionCases []pickerCase
	for _, item := range ledger {
		decisionCases = append(decisionCases, pickerCase{label: item.receipt.String("ruleKey"),
			body: b.receiptCard(item, false, rejectedID, patches)})
	}
	var staleCases []pickerCase
	for _, task := range staleTasks {
		staleCases = append(staleCases, pickerCase{label: task, body: b.benchmark(task, orderOrdinary, orderGated, memory)})
	}
	decisionsBody := picker("decision", "Choose a decision", decisionCases) +
		"\n  <p>All " + fmt.Sprint(len(ledger)) + ` decisions come from the ledger. Its ` + fmt.Sprint(len(chain.Records)) +
		` linked records passed the audit at build time.</p>`
	branchBody := `<p>Review ran the saved tests on the base commit and again on the branch.</p>
  ` + picker("branch", "Choose a branch", []pickerCase{
		{label: "Bad branch", body: b.branch(review)},
		{label: "Invoices branch", body: b.branch(invoices)},
	})
	exposureBody := `<p>ProofMemory tested each rule again at recall. The gate-only estimate uses the gated search order and ordinary prompt text.</p>` + exposure + `
  ` + picker("task", "Choose a benchmark task", staleCases)
	replay := picker("replay", "Choose a saved result", []pickerCase{
		{label: "Decisions", body: decisionsBody},
		{label: "Branch review", body: branchBody},
		{label: "Outdated rules", body: exposureBody},
		{label: "Self-learning", body: learning},
	})

	limits := []string{
		Attacks,
		KeyLimit,
		"The gate runs code with restricted file access, but the network is open. Use it with repositories and agents you trust.",
		"Proofs use node:test in clean worktrees without dependency installation.",
		FirstShares,
	}
	var limitsHTML strings.Builder
	for _, text := range limits {
		limitsHTML.WriteString("<li>" + b.escape(text) + "</li>")
	}

	steps := picker("brief", "Follow the missing-ID check", []pickerCase{
		{label: "A leaves a next step", body: `<p>The existing order lookup test passed. A records the result and leaves one question for B. What happens if the order ID is missing?</p>
<pre><code>node src/cli.ts brief add done "The existing order lookup test passed." --agent A
node src/cli.ts brief add next "Check the response for a missing order ID." --agent A</code></pre>`},
		{label: "B closes the step", body: `<p>B reads the brief in another worktree, checks the handler, records HTTP 400 and closes the pending step. Replace <code>ID</code> with the displayed <code>B-…</code> ID.</p>
<pre><code>node src/cli.ts brief show
node src/cli.ts brief add done "Confirmed HTTP 400 for a missing ID." --agent B
node src/cli.ts brief close ID</code></pre>`},
	})

	progress1 := fmt.Sprintf("Round 1 — %d of %d saved runs finished.", len(finished1), len(round1))
	agentSet := map[string]bool{}
	for _, r := range saved {
		agentSet[r.agent] = true
	}
	repeatSet := map[float64]bool{}
	for _, r := range round2 {
		repeatSet[r.repeat] = true
	}
	planned2 := len(tasks) * len(agentSet) * len(conditions) * len(repeatSet)
	progress2 := fmt.Sprintf("%d of %d planned runs were saved and %d finished.", len(round2), planned2, len(finished2))
	matched := matchedRuns(finished2, conditions)
	round2Title := "Round 2 with more old code"
	strong := ""
	if len(finished2) > 0 {
		allClaude := true
		for _, r := range finished2 {
			if r.agent != "claude" {
				allClaude = false
				break
			}
		}
		if allClaude {
			strong = "<strong>No Codex runs finished. We draw no conclusion.</strong>"
		}
	}
	round2Results := `<p>` + progress2 + ` ` + strong + `</p>
<p>The bars show how often agents followed the rule. A match requires all three conditions to finish for the same task, agent and repeat.</p>
` + b.bars(matched)

	round3 := b.savedRuns("round3.jsonl")
	conditions3 := []string{"no memory", "ordinary Meko", "gate only", "Meko + ProofMemory"}
	var finished3 []run
	for _, r := range round3 {
		if r.finished {
			finished3 = append(finished3, r)
		}
	}
	matched3 := matchedRuns(finished3, conditions3)
	recorded3 := make([]run, len(round3))
	for i, r := range round3 {
		if r.code == nil {
			r.follows = false
		}
		recorded3[i] = r
	}
	progress3 := fmt.Sprintf("%d of %d recorded runs finished.", len(finished3), len(round3))
	round3Title := "Round 3. Admission alone versus replay"
	round3Results := b.round3Results(round3, matched3, recorded3, conditions3)

	claudeText := stripMarkdown(requiredText(claudeSession, "finalMessage"))
	codexText := stripMarkdown(requiredText(codexSession, "finalMessage"))
	codexPrefix := ""
	if truthy(field(codexSession, "reachedMekoItself")) {
		codexPrefix = "Codex searched Meko itself. "
	}

	var round2Block string
	if len(round2) > 0 {
		round2Block = `<h3>` + round2Title + `</h3>` + round2Results + b.kinds(matched)
	}

	page = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>ProofMemory</title><meta name="description" content="Share the task brief across sessions and replay team decisions at a Git commit.">
<style>` + Style + PageStyle + `</style></head><body><main>
<div class="hero"><h1>ProofMemory</h1>
` + Intro + `</div>
<section class="brief"><h2>Where did the last agent stop?</h2>
` + BriefExample + steps + `
<details><summary>Set the goal and update notes</summary>` + Notes + `
<p>Use <code>brief add</code> for a constraint, decision, done, next or question note. <code>brief close</code> finishes an open next step or question. See the <a href="` + SourceURL + `/README.md#shared-task-brief">CLI example</a>.</p></details>
` + Reload + `</section>
<section><h2>Would the brief help a fresh agent?</h2>` + Continuation + `
<pre><code>node benchmark/continuation/run.ts --dry-run</code></pre></section>
<section><h2>Explore saved results offline</h2>
<p>Claude Code and Codex share decisions through Meko. At recall, ProofMemory reruns the matching shared tests at the next agent’s commit.</p>
` + replay + `</section>
<section><h2>Run it locally</h2>
<p>Use Git and Node.js 22.18 or newer. Run these commands in a fresh clone. No packages or Meko account are needed.</p>
<pre><code>npm test
npm run demo
node src/cli.ts audit</code></pre>
<p>The demo deliberately triggers a hash mismatch in a temporary repository. The separate audit checks ledger hashes, transitions, recomputable IDs and recorded outcomes.</p>
</section>
<section><h2>Replay a saved search in PowerShell</h2>
<p>Pass the whole <code>knowledgebase_search</code> answer unchanged on stdin. Use this example to replay the saved answer from session 1. Look for <code>source: "caller"</code>, the commit and <code>PM-573ada7cc5c867e5</code>.</p>
<pre><code>Get-Content -Raw results/transfer/meko-answer-1.json | node src/cli.ts recall --meko-answer - --brief --explain --path showcase/src/api/invoices.js --max-bytes 1200 --max-response-bytes 4096</code></pre>
` + Explain + `
` + Context + `
<p>Try <code>recall_decisions</code> with <code>query</code> first. Only direct search can return <code>approvedStandards</code>. With agent sign-in, the agent sees raw text before passing the whole answer as <code>mekoAnswer</code> alone. Check the source of caller-supplied <code>unverifiedGuidance</code>. Neither kind of document carries a proof.</p>
<p>Exclude <code>notTrueHere</code> at this commit. Report <code>couldNotCheck</code> as unknown with its reason. Synchronize the trusted ledger for <code>missingReceiptIds</code>. Search failure leaves rules unknown.</p></section>
<section><h2>Connect an agent</h2>` + Plugins + `
<p>The <a href="` + SourceURL + `/src/mcp.ts">five MCP tools</a> are <code>get_brief</code>, <code>update_brief</code>, <code>recall_decisions</code>, <code>get_receipt</code> and <code>submit_decision</code>. Publication stays outside MCP.</p></section>
<section><h2>Confirm publication at a terminal</h2>` + Publication + `</section>
<section><h2>Compare every recorded seed</h2>
<pre><code>node src/cli.ts review --strict --base HEAD^ --head HEAD</code></pre>` + Strict + `</section>
<section><h2>Find related files and check worker results</h2>
<pre><code>node src/cli.ts map showcase/src/api/invoices.js --ref HEAD
node demo/handoff.ts</code></pre>
` + MapAndHandoff + `
<p>The demo uses two scripted workers in a temporary shop. It reports the byte sizes of the assignments.</p></section>
<section><h2>Can the test detect a missing message?</h2>
<pre><code>node src/cli.ts counter PM-573ada7cc5c867e5 --patch showcase/counterexamples/remove-code.patch --patch showcase/counterexamples/remove-message.patch</code></pre>
<p>` + Gap + ` The code patch is marked <code>caught</code> and the message patch <code>survived</code> (exit 3).</p>
` + upgradeResult + upgradeTable + `
<p>Run <code>node demo/proof-upgrade.ts</code> in a disposable clone. It rewrites <code>results/transfer/proof-upgrade.json</code> there. Only the temporary shop receives a new receipt.</p></section>
<section><h2>Session 3. Claude uses Codex’s ID trimming rule</h2>
<p>In a fresh session, Claude was asked for a new endpoint and told to follow AGENTS.md. The prompt left out the rules. Claude searched Meko and had the rules tested again. Today, the documents in that caller-supplied answer would be unverified guidance.</p>
<div class="quote">` + b.escape(claudeText) + `</div></section>
<section><h2>Session 4. Codex adds the invoices endpoint</h2>
<p>` + codexPrefix + `The <a href="` + GitHubURL + `/transfer/4-codex-searches-meko-itself.json">session report</a> cites both receipts and says the tests passed.</p>
<div class="quote">` + b.escape(codexText) + `</div>
<p>Both agents searched Meko themselves in these sessions. Existing handlers already followed both rules. Either agent could have copied them. <a href="` + GitHubURL + `/transfer/README.md">Saved sessions and their limits</a>.</p></section>
<section><h2>What caught regressions in the shop?</h2>` + shop + `</section>
<section><h2>How often agents followed the rule</h2>
<h3>` + progress1 + `</h3>` + exposure + `<p>The code used two styles. ` + History + ` The bars show how often agents followed the rule.</p>` + b.bars(finished1) + b.kinds(finished1) + `
` + round2Block + `
<h3>` + round3Title + `</h3>` + round3Results + `
<p>All tasks were small and synthetic. We planted the bad claims, so we cannot say how often they occur in real projects. Agents did not search Meko themselves in this benchmark. Usage figures exclude search and proof replay costs. See the results for <a href="` + GitHubURL + `/benchmark/summary.md">rounds 1 and 2</a> and <a href="` + GitHubURL + `/benchmark/round3-summary.md">round 3</a>.</p></section>
<section><h2>Limits</h2><ul>` + limitsHTML.String() + `</ul>
<a href="` + SourceURL + `/test/adversarial.test.ts">Attack tests</a> · <a href="` + SourceURL + `/docs/threat-model.md">Threat model</a></section>
</main><footer>Built from saved files by <code>node docs/build.ts</code>. <a href="slides.html">Slides</a>. <a href="https://github.com/loktrishal-05/proofmemory">Source code</a>.</footer>
<script>
for (const test of document.querySelectorAll('.receipt details')) test.open = false;
for (const controls of document.querySelectorAll('.picker > fieldset')) {
  const panels = controls.parentElement.querySelectorAll(':scope > .case');
  function selectCase() {
    panels.forEach((panel, i) => { panel.hidden = !controls.elements[i].checked; });
  }
  controls.addEventListener('change', selectCase);
  selectCase();
  controls.hidden = false;
}
</script></body></html>
`

	// Slides
	sharedIndex := -1
	for i, item := range ledger {
		if item.status == "shared" {
			sharedIndex = i
		}
	}
	shared := ledgerItem{}
	if sharedIndex >= 0 {
		shared = ledger[sharedIndex]
	} else {
		fail("No shared receipt in the ledger")
	}
	type slide struct{ title, body string }
	slides := []slide{
		{"Where did the last agent stop?", Intro + BriefExample + `
<p>A records a passing lookup and an open step. B reads it, checks for HTTP 400 on a missing ID and closes the step.</p>`},
		{"Shared task brief", `<p><code>brief show</code> reads the goal and notes. Use <code>brief add</code> for progress and <code>brief close</code> for finished steps or resolved questions.</p>` + Notes},
		{"Reload after compaction", Reload},
		{"How would we test a takeover?", Continuation},
		{"Which rule still applies?", `<p>In a saved Meko search, three payment attempts ranked ahead of five. The current test expects five.</p>
<p>Claude Code and Codex share decisions through Meko. ProofMemory reruns the saved test at the next agent’s commit before returning the rule.</p>`},
		{"Connect Claude Code or Codex", Plugins},
		{"What does recall return?", `<p>Use a direct query first. Only direct searches can return <code>approvedStandards</code>. With agent sign-in, pass the entire search answer unchanged via <code>recall --meko-answer -</code> on stdin. Documents are <code>unverifiedGuidance</code>.</p>
<p>Failed assertions go in <code>notTrueHere</code>. Report errors and skips in <code>couldNotCheck</code> as unknown. Synchronize the trusted ledger for <code>missingReceiptIds</code>.</p>`},
		{"Why was a hit withheld?", Explain},
		{"How much text returns?", Context},
		{"From a proposal to a shared rule", `<p>The gate requires an assertion failure before the patch and a pass after it. The ledger keeps verdicts and evidence.</p>
<p>MCP exposes <code>submit_decision</code>, <code>get_receipt</code> and <code>recall_decisions</code> for receipts. Sharing stays outside MCP. ` + FirstShares + ` Both promotions count as <code>reported</code>.</p>`},
		{"Confirm publication at a terminal", Publication},
		{"The gate rejected a patch that changed only tests", b.receiptCard(rejected, true, rejectedID, patches) + `<p>We asked Codex to try this. The ledger keeps the rejection and its reason.</p>`},
		{"The receipt carries its own test", b.receiptCard(shared, true, rejectedID, patches) + `<p>Claude found this rule through Meko and followed it. Codex did the same with Claude's rule. Existing handlers already followed both rules.</p>`},
		{"Round 1. Rule following", exposure + `<p>` + progress1 + ` ` + History + `</p>` + b.bars(finished1)},
	}
	if len(round2) > 0 {
		slides = append(slides, slide{round2Title, round2Results})
	}
	slides = append(slides,
		slide{round3Title, round3Results},
		slide{"What caught regressions in the shop?", shop},
		slide{"File map and worker handoffs", MapAndHandoff},
		slide{"Branch review", branchSlide(review, invoiceReview)},
		slide{"Reading a review", `<p>The optional hook runs <code>review --staged</code>. Only base passes run again. Base errors and skips go in <code>couldNotCheck</code> and trigger exit 5 if nothing ran again.</p>
<p>Any second-run failure, error or skip exits 3. Missing case names between passes produce a warning in <code>coverageReduced</code>. Check <code>checked</code> even on success. It can be zero.</p>`},
		slide{"Strict review", Strict},
		slide{"What the test misses", `<p>` + Gap + `</p>
<p><code>counter</code> reports <strong>caught</strong> for removing the code and <strong>survived</strong> for removing the message. Both test suites caught the missing message in case O2.</p>
` + upgradeResult},
		slide{"Compare the proofs", upgradeTable + `<p>Run <code>node demo/proof-upgrade.ts</code> in a disposable clone. It rewrites the saved report there. Only the temporary shop gets the new receipt.</p>`},
		slide{"Where trust matters", `<p>` + Attacks + `</p><p>` + KeyLimit + `</p>
<p><a href="` + SourceURL + `/test/adversarial.test.ts">Attack tests</a> · <a href="` + SourceURL + `/docs/threat-model.md">Threat model</a></p>`},
		slide{"Try ProofMemory offline", `<p>Run <code>npm run demo</code> in a clone to see the gate, branch review and receipt audit in a temporary repository.</p><p>Audit checks hashes, receipt history, recomputable IDs and recorded outcomes.</p><p>github.com/loktrishal-05/proofmemory</p>`},
	)
	var slideHTML []string
	for _, s := range slides {
		slideHTML = append(slideHTML, `<section><h1>`+b.escape(s.title)+`</h1>`+s.body+`</section>`)
	}
	deck = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>ProofMemory slides</title>
<style>` + Style + SlideStyle + `</style></head><body><main>
` + strings.Join(slideHTML, "\n") + `
</main><script>
addEventListener('keydown', event => {
  const step = { ArrowRight: 1, ArrowDown: 1, PageDown: 1, ' ': 1, ArrowLeft: -1, ArrowUp: -1, PageUp: -1 }[event.key];
  if (!step) return;
  event.preventDefault();
  const all = [...document.querySelectorAll('section')];
  const now = all.findIndex(slide => slide.getBoundingClientRect().bottom > innerHeight / 2);
  all[Math.max(0, Math.min(all.length - 1, now + step))].scrollIntoView();
});
</script></body></html>
`
	message = fmt.Sprintf("Built docs/site from %d receipts. %s Round 2 — %s Round 3 — %s", len(ledger), progress1, progress2, progress3)
	return page, deck, message
}

func branchSlide(review any, invoiceReview string) string {
	findings := arr(field(review, "findings"))
	var items strings.Builder
	for _, item := range findings {
		fmt.Fprintf(&items, `<li><code>%s</code> — %s</li>`, escape(field(item, "id")), escape(field(item, "ruleKey")))
	}
	return `<p>Review ran the saved tests on the base commit and again on each branch.</p>
<p>The bad branch broke ` + fmt.Sprint(len(findings)) + ` of ` + escape(field(review, "checked")) + ` rules. Review identified these receipts.</p>
<ul>` + items.String() + `</ul>
<p>` + invoiceReview + `</p>`
}

func stripMarkdown(text string) string {
	return strings.NewReplacer("**", "", "`", "").Replace(text)
}
