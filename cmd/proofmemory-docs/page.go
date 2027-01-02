package main

import (
	"html/template"
	"strings"
)

const repo = "https://github.com/loktrishal-05/proofmemory"

type content struct {
	Repo                                                  string
	Slides                                                bool
	Problem, Status, ProvenID, RejectedID, RejectedDetail string
	Checks, Tasks                                         int
	Learning, Shop                                        string
	OtherRounds                                           []string
	Round4                                                []resultRow
	Repeat                                                [3]int
	Conditions                                            []string
}

type resultRow struct {
	Label  string
	Counts [3]int
}

func (b builder) run() (string, string, string) {
	proven, rejected, status := b.receipts()
	b.checkTransfer("3-claude-uses-codex-rule.json", "claude", trimmedID)
	b.checkTransfer("4-codex-searches-meko-itself.json", "codex", firstID)
	counts, tasks := b.round4("round4.jsonl")
	repeat, _ := b.round4("round4-repeat.jsonl")
	data := content{
		Repo: repo, Problem: b.problem(), Status: status,
		ProvenID: proven.ID, RejectedID: rejected.ID, RejectedDetail: rejected.Detail,
		Checks: len(proven.Evidence.WithChange), Tasks: tasks,
		Learning: b.learning(), Shop: b.shop(), OtherRounds: b.otherRounds(),
		Conditions: conditions,
		Repeat:     repeat[0],
		Round4: []resultRow{
			{"followed the current rule", counts[0]},
			{"wrote the old rule", counts[1]},
			{"wrote no file", counts[2]},
		},
	}
	page := render(data)
	data.Slides = true
	return page, render(data), "Built docs/site/index.html and docs/site/slides.html"
}

func render(data content) string {
	var out strings.Builder
	if err := layout.Execute(&out, data); err != nil {
		fail("Render docs: %v", err)
	}
	return out.String()
}

var layout = template.Must(template.New("docs").Parse(pageHTML))

const pageHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>ProofMemory{{if .Slides}} slides{{end}}</title>
<style>
:root{color-scheme:light dark;--paper:#fff;--wash:#eef1f4;--ink:#14181d;--line:#cfd6dd;--link:#1f5fd0}
@media(prefers-color-scheme:dark){:root{--paper:#12161b;--wash:#1b2128;--ink:#eceff2;--line:#36404a;--link:#7eaaff}}
*{box-sizing:border-box}
body{margin:0;background:var(--paper);color:var(--ink);font:17px/1.5 system-ui,sans-serif}
main{max-width:50rem;margin:auto;padding:0 1.25rem}
section{padding:1.4rem 0;border-bottom:1px solid var(--line)}
h1,h2{line-height:1.15;margin:0 0 .7em;text-wrap:balance}
h1{font-size:clamp(2.8rem,7vw,4.5rem)}
h2{font-size:clamp(1.45rem,3.5vw,2rem)}
p,ul{max-width:64ch;margin:.6em 0}
a{color:var(--link)}
:focus-visible{outline:3px solid var(--link);outline-offset:3px}
nav{display:flex;flex-wrap:wrap;gap:.4rem 1.1rem}
svg{display:block;width:100%;max-width:32rem;height:auto}
svg rect{fill:var(--wash);stroke:var(--line)}
svg text{fill:currentColor;font-size:14px;text-anchor:middle}
.receipt,blockquote,pre{background:var(--wash);padding:.7em 1em;margin:.6em 0;max-width:64ch}
pre{white-space:pre-wrap;overflow-wrap:anywhere}
.scroll{overflow-x:auto}
table{border-collapse:collapse;font-size:.9em;min-width:22rem;font-variant-numeric:tabular-nums}
caption{text-align:left;font-weight:600}
th,td{padding:.4em .55em;text-align:left;border-bottom:1px solid var(--line)}
.slides{font-size:clamp(17px,2.4vw,28px)}
.slides main{max-width:none;padding:0}
.slides section{min-height:100vh;padding:1.5rem 7vw;display:flex;flex-direction:column;align-items:flex-start;justify-content:center}
.slides h2{font-size:clamp(1.9rem,5vw,3.4rem)}
.slides .scroll{max-width:100%}
@media print{
  @page{size:13.33in 7.5in;margin:0}
  .slides section{min-height:0;height:7.5in;break-after:page;border:0}
  .slides section:last-child{break-after:auto}
}
</style>
</head>
<body{{if .Slides}} class="slides"{{end}}>
<main>
<section>
<h1>ProofMemory</h1>
<p>Claude Code and Codex share team decisions through Meko. Each rule carries a test, and the test runs again before an agent gets the rule.</p>
<p>ContextCon, Challenge 1</p>
<nav aria-label="Project links"><a href="{{.Repo}}">Repository</a>{{if .Slides}} <a href="index.html">Project page</a>{{else}} <a href="slides.html">Slides</a>{{end}} <a href="{{.Repo}}#install">Install from the README</a></nav>
</section>
<section>
<h2>Old rules can rank first</h2>
<p>{{.Problem}}</p>
<p><a href="{{.Repo}}/blob/main/results/benchmark/meko-order.json">Saved search order</a></p>
</section>
<section>
<h2>How it works</h2>
<svg viewBox="0 0 460 224" role="img" aria-labelledby="flow-title flow-desc">
<title id="flow-title">From proposed rule to a rule an agent can use</title>
<desc id="flow-desc">An agent proposes a rule and test. The test fails without the change and passes with it. A person publishes to Meko. The next agent searches Meko. ProofMemory reruns the test at that agent’s commit. Only rules that still hold arrive.</desc>
<defs><marker id="arrow" markerWidth="7" markerHeight="7" refX="6" refY="3.5" orient="auto"><path d="M0 0L7 3.5L0 7Z" fill="currentColor"/></marker></defs>
<g fill="none" stroke="currentColor" stroke-width="2" marker-end="url(#arrow)">
<path d="M214 32H243"/><path d="M352 62V80"/><path d="M246 112H217"/><path d="M108 142V160"/><path d="M214 192H243"/>
</g>
<rect x="2" y="3" width="212" height="58" rx="8"/><rect x="246" y="3" width="212" height="58" rx="8"/>
<rect x="246" y="83" width="212" height="58" rx="8"/><rect x="2" y="83" width="212" height="58" rx="8"/>
<rect x="2" y="163" width="212" height="58" rx="8"/><rect x="246" y="163" width="212" height="58" rx="8"/>
<text x="108" y="27">Agent proposes<tspan x="108" dy="18">a rule and test</tspan></text>
<text x="352" y="27">Test fails without the change<tspan x="352" dy="18">and passes with it</tspan></text>
<text x="352" y="117">Person publishes to Meko</text>
<text x="108" y="117">Next agent searches Meko</text>
<text x="108" y="187">ProofMemory reruns the test<tspan x="108" dy="18">at that agent’s commit</tspan></text>
<text x="352" y="187">Only rules that still hold<tspan x="352" dy="18">reach the agent</tspan></text>
</svg>
</section>
<section>
<h2>A proven receipt</h2>
<div class="receipt">
<p><code>{{.ProvenID}}</code></p>
<p>For a missing ID, shop errors must carry a code and a message. The saved test failed without the change and passed with it in all {{.Checks}} checks.</p>
<p>Ledger status: {{.Status}} (confirmed by Meko). It replaced an earlier proof that never checked the message.</p>
</div>
</section>
<section>
<h2>A rejected proposal</h2>
<p><code>{{.RejectedID}}</code> proposed a response-time rule. ProofMemory rejected it before the test ran.</p>
<blockquote>{{.RejectedDetail}}</blockquote>
</section>
<section>
<h2>Two agents, shared rules</h2>
<p><a href="{{.Repo}}/blob/main/results/transfer/3-claude-uses-codex-rule.json">Claude Code</a> applied a Codex rule for trimming IDs. <a href="{{.Repo}}/blob/main/results/transfer/4-codex-searches-meko-itself.json">Codex</a> applied a Claude rule for error responses.</p>
<p>The code already showed both styles, so this shows the path works, not that memory changed the code.</p>
</section>
<section>
<h2>What Meko holds</h2>
<p>The project datapack holds a knowledge base and promoted memories. Meko stored a decision trace and an artifact, and recorded token usage.</p>
<p>{{.Learning}} <a href="{{.Repo}}/tree/main/results/meko">Saved records</a></p>
</section>
<section>
<h2>Round 4: outdated rules</h2>
<div class="scroll" tabindex="0" role="region" aria-label="Round 4 results">
<table>
<caption>All recorded runs, last attempt per run</caption>
<thead><tr><th scope="col">Outcome</th>{{range .Conditions}}<th scope="col">{{.}}</th>{{end}}</tr></thead>
<tbody>
{{range .Round4}}<tr><th scope="row">{{.Label}}</th>{{range .Counts}}<td>{{.}}</td>{{end}}</tr>
{{end}}</tbody>
</table>
</div>
<p>{{if eq .Tasks 4}}Four{{else}}{{.Tasks}}{{end}} small planted tasks, outdated rules only. Memory was put in the prompt. ‘No file’ may mean the agent stopped to ask.</p>
<p>A repeat on the hardened release, same prompts, followed the current rule in {{index .Repeat 0}}, {{index .Repeat 1}} and {{index .Repeat 2}} of 24 runs, in column order.</p>
</section>
<section>
<h2>Earlier benchmark rounds</h2>
{{range .OtherRounds}}<p>{{.}}</p>
{{end}}</section>
<section>
<h2>Keep your CI</h2>
<p>{{.Shop}}</p>
<p>Keep your CI. ProofMemory carries a rule and its test to the next agent.</p>
</section>
{{if not .Slides}}<p>The shared task brief records the team’s goal, progress and open work.</p>
{{end}}<section>
<h2>Limits</h2>
<ul>
<li>ProofMemory trusts the test report.</li>
<li>Tests run without an OS sandbox and can access the network.</li>
<li>Proofs use Node’s <code>node:test</code> only.</li>
<li>A proof covers only what its test calls, here a missing ID.</li>
</ul>
</section>
<section>
<h2>Try it offline</h2>
<p>Run these commands from a clone. The demo walks through a proposal, a test and a receipt.</p>
<pre><code>go install ./cmd/proofmemory   # then put Go's bin directory on PATH
go run ./cmd/proofmemory-demo gate
proofmemory audit</code></pre>
<p><a href="{{.Repo}}">Repository</a> · <a href="{{.Repo}}#readme">README</a></p>
</section>
</main>
{{if .Slides}}<script>
addEventListener('keydown', event => {
  if (event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey ||
      event.target.closest?.('a, [tabindex]')) return;
  const step = { ArrowRight: 1, ArrowDown: 1, PageDown: 1, ' ': 1,
    ArrowLeft: -1, ArrowUp: -1, PageUp: -1 }[event.key];
  if (!step) return;
  event.preventDefault();
  const slides = [...document.querySelectorAll('main > section')];
  const current = slides.findIndex(slide => slide.getBoundingClientRect().bottom > innerHeight / 2);
  slides[Math.max(0, Math.min(slides.length - 1, current + step))].scrollIntoView();
});
</script>
{{end}}</body>
</html>`
