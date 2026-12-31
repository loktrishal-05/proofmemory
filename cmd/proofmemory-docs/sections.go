package main

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

// ---- small HTML components over JSON values ----

type pickerCase struct {
	label string
	body  string
}

func picker(name, question string, cases []pickerCase) string {
	var labels []string
	for i, c := range cases {
		checked := ""
		if i == 0 {
			checked = " checked"
		}
		labels = append(labels, `<label><input type="radio" name="`+escape(name)+`" value="`+fmt.Sprint(i)+`"`+checked+`>`+escape(c.label)+`</label>`)
	}
	var panels []string
	for _, c := range cases {
		panels = append(panels, `<div class="case"><h3 class="label">`+escape(c.label)+`</h3>`+c.body+`</div>`)
	}
	return `<div class="picker">
<fieldset hidden><legend>` + escape(question) + `</legend><div class="choices">
` + strings.Join(labels, "\n") + `
</div></fieldset>
` + strings.Join(panels, "\n") + `
</div>`
}

func (b *builder) branch(review any) string {
	checked := field(review, "checked")
	findings := arr(field(review, "findings"))
	class := "clear"
	count := "0"
	if len(findings) > 0 {
		class = "broken"
		count = fmt.Sprint(len(findings))
	}
	var items strings.Builder
	for _, item := range findings {
		fmt.Fprintf(&items, `<article>
<code>%s</code> · Submitted by %s
<p>%s</p>
Review reported <code>%s</code></article>`, b.escape(field(item, "id")), b.escape(field(item, "provenBy")),
			b.escape(field(item, "claim")), b.escape(field(item, "problem")))
	}
	return `<div class="report"><strong>Rules checked · ` + b.escape(checked) + `</strong>
<strong class="` + class + `">Findings · ` + count + `</strong>
` + items.String() + `</div>`
}

func (b *builder) benchmark(task string, orderOf, gatedOf *jsjson.Object, memory *jsjson.Object) string {
	ordinary := arr(orderOf.Get(task))
	gated := arr(gatedOf.Get(task))
	lines := strings.Split(onKey(memory, task+"/ordinary Meko").(string), "\n")
	proof := strings.Split(onKey(memory, task+"/Meko + ProofMemory").(string), "\n")
	byKey := map[string]string{}
	var keys []string
	if len(ordinary) == len(lines) {
		for i, k := range ordinary {
			id := jsString(k)
			if _, ok := byKey[id]; !ok {
				keys = append(keys, id)
			}
			byKey[id] = lines[i]
		}
	}
	missing := len(ordinary) != len(lines)
	for _, k := range gated {
		if _, ok := byKey[jsString(k)]; !ok {
			missing = true
			break
		}
	}
	if missing {
		fail("Cannot match Meko keys to saved text for %s", task)
	}
	gateOnly := make([]string, len(gated))
	for i, k := range gated {
		gateOnly[i] = byKey[jsString(k)]
	}
	ranking := func(keys []any) string {
		var out strings.Builder
		for _, k := range keys {
			fmt.Fprintf(&out, `<li><code>%s</code></li>`, b.escape(k))
		}
		return `<ol>` + out.String() + `</ol>`
	}
	inProof := map[string]bool{}
	for _, line := range proof {
		inProof[line] = true
	}
	prompt := func(items []string) string {
		var out strings.Builder
		for _, line := range items {
			removed := ""
			if !inProof[line] {
				removed = `<strong class="broken">Outdated rule</strong> `
			}
			out.WriteString(`<p>` + removed + `<span>` + b.escape(line) + `</span></p>`)
		}
		return out.String()
	}
	return `<div class="compare">
<div><h4>Meko search order</h4>Ordinary Meko` + ranking(ordinary) + `After the gate` + ranking(gated) + `</div>
<div><h4>Gate only · round 1 estimate</h4>` + prompt(gateOnly) + `</div>
<div><h4>Meko + ProofMemory · sent to agent</h4>` + prompt(proof) + `</div>
</div>`
}

