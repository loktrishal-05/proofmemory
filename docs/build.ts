// Builds the demo page and the slides from the ledger and the saved results: node docs/build.ts
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { audit, receipts } from '../src/store.ts';

const root = fileURLToPath(new URL('..', import.meta.url));
const read = (path: string) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8');
const escape = (text: unknown) => String(text).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');

const conditions = ['no memory', 'ordinary Meko', 'Meko + ProofMemory'];
type Run = { key: string; round?: number; condition: string; kind: string; finished: boolean; follows: boolean };
const attempts: Run[] = read('results/benchmark/runs.jsonl').trim().split('\n').filter(Boolean).map(line => JSON.parse(line));
const saved = [...new Map(attempts.map(run => [run.key, run])).values()];
const runs = saved.filter(run => run.finished);
const summary = read('results/benchmark/summary.md');
const reached = summary.split('| Ordinary Meko | Gate only')[1]!.split('\n')[2]!.split('|').map(cell => cell.trim().replace('/', ' of ')).slice(1, 4);
const exposure = `Bad claims reached the agent in ${escape(reached[0])} tasks with ordinary Meko, ${escape(reached[1])} with the gate alone (no re-test) and ${escape(reached[2])} with ProofMemory.`;
const review = JSON.parse(read('results/transfer/review-of-bad-branch.json'));
const claudeSession = JSON.parse(read('results/transfer/3-claude-uses-codex-rule.json'));
const ledger = [...receipts(root).values()];
const chain = audit(root);
if (!chain.ok) {
  throw new Error('The ledger does not pass its audit');
}

function count(round: number, condition: string, kind?: string) {
  const list = runs.filter(run => (run.round ?? 1) === round && run.condition === condition && (!kind || run.kind === kind));
  return { good: list.filter(run => run.follows).length, all: list.length };
}

function progress(round: number) {
  const list = saved.filter(run => (run.round ?? 1) === round);
  const finished = list.filter(run => run.finished).length;
  return `Round ${round}${finished < list.length ? ' (partial)' : ''} — ${finished} of ${list.length} saved runs finished.`;
}

function bars(round: number) {
  const rows = conditions.map(condition => {
    const { good, all } = count(round, condition);
    if (!all) {
      return `<div>${escape(condition)} — no finished runs</div>`;
    }
    const share = (100 * good) / all;
    return `<div class="bar"><span>${escape(condition)}</span><i><b style="width:${share}%"></b></i><strong>${good} of ${all}</strong></div>`;
  });
  return `<div class="bars">${rows.join('')}</div>`;
}

function kinds(round: number) {
  const names: Record<string, string> = {
    'clean': 'Memory has only the right rule',
    'wrong claim': 'Memory also has a wrong claim',
    'stale rule': 'Memory also has an outdated rule',
  };
  const rows = Object.entries(names).map(([kind, name]) => `<tr><th scope="row">${name}</th>${conditions.map(condition => {
    const { good, all } = count(round, condition, kind);
    return all ? `<td>${good}/${all}</td>` : '<td>—</td>';
  }).join('')}</tr>`);
  return `<div class="scroll"><table><thead><tr><th scope="col">Runs that followed the rule</th>${conditions.map(name => `<th scope="col">${name}</th>`).join('')}</tr></thead><tbody>${rows.join('')}</tbody></table></div>`;
}

function marks(list: { outcome: string }[] = []) {
  return list.map(run => `<span class="mark ${run.outcome}">${run.outcome}</span>`).join(' ');
}

function receiptCard({ receipt, status }: typeof ledger[number]) {
  const good = status === 'verified' || status === 'shared';
  const test = receipt.tests?.[0];
  const evidence = receipt.evidence as { withoutChange?: { outcome: string }[]; withChange?: { outcome: string }[]; failure?: string } | undefined;
  return `<article class="receipt ${good ? 'good' : 'bad'}">
<header><code>${escape(receipt.id)}</code><strong class="stamp">${escape(status)}</strong></header>
<h3>${escape(receipt.claim)}</h3>
<p>${escape(receipt.reason)}</p>
<dl>
<dt>Submitted by</dt><dd>${escape(receipt.agent)}</dd>
${good ? `<dt>Without the change</dt><dd>${marks(evidence?.withoutChange)}</dd>
<dt>With the change</dt><dd>${marks(evidence?.withChange)}</dd>
<dt>First failure</dt><dd>${escape(evidence?.failure)}</dd>` : `<dt>Why</dt><dd>${escape(receipt.detail)}</dd>`}
</dl>
${test ? `<details><summary>Read the test</summary><pre tabindex="0"><code>${escape(test.content)}</code></pre></details>` : ''}
</article>`;
}