// onKey reads an object property; missing keys are undefined.
func onKey(o *jsjson.Object, key string) any {
	if o == nil {
		return jsjson.Undefined
	}
	return o.Get(key)
}

func (b *builder) score(m any) string {
	return `<td>` + b.escape(field(m, "band")) + `<br>` + b.escape(field(m, "bestScore")) + `</td>`
}

func (b *builder) learning(before, after any) string {
	quality := field(before, "quality")
	searches := arr(field(after, "searches"))
	var rows strings.Builder
	for _, search := range arr(field(before, "searches")) {
		query := field(search, "query")
		var result any
		for _, item := range searches {
			if strictEqual(field(item, "query"), query) {
				result = item
				break
			}
		}
		if result == nil {
			fail("Missing replay for %s", jsString(query))
		}
		fmt.Fprintf(&rows, `<tr><th scope="row">%s</th>%s%s</tr>`, b.escape(query), b.score(search), b.score(field(result, "after")))
	}
	return `<p>High matches rose from <strong>` + b.escape(field(quality, "high")) + ` to ` + b.escape(field(after, "highAfter")) +
		`</strong> across ` + b.escape(field(quality, "searches")) + ` searches after we added an earlier version of <code>docs/agent-guide.md</code>.</p>
<table class="scores"><thead><tr><th scope="col">Search</th><th scope="col">Before</th><th scope="col">After</th></tr></thead>
<tbody>` + rows.String() + `</tbody></table>
<p>We wrote these questions for this check and the guide to answer them. They do not measure search quality in general.</p>`
}

var ordinaryOrWeakened = regexp.MustCompile(`^[OW][0-9]+$`)

func (b *builder) regressions(cases any) ([]any, int, int, int, []any) {
	var regressions []any
	for _, row := range arr(cases) {
		if ordinaryOrWeakened.MatchString(str(row, "id")) {
			regressions = append(regressions, row)
		}
	}
	caught := func(check any) bool {
		s, ok := field(check, "status").(string)
		return ok && s == "blocked-by-assertion"
	}
	catches := func(key string) int {
		n := 0
		for _, row := range regressions {
			if caught(field(row, key)) {
				n++
			}
		}
		return n
	}
	var extra []any
	for _, row := range regressions {
		if caught(field(row, "review")) && !caught(field(row, "protectedCI")) {
			extra = append(extra, row)
		}
	}
	return regressions, catches("protectedCI"), catches("review"), catches("branch"), extra
}

func (b *builder) shop(cases any) string {
	regressions, protectedCI, review, branch, extra := b.regressions(cases)
	caught := "nothing"
	if len(extra) > 0 {
		caught = fmt.Sprint(len(extra))
	}
	source := SourceURL
	n := len(regressions)
	return fmt.Sprintf(`<p>Protected CI caught <strong>%d/%d</strong> regressions, ProofMemory review <strong>%d/%d</strong> and branch tests <strong>%d/%d</strong>.</p>
<p>Protected CI ran the base test suite on branch code. <strong>Review caught %s protected CI missed.</strong> Both suites caught the missing invoice message in <a href="%s/evaluation/results.md">case O2</a>. Review missed it.</p>`,
		protectedCI, n, review, n, branch, n, caught, source)
}