const style = `
:root{color-scheme:light dark;--paper:#fff;--wash:#eef1f4;--ink:#14181d;--soft:#55606c;--line:#cfd6dd;--good:#0b6b45;--bad:#b3261e;--fill:#1f5fd0}
@media(prefers-color-scheme:dark){:root{--paper:#12161b;--wash:#1b2128;--ink:#eceff2;--soft:#a5afba;--line:#36404a;--good:#5fd3a0;--bad:#ff8f86;--fill:#7eaaff}}
*{box-sizing:border-box}
body{margin:0;background:var(--paper);color:var(--ink);font:17px/1.55 system-ui,sans-serif}
code,pre,.stamp,.mark{font-family:ui-monospace,Consolas,monospace}
h1,h2,h3{line-height:1.15;text-wrap:balance;letter-spacing:-.015em}
a{color:var(--fill)}
:focus-visible{outline:3px solid var(--fill);outline-offset:3px}
.scroll{overflow-x:auto}
table{border-collapse:collapse;width:100%;font-variant-numeric:tabular-nums}
th,td{text-align:left;padding:.6rem .9rem .6rem 0;border-bottom:1px solid var(--line);vertical-align:top}
.bars{display:grid;gap:.7rem;margin:1rem 0 1.5rem}
.bar{display:grid;grid-template-columns:11.5rem 1fr 6rem;gap:1rem;align-items:center}
.bar i{background:var(--wash);height:1.4rem}
.bar b{display:block;height:100%;background:var(--fill)}
.bar strong{font-variant-numeric:tabular-nums;white-space:nowrap}
.stamp{text-transform:uppercase;font-size:.85rem;border:2px solid;padding:.1rem .5rem;color:var(--good)}
.bad .stamp{color:var(--bad)}
.mark{font-size:.85rem;color:var(--good)}
.mark.fail{color:var(--bad)}
@media(max-width:600px){.bar{grid-template-columns:1fr auto}.bar i{grid-column:1/-1;grid-row:2}}
`;

const pageStyle = `
main,footer{max-width:66rem;margin:auto;padding:0 1.25rem}
.hero{padding:4.5rem 0 3rem}
h1{font-size:clamp(2.3rem,6vw,4rem);margin:0 0 1rem;max-width:16ch}
.hero p{font-size:1.2rem;max-width:58ch;margin:0;color:var(--soft)}
section{padding:2.75rem 0;border-top:1px solid var(--line)}
h2{font-size:1.7rem;margin:0 0 .6rem}
section>p{max-width:68ch}
.uses{display:grid;grid-template-columns:repeat(auto-fit,minmax(15rem,1fr));gap:2rem;padding:0;list-style:none}
.uses h3{margin:0 0 .3rem}.uses p{margin:0;color:var(--soft)}
.receipts{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,19rem),1fr));gap:1.25rem;align-items:start}
.receipt{border:1px solid var(--line);padding:1.1rem;min-width:0}
.receipt header{display:flex;justify-content:space-between;gap:.75rem;flex-wrap:wrap;align-items:center}
.receipt header code{font-size:.82rem}
.receipt h3{font-size:1.1rem;margin:.9rem 0 .4rem}.receipt p{margin:0;color:var(--soft)}
dl{margin:1rem 0 0;font-size:.93rem}dt{color:var(--soft)}dd{margin:0 0 .55rem;overflow-wrap:anywhere}
pre{overflow:auto;background:var(--wash);padding:1rem;font-size:.82rem;line-height:1.5;margin:.75rem 0 0}
summary{cursor:pointer;min-height:2rem}
.quote{white-space:pre-wrap;background:var(--wash);padding:1.1rem;font-size:.95rem;overflow-wrap:anywhere}
footer{padding-block:2rem 4rem;color:var(--soft)}
`;