func (b *builder) upgrade(upgradeData any) (string, string) {
	original := field(upgradeData, "original")
	replacement := field(upgradeData, "replacement")
	mutations := field(upgradeData, "mutations")
	admission := field(upgradeData, "admission")
	if str(original, "status") != "shared" || str(replacement, "status") != "verified" {
		fail("Review the publication status of the invoice proofs before building the comparison")
	}
	result := `<p>In a <a href="` + GitHubURL + `/transfer/proof-upgrade.json">temporary shop</a>, the original caught <strong>` +
		b.escape(field(original, "caught")) + `/` + b.escape(mutations) + `</strong> invoice mutations. The replacement caught <strong>` +
		b.escape(field(replacement, "caught")) + `/` + b.escape(mutations) + `</strong> and remained <strong>verified, unshared</strong>.</p>`
	var rows strings.Builder
	for _, item := range arr(field(original, "results")) {
		patch := field(item, "patch")
		var trial any
		for _, candidate := range arr(field(replacement, "results")) {
			if strictEqual(field(candidate, "patch"), patch) {
				trial = candidate
				break
			}
		}
		if trial == nil {
			fail("Missing replacement trial for %s", jsString(patch))
		}
		fmt.Fprintf(&rows, `<tr><th scope="row"><code>%s</code></th><td>%s</td><td>%s</td></tr>`, b.escape(patch),
			b.escape(field(item, "outcome")), b.escape(field(trial, "outcome")))
	}
	table := `<table><thead><tr><th scope="col">Invoice check</th><th scope="col">Original</th><th scope="col">Replacement</th></tr></thead>
<tbody>
<tr><th scope="row">Base missing the message</th><td>` + b.escape(field(field(admission, "old"), "base")) + `</td><td>` + b.escape(field(field(admission, "new"), "base")) + `</td></tr>
<tr><th scope="row">After repair</th><td>` + b.escape(field(field(admission, "old"), "changed")) + `</td><td>` + b.escape(field(field(admission, "new"), "changed")) + `</td></tr>
` + rows.String() + `
</tbody></table>`
	return result, table
}

func (b *builder) invoiceReview(invoices any) string {
	return `On the invoices branch, review checked ` + b.escape(field(invoices, "checked")) + ` rules and found ` +
		fmt.Sprint(len(arr(field(invoices, "findings")))) + ` broken rules.`
}

func (b *builder) round3Row(label string, runs []run, conditions3 []string) string {
	var cells strings.Builder
	for _, condition := range conditions3 {
		c := countRuns(runs, condition, "")
		if c.all > 0 {
			fmt.Fprintf(&cells, "<td>%d/%d</td>", c.good, c.all)
		} else {
			cells.WriteString("<td>—</td>")
		}
	}
	return `<tr><th scope="row">` + label + `</th>` + cells.String() + `</tr>`
}

func (b *builder) round3Results(round3, matched3, recorded3 []run, conditions3 []string) string {
	tasks := map[string]bool{}
	missing := 0
	for _, r := range round3 {
		tasks[r.task] = true
		if r.code == nil {
			missing++
		}
	}
	var heads strings.Builder
	for _, name := range conditions3 {
		fmt.Fprintf(&heads, `<th scope="col">%s</th>`, b.escape(name))
	}
	finished3 := 0
	for _, r := range round3 {
		if r.finished {
			finished3++
		}
	}
	return `<div class="round3">
<p>Agents tried all four conditions on ` + fmt.Sprint(len(tasks)) + ` small synthetic tasks with planted conflicts. The runner put memory text in the prompt. ` +
		fmt.Sprintf("%d of %d recorded runs finished.", finished3, len(round3)) + `</p>
<p>A match requires all four conditions to finish for the same task, agent and repeat.</p>
<div class="scroll"><table><thead><tr><th scope="col">Followed the rule</th>` + heads.String() + `</tr></thead>
<tbody>` + b.round3Row("Matched runs (primary)", matched3, conditions3) + `
` + b.round3Row("All recorded runs (added after seeing the results)", recorded3, conditions3) + `</tbody></table></div>
<p>Row two counts ` + fmt.Sprint(missing) + ` missing files as failures. All were Codex runs, six with ordinary Meko and six with gate only. The reasons are unknown.</p>
<p>All three matched gains over gate only came from Claude Code on <code>retries</code>. Codex had no complete sets for either stale task (<code>times</code> or <code>retries</code>).</p></div>`
}