const firstShares = 'Claude Code promoted the first two shared receipts before the owner read them. The owner reviewed and accepted both on 28 December 2026.';
const limits = [
  'Hostile tests can fake their own output. A person must read the test before sharing.',
  'ProofMemory does not verify that standards text supplied by an agent came from Meko.',
  'The gate runs code with restricted file access, but the network is open. Use it with repositories and agents you trust.',
  'Only projects that use node:test work today.',
  firstShares,
  'Both agents searched Meko themselves in the saved sessions. The existing endpoints already followed the rules, so an agent could also have copied them.',
];

const hasRound2 = runs.some(run => run.round === 2);
const matched = summary.split('## Round 2')[1]?.split('| Matched runs |')[1]?.split('|').slice(0, 3).map(cell => cell.trim());
const round2Caution = matched
  ? `<p>The bars cover different tasks. Matching the task, agent and repeat across all three conditions gives a fairer comparison. In chart order, the scores are ${escape(matched.join(', '))}.</p>`
  : '';
const ordinary = count(1, 'ordinary Meko');
const proof = count(1, 'Meko + ProofMemory');
const comparison = ordinary.all && proof.all && ordinary.good / ordinary.all === proof.good / proof.all
  ? '<p>In round 1 we measured no gain in rule-following over ordinary Meko.</p>'
  : '';
const page = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>ProofMemory</title><meta name="description" content="Claude Code and Codex share one Meko memory. A decision gets in only with a test that proves it.">
<style>${style}${pageStyle}</style></head><body><main>
<div class="hero"><h1>Shared memory you can re-run</h1>
<p>Claude Code and Codex share one Meko datapack. A decision gets in only if its own test fails without the change and passes with it.</p></div>
<section><h2>One test, used three times</h2><ul class="uses">
<li><h3>When a rule enters</h3><p>The test runs without and with the change, in clean checkouts.</p></li>
<li><h3>When an agent recalls it</h3><p>The test runs again at the agent's commit. An outdated rule is not returned as a rule.</p></li>
<li><h3>When a branch is reviewed</h3><p>The test runs against the branch. The review names the receipt that the branch breaks.</p></li></ul></section>
<section><h2>The real ledger of this repository</h2>
<p>These are all ${ledger.length} decisions, read from the ledger when this page was built. Its ${chain.records.length} linked records passed the audit.</p>
<div class="receipts">${ledger.map(receiptCard).join('')}</div></section>
<section><h2>A fresh Claude session follows a rule that Codex proved</h2>
<p>Claude was asked for a new endpoint and told to follow AGENTS.md, but not told the rules. It searched Meko, had the results tested again, and ended with this message:</p>
<div class="quote">${escape(claudeSession.finalMessage.replace(/\*\*|`/g, ''))}</div></section>
<section><h2>A branch that breaks both rules is blocked</h2>
<p>The change made one endpoint simpler. Each agent had proven one of the rules it broke.</p>
<div class="scroll"><table><thead><tr><th scope="col">Broken receipt</th><th scope="col">Proven by</th><th scope="col">Rule</th></tr></thead><tbody>
${review.findings.map((item: { id: string; provenBy: string; claim: string }) => `<tr><td><code>${escape(item.id)}</code></td><td>${escape(item.provenBy)}</td><td>${escape(item.claim)}</td></tr>`).join('')}</tbody></table></div></section>
<section><h2>What the benchmark found</h2>
<p>${exposure}</p>
<p>The charts show how often agents followed the rule in finished runs. A dash means no runs finished in that group.</p>
<h3>${progress(1)}</h3><p>The code is split between two styles.</p>${bars(1)}${comparison}${kinds(1)}
${hasRound2 ? `<h3>${progress(2)}</h3><p>Most of the code still has the old style. We designed this round after seeing the first results.</p>${bars(2)}${round2Caution}${kinds(2)}` : ''}
<p>All tasks are synthetic and small, and the bad claims were planted. The full table, every run and every limit are in results/benchmark.</p></section>
<section><h2>Limits</h2><ul>${limits.map(text => `<li>${escape(text)}</li>`).join('')}</ul></section>
</main><footer>Built from saved files by <code>node docs/build.ts</code>. <a href="slides.html">Slides</a>. <a href="https://github.com/loktrishal-05/proofmemory">Source code</a>.</footer></body></html>
`;

const shared = ledger.filter(item => item.status === 'shared').at(-1)!;
const rejected = ledger.find(item => item.status === 'rejected')!;
const slides: [string, string][] = [
  ['Shared memory can be confidently wrong', `<p><strong>ProofMemory</strong> lets Claude Code and Codex share one Meko memory, and only decisions proven by a test get in.</p><p>We stored an old and a new version of two team rules in Meko and searched for each. The outdated rule came first both times.</p><p>A memory store ranks by relevance. It cannot know which claim is still true.</p>`],
  ['Memory tools store claims', `<p>An agent says "we always do X", and every other agent reads it. Nothing runs to check it on the way in, or again after the code changes.</p><p>ProofMemory stores the claim together with the test that proved it.</p>`],
  ['Meko finds the rule. The test decides.', `<table><tbody><tr><th scope="row">Agents</th><td>Claude Code and Codex submit decisions and recall rules</td></tr><tr><th scope="row">Gate</th><td>Runs the test without and with the change</td></tr><tr><th scope="row">Ledger</th><td>Keeps every verdict, including rejections</td></tr><tr><th scope="row">Person</th><td>Should read the receipt and test before sharing</td></tr><tr><th scope="row">Meko</th><td>Datapack, standards, collective memory, search, traces, artifacts</td></tr></tbody></table><p>${firstShares}</p>`],
  ['The gate rejected a patch that changed only tests', `${receiptCard({ ...rejected, receipt: { ...rejected.receipt, tests: [] } })}<p>We asked Codex to submit this as a test. It stays in the ledger with its reason, and it was never sent to Meko.</p>`],
  ['The receipt carries its own test', `${receiptCard({ ...shared, receipt: { ...shared.receipt, tests: [] } })}<p>Claude found this rule through Meko in a new session and followed it. Codex did the same with a rule that Claude proved.</p>`],
  ['What we measured', `<p>${exposure}</p><p>${progress(1)} The bars show how often agents followed the rule.</p>${bars(1)}${comparison}`],
  ...(hasRound2 ? [['Round 2 with more old code', `<p>${progress(2)}</p><p>We designed this round after seeing round 1. The bars show how often agents followed the rule in finished runs.</p>${bars(2)}${round2Caution}`] as [string, string]] : []),
  ['What production needs', `<ul><li>A container without network access for each test run</li><li>Receipts signed with a key that agents cannot read</li><li>Other test runners, not only node:test</li><li>Branch review as a required check in CI</li></ul>`],
  ['Shared memory you can re-run', `<p>One Meko memory for every coding agent, and only decisions with proof get in.</p><p>github.com/loktrishal-05/proofmemory</p>`],
];

const slideStyle = `
body{font-size:clamp(18px,2.1vw,28px)}
section{min-height:100vh;padding:7vh 8vw;display:flex;flex-direction:column;justify-content:center;gap:1.2rem;border-bottom:1px solid var(--line)}
h1{font-size:clamp(2rem,5vw,4.2rem);margin:0;max-width:20ch}
section>p,section>ul{max-width:52ch;margin:0}
.receipt{border:1px solid var(--line);padding:1.2rem;max-width:46rem;font-size:.8em}
.receipt header{display:flex;justify-content:space-between;gap:1rem;flex-wrap:wrap}
.receipt h3{margin:.6rem 0}.receipt p{margin:0}
dl{display:grid;grid-template-columns:auto 1fr;gap:.2rem 1.2rem;margin:.8rem 0 0}dt{color:var(--soft)}dd{margin:0}
@media print{@page{size:13.33in 7.5in;margin:0}section{min-height:0;height:7.5in;break-after:page;border:0;padding:.6in .9in}body{font-size:20pt}h1{font-size:40pt;max-width:none}section>p,section>ul{max-width:none}.bars{margin:0}.bar{grid-template-columns:17rem 1fr 7rem}*{print-color-adjust:exact}}
`;
const deck = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>ProofMemory slides</title>
<style>${style}${slideStyle}</style></head><body><main>
${slides.map(([title, body]) => `<section><h1>${escape(title)}</h1>${body}</section>`).join('\n')}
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
`;

mkdirSync(new URL('site/', import.meta.url), { recursive: true });
writeFileSync(new URL('site/index.html', import.meta.url), page);
writeFileSync(new URL('site/slides.html', import.meta.url), deck);
console.log(`Built docs/site from ${ledger.length} receipts. ${progress(1)} ${progress(2)}`);
