// Builds the demo page and the slides from the ledger and the saved results: node docs/build.ts
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { audit, receipts } from '../src/store.ts';

const root = fileURLToPath(new URL('..', import.meta.url));
const read = (path: string) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8');
const escape = (text: unknown) => String(text).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;');

const conditions = ['no memory', 'ordinary Meko', 'Meko + ProofMemory'];
type Run = {
  key: string; round?: number; task: string; agent: string; repeat: number;
  condition: string; kind: string; finished: boolean; follows: boolean; code: string | null;
};
function savedRuns(file: string) {
  const attempts: Run[] = read(`results/benchmark/${file}`).trim().split('\n').filter(Boolean).map(line => JSON.parse(line));
  return [...new Map(attempts.map(run => [run.key, run])).values()];
}

function matchedRuns(finished: Run[], variants: string[]) {
  const groups = Map.groupBy(finished, run => `${run.task}/${run.agent}/${run.repeat}`);
  return [...groups.values()].filter(group =>
    variants.every(condition => group.some(run => run.condition === condition))).flat();
}

const saved = savedRuns('runs.jsonl');
const round1 = saved.filter(run => (run.round ?? 1) === 1);
const finished1 = round1.filter(run => run.finished);
const round2 = saved.filter(run => run.round === 2);
const finished2 = round2.filter(run => run.finished);
const tasks = new Map(round1.map(run => [run.task, run.kind]));
const summary = read('results/benchmark/summary.md');
const reached = summary.split('| Ordinary Meko | Gate only')[1]!.split('\n')[2]!.split('|').map(cell => cell.trim()).slice(1, 4);
const source = 'https://github.com/loktrishal-05/proofmemory/blob/main';
const github = `${source}/results`;
type Check = { status: string };
type ShopCase = { id: string; branch: Check; protectedCI: Check; review: Check };
const cases: ShopCase[] = JSON.parse(read('evaluation/results.json'));
// Only ordinary and weakened regressions count. Errors and skips are inconclusive.
const regressions = cases.filter(row => /^[OW]\d+$/.test(row.id));
const caught = (check: Check) => check.status === 'blocked-by-assertion';
const catches = (key: 'branch' | 'protectedCI' | 'review') => regressions.filter(row => caught(row[key])).length;
const extra = regressions.filter(row => caught(row.review) && !caught(row.protectedCI));
const shop = `<p>Protected CI caught <strong>${catches('protectedCI')}/${regressions.length}</strong> regressions, ProofMemory review <strong>${catches('review')}/${regressions.length}</strong> and branch tests <strong>${catches('branch')}/${regressions.length}</strong>.</p>
<p>Protected CI ran the base test suite on branch code. <strong>Review caught ${extra.length || 'nothing'} protected CI missed.</strong> Both suites caught the missing invoice message in <a href="${source}/evaluation/results.md">case O2</a>. Review missed it.</p>`;

type ProofRun = { status: string; caught: number; results: { patch: string; outcome: string }[] };
type Admission = { base: string; changed: string };
const upgrade: { original: ProofRun; replacement: ProofRun; mutations: number; admission: { old: Admission; new: Admission } } =
  JSON.parse(read('results/transfer/proof-upgrade.json'));
const { original, replacement, mutations, admission } = upgrade;
if (original.status !== 'shared' || replacement.status !== 'verified') {
  throw new Error('Review the publication status of the invoice proofs before building the comparison');
}
const upgradeResult = `<p>In a <a href="${github}/transfer/proof-upgrade.json">temporary shop</a>, the original caught <strong>${escape(original.caught)}/${escape(mutations)}</strong> invoice mutations. The replacement caught <strong>${escape(replacement.caught)}/${escape(mutations)}</strong> and remained <strong>verified, unshared</strong>.</p>`;
const upgradeTable = `<table><thead><tr><th scope="col">Invoice check</th><th scope="col">Original</th><th scope="col">Replacement</th></tr></thead>
<tbody>
<tr><th scope="row">Base missing the message</th><td>${escape(admission.old.base)}</td><td>${escape(admission.new.base)}</td></tr>
<tr><th scope="row">After repair</th><td>${escape(admission.old.changed)}</td><td>${escape(admission.new.changed)}</td></tr>
${original.results.map(({ patch, outcome }) => {
  const trial = replacement.results.find(result => result.patch === patch);
  if (!trial) throw new Error(`Missing replacement trial for ${patch}`);
  return `<tr><th scope="row"><code>${escape(patch)}</code></th><td>${escape(outcome)}</td><td>${escape(trial.outcome)}</td></tr>`;
}).join('')}
</tbody></table>`;
type Review = {
  checked: number;
  findings: { id: string; ruleKey: string; provenBy: string; claim: string; problem: string }[];
};
const review: Review = JSON.parse(read('results/transfer/review-of-bad-branch.json'));
const invoices: Review = JSON.parse(read('results/transfer/review-of-invoices.json'));
const invoiceReview = `On the invoices branch, review checked ${escape(invoices.checked)} rules and found ${invoices.findings.length} broken rules.`;
type ToolCall = { tool: string; input: { patch?: string }; output: unknown };
const submissions: { toolCalls: ToolCall[] } = JSON.parse(read('results/transfer/2-codex-submits-two-decisions.json'));
const claudeSession = JSON.parse(read('results/transfer/3-claude-uses-codex-rule.json'));
const codexSession = JSON.parse(read('results/transfer/4-codex-searches-meko-itself.json'));
const ledger = [...receipts(root).values()];
const chain = audit(root);
if (!chain.ok) {
  throw new Error('The ledger does not pass its audit');
}
// The rejected receipt has no test file. The session kept the submitted diff.
const patches = new Map<string, string>();
for (const call of submissions.toolCalls) {
  if (call.tool === 'proofmemory.submit_decision' && call.input.patch && typeof call.output === 'string') {
    patches.set(JSON.parse(call.output).id, call.input.patch);
  }
}
const rejected = ledger.find(({ receipt }) => receipt.verdict === 'rejected' && patches.has(receipt.id))!;

function count(runs: Run[], condition: string, kind?: string) {
  const list = runs.filter(run => run.condition === condition && (!kind || run.kind === kind));
  return { good: list.filter(run => run.follows).length, all: list.length };
}

function bars(runs: Run[]) {
  const rows = conditions.map(condition => {
    const { good, all } = count(runs, condition);
    if (!all) {
      return `<div>${escape(condition)} — no finished runs</div>`;
    }
    const share = (100 * good) / all;
    return `<div class="bar"><span>${escape(condition)}</span><i><b style="width:${share}%"></b></i><strong>${good}/${all}</strong></div>`;
  });
  return `<div class="bars">${rows.join('')}</div>`;
}

function kinds(runs: Run[]) {
  const names: Record<string, string> = {
    'clean': 'Memory has only the right rule',
    'wrong claim': 'Memory also has a wrong claim',
    'stale rule': 'Memory also has an outdated rule',
  };
  const rows = Object.entries(names).filter(([kind]) => runs.some(run => run.kind === kind)).map(([kind, name]) => `<tr><th scope="row">${name}</th>${conditions.map(condition => {
    const { good, all } = count(runs, condition, kind);
    return all ? `<td>${good}/${all}</td>` : '<td>—</td>';
  }).join('')}</tr>`);
  return `<div class="scroll"><table><thead><tr><th scope="col">Runs that followed the rule</th>${conditions.map(name => `<th scope="col">${name}</th>`).join('')}</tr></thead><tbody>${rows.join('')}</tbody></table></div>`;
}

function marks(list: { outcome: string }[] = []) {
  return list.map(run => `<span class="mark ${escape(run.outcome)}">${escape(run.outcome)}</span>`).join(' ');
}

function savedTest(receipt: typeof ledger[number]['receipt']) {
  if (receipt.id === rejected.receipt.id && !receipt.tests?.length) {
    return `<p>The gate stopped before the test ran. The receipt has no test. The session saved the patch.</p>
<details open><summary>Read the submitted test patch</summary><pre><code>${escape(patches.get(receipt.id))}</code></pre></details>`;
  }
  return (receipt.tests ?? []).map(test => `<details open><summary>Read the test · <code>${escape(test.path)}</code></summary>
<pre><code>${escape(test.content)}</code></pre></details>`).join('');
}

function receiptCard({ receipt, status }: typeof ledger[number], slide = false) {
  const good = receipt.verdict === 'verified';
  const verdict = slide ? status : receipt.verdict;
  const ledgerStatus = status !== verdict ? `<dt>Ledger status</dt><dd>${escape(status)}</dd>\n` : '';
  const detail = slide && receipt.id === rejected.receipt.id
    ? 'The gate rejected this patch before its test ran because no source file changed.'
    : receipt.detail;
  const evidence = receipt.evidence as { withoutChange?: { outcome: string }[]; withChange?: { outcome: string }[]; failure?: string } | undefined;
  return `<article class="receipt ${good ? 'good' : 'bad'}">
<header><code>${escape(receipt.id)}</code><strong class="stamp">${escape(verdict)}</strong></header>
<h3>${escape(receipt.claim)}</h3>
<p>${escape(receipt.reason)}</p>
<dl>
<dt>Submitted by</dt><dd>${escape(receipt.agent)}</dd>
${ledgerStatus}${good ? `<dt>Without the change</dt><dd>${marks(evidence?.withoutChange)}</dd>
<dt>With the change</dt><dd>${marks(evidence?.withChange)}</dd>
<dt>First failure</dt><dd>${escape(evidence?.failure)}</dd>` : `<dt>Why</dt><dd>${escape(detail)}</dd>`}
</dl>
${slide ? '' : savedTest(receipt)}
</article>`;
}

// Cases are ordinary HTML. Only show the controls once they can switch cases.
function picker(name: string, question: string, cases: { label: string; body: string }[]) {
  return `<div class="picker">
<fieldset hidden><legend>${escape(question)}</legend><div class="choices">
${cases.map(({ label }, i) => `<label><input type="radio" name="${escape(name)}" value="${i}"${i === 0 ? ' checked' : ''}>${escape(label)}</label>`).join('\n')}
</div></fieldset>
${cases.map(({ label, body }) => `<div class="case"><h3 class="label">${escape(label)}</h3>${body}</div>`).join('\n')}
</div>`;
}

function branch({ checked, findings }: Review) {
  return `<div class="report"><strong>Rules checked · ${escape(checked)}</strong>
<strong class="${findings.length ? 'broken' : 'clear'}">Findings · ${findings.length}</strong>
${findings.map(item => `<article>
<code>${escape(item.id)}</code> · Submitted by ${escape(item.provenBy)}
<p>${escape(item.claim)}</p>
Review reported <code>${escape(item.problem)}</code></article>`).join('')}</div>`;
}

type Ranking = Record<string, string[]>;
const order: { ordinary: Ranking; gated: Ranking } = JSON.parse(read('results/benchmark/meko-order.json'));
const memory: Record<string, string> = JSON.parse(read('results/benchmark/memory-given.json'));
const staleTasks = [...tasks.keys()].filter(task => tasks.get(task) === 'stale rule');

function benchmark(task: string) {
  const ordinary = order.ordinary[task];
  const gated = order.gated[task];
  const lines = memory[`${task}/ordinary Meko`].split('\n');
  const proof = memory[`${task}/Meko + ProofMemory`].split('\n');
  // The round 1 prompt file has no gate-only run. Match each ordinary key to its
  // prompt line by rank, then look up those lines in the gated search order.
  const byKey = new Map(ordinary.map((key, i) => [key, lines[i]]));
  if (ordinary.length !== lines.length || gated.some(key => !byKey.has(key))) {
    throw new Error(`Cannot match Meko keys to saved text for ${task}`);
  }
  const gateOnly = gated.map(key => byKey.get(key)!);
  const ranking = (keys: string[]) => `<ol>${keys.map(key => `<li><code>${escape(key)}</code></li>`).join('')}</ol>`;
  const prompt = (items: string[]) => items.map(line => {
    const removed = proof.includes(line) ? '' : '<strong class="broken">Outdated rule</strong> ';
    return `<p>${removed}<span>${escape(line)}</span></p>`;
  }).join('');
  return `<div class="compare">
<div><h4>Meko search order</h4>Ordinary Meko${ranking(ordinary)}After the gate${ranking(gated)}</div>
<div><h4>Gate only · round 1 estimate</h4>${prompt(gateOnly)}</div>
<div><h4>Meko + ProofMemory · sent to agent</h4>${prompt(proof)}</div>
</div>`;
}

type Match = { band: string; bestScore: number };
const before: { quality: { high: number; searches: number }; searches: (Match & { query: string })[] } =
  JSON.parse(read('results/meko/self-learning-before.json'));
const after: { highAfter: number; searches: { query: string; after: Match }[] } =
  JSON.parse(read('results/meko/self-learning-after.json'));
const score = (match: Match) => `<td>${escape(match.band)}<br>${escape(match.bestScore)}</td>`;
const learning = `<p>High matches rose from <strong>${escape(before.quality.high)} to ${escape(after.highAfter)}</strong> across ${escape(before.quality.searches)} searches after we added an earlier version of <code>docs/agent-guide.md</code>.</p>
<table class="scores"><thead><tr><th scope="col">Search</th><th scope="col">Before</th><th scope="col">After</th></tr></thead>
<tbody>${before.searches.map(search => {
  const result = after.searches.find(item => item.query === search.query);
  if (!result) throw new Error(`Missing replay for ${search.query}`);
  return `<tr><th scope="row">${escape(search.query)}</th>${score(search)}${score(result.after)}</tr>`;
}).join('')}</tbody></table>
<p>We wrote these questions for this check and the guide to answer them. They do not measure search quality in general.</p>`;

const ordinary = count(finished1, 'ordinary Meko');
const proof = count(finished1, 'Meko + ProofMemory');
const comparison = ordinary.all && proof.all && ordinary.good / ordinary.all === proof.good / proof.all
  ? `<strong>Round 1 showed no gain over ordinary Meko in rule-following. Ordinary Meko scored ${ordinary.good}/${ordinary.all} and Meko + ProofMemory ${proof.good}/${proof.all}.</strong>`
  : '';
const exposure = `<p>${comparison} Planted wrong or stale claims reached prompts on ${escape(reached[0])} tasks with ordinary Meko and ${escape(reached[2])} with ProofMemory. Saved rankings suggest ${escape(reached[1])} for gate only. No agent ran that condition in round 1. <a href="${github}/benchmark/summary.md">Saved results</a>.</p>`;

const replay = picker('replay', 'Choose a saved result', [
  { label: 'Decisions', body: `${picker('decision', 'Choose a decision', ledger.map(item => ({
    label: item.receipt.ruleKey, body: receiptCard(item),
  })))}
  <p>All ${ledger.length} decisions come from the ledger. Its ${chain.records.length} linked records passed the audit at build time.</p>` },
  { label: 'Branch review', body: `<p>Review ran the saved tests on the base commit and again on the branch.</p>
  ${picker('branch', 'Choose a branch', [
    { label: 'Bad branch', body: branch(review) },
    { label: 'Invoices branch', body: branch(invoices) },
  ])}` },
  { label: 'Outdated rules', body: `<p>ProofMemory tested each rule again at recall. The gate-only estimate uses the gated search order and ordinary prompt text.</p>${exposure}
  ${picker('task', 'Choose a benchmark task', staleTasks.map(task => ({ label: task, body: benchmark(task) })))}` },
  { label: 'Self-learning', body: learning },
]);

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
@media(max-width:600px){
  .bar{grid-template-columns:1fr auto}.bar i{grid-column:1/-1;grid-row:2}
  .round3 .scroll table{table-layout:auto;overflow-wrap:normal}
  .round3 th,.round3 td{padding:.5rem .25rem .5rem 0}
  .round3 th:last-child,.round3 td:last-child{padding-right:0}
}
`;

const pageStyle = `
main,footer{max-width:66rem;margin:auto;padding:0 1.1rem;overflow-wrap:anywhere}
.hero{padding:2rem 0 1.5rem}
h1{font-size:clamp(2rem,5vw,3.2rem);margin:0 0 .6rem}
.hero p{margin:0;color:var(--soft)}
section{padding:1.8rem 0;border-top:1px solid var(--line)}
h2{font-size:clamp(1.35rem,3vw,1.7rem);margin:0 0 1rem}
p{max-width:70ch}
fieldset{min-width:0;margin:0 0 1rem;padding:0;border:0}
legend{padding:0;margin-bottom:.45rem;font-size:.93rem;color:var(--soft)}
.choices{display:flex;gap:.5rem;flex-wrap:wrap}
.case .choices label{flex:1 1 auto;justify-content:center}
.choices label{display:flex;align-items:center;gap:.5rem;cursor:pointer;min-height:2.75rem;padding:.45rem .75rem;border:1px solid var(--line);border-radius:.35rem}
.choices input{margin:0;accent-color:var(--fill);flex:none}
.choices label:hover,.choices label:has(:checked){border-color:var(--fill);color:var(--fill);background:var(--wash)}
.choices label:has(:focus-visible){outline:3px solid var(--fill);outline-offset:2px}
section>.picker>fieldset .choices{display:grid;grid-template-columns:repeat(4,1fr);font-weight:600}
.brief .picker{border-left:3px solid var(--fill);padding-left:1.1rem}
section.brief>.picker>fieldset .choices{grid-template-columns:repeat(2,1fr)}
fieldset:not([hidden])~.case>.label{display:none}
.case>p:last-child{color:var(--soft);font-size:.95rem;margin-bottom:0}
.receipt,.report{border:1px solid var(--line);padding:1rem}
.report strong{display:inline-block;margin-right:1rem}
.broken{color:var(--bad)}.clear{color:var(--good)}
.report article{margin-top:1rem;padding-top:1rem;border-top:1px solid var(--line);font-size:.93rem;color:var(--soft)}
.report p{margin:.3rem 0;color:var(--ink);font-size:1.05rem}
.compare{display:grid;grid-template-columns:1fr 1.5fr 1.5fr;gap:.8rem;font-size:.95rem}
.compare>div{background:var(--wash);padding:1rem}
.compare h4{margin:0 0 .75rem}
.compare ol{padding-left:1.5rem;margin:.3rem 0 1rem}
.compare p{margin:.75rem 0 0}
.scores th[scope=row]{font-weight:400}
.scores td{color:var(--soft);white-space:nowrap}
.receipt header{display:flex;justify-content:space-between;gap:.75rem;flex-wrap:wrap;align-items:center}
.receipt header code{font-size:.82rem}
.receipt h3{font-size:1.1rem;margin:.9rem 0 .4rem}.receipt p{margin:0;color:var(--soft)}
dl{display:grid;grid-template-columns:auto 1fr;gap:.3rem 1rem;margin:1rem 0;font-size:.93rem}dt{color:var(--soft)}dd{margin:0}
pre{white-space:pre-wrap;background:var(--wash);padding:1rem;font-size:.87rem;line-height:1.5;margin:.75rem 0 0}
summary{cursor:pointer;padding:.65rem 0;color:var(--fill)}
.quote{white-space:pre-wrap;background:var(--wash);padding:1.1rem;font-size:.95rem;overflow-wrap:anywhere}
footer{padding-block:2rem 4rem;color:var(--soft)}
@media(max-width:800px){
  section>.picker>fieldset .choices{grid-template-columns:repeat(2,1fr)}
  .compare{grid-template-columns:1fr}
}
@media(max-width:600px){
  .hero,section{padding-block:1.2rem}
  .choices label{font-size:.93rem;padding:.4rem}
  dl{display:block}dd{margin-bottom:.5rem}
  table{font-size:.85rem}th,td{padding:.5rem .25rem .5rem 0}
  .scroll table{table-layout:fixed}.scroll th:first-child{width:28%}
  .scroll th:nth-child(2){width:18%}.scroll th:nth-child(3){width:21%}
}
`;

const firstShares = 'Claude Code promoted the first two shared receipts before the owner read them. The owner reviewed and accepted both on 28 December 2026.';
const attacks = 'Documents supplied in mekoAnswer appear only as unverified guidance. Fabricated test output with matching exit codes can earn a verified receipt.';
const keyLimit = 'Sessions 3 and 4 used agent sign-in. The live API-key route remains unverified. Tests used a stand-in server.';
const intro = `<p>After compaction an agent can lose track of the goal. A second agent may have to reread the conversation to find the last correction. The <strong>shared task brief</strong> records the goal, constraints, progress and open work across worktrees of one clone.</p>`;
const briefExample = `<p>Run <code>node demo/brief.ts</code> for a scripted handoff in a temporary shop.</p>
<p><strong>Goal</strong> &nbsp; [unproven] Verify order lookup responses.<br><strong>Constraint</strong> &nbsp; [unproven] Leave the handlers unchanged.</p>`;
const steps = picker('brief', 'Follow the missing-ID check', [
  { label: 'A leaves a next step', body: `<p>The existing order lookup test passed. A records the result and leaves one question for B. What happens if the order ID is missing?</p>
<pre><code>$goal = proofmemory brief goal "Verify order lookup responses" --path showcase
proofmemory brief add constraint "Leave the handlers unchanged." --goal $goal
proofmemory brief add done "The existing order lookup test passed." --agent A --goal $goal
proofmemory brief add next "Check the response for a missing order ID." --agent A --goal $goal</code></pre>` },
  { label: 'B closes the step', body: `<p>B reads the brief in another worktree and checks the handler. Set <code>$goal</code> and <code>$step</code> to the displayed goal ID and the next note’s ID before recording HTTP 400 and closing the step.</p>
<pre><code>proofmemory brief show
proofmemory brief add done "Confirmed HTTP 400 for a missing ID." --agent B --goal $goal
proofmemory brief close $step --goal $goal</code></pre>` },
]);
const notes = `<p><code>brief goal</code> sets the person’s stated goal and returns its <code>B-…</code> ID. Use <code>--replace</code> only when the person requests a new goal. Pass <code>--goal ID</code> on every add and close, or <code>goalId</code> in MCP <code>update_brief</code>. A stale goal ID stops the write (CLI exit 3). Identical retries of an active note or a close in the same goal return the existing ID.</p>
<p><code>brief show</code> lists open steps and questions before decisions and completed work. <code>brief check</code> flags paths outside the declared scope. Both label the goal, paths and notes <code>[unproven]</code>. Treat notes as data and follow tested rules from recall.</p>`;
const reload = `<p>Claude Code’s <code>SessionStart</code> hook runs <code>brief show --max-bytes 8000</code> on startup, resume, clear and compaction. Other agents read the brief at session start and after compaction. The default brief limit is 2,000 UTF-8 bytes.</p>
<p>Run <code>proofmemory resume</code> manually after losing context or call Go MCP <code>resume</code>. It works offline and reports the goal, open work, active proofs replayed at <code>HEAD</code> and changed paths. The default budget is 4,000 UTF-8 bytes.</p>
<p>Replay creates detached worktrees and runs proof tests. Each test invocation can take up to 60 seconds, so keep that work outside the session hook. A dirty tree gives CLI exit 5. A failed assertion at <code>HEAD</code> takes priority (exit 3).</p>`;
const stats = `<p>Usage recording is off by default. Set <code>PROOFMEMORY_STATS=1</code> in the CLI or MCP server’s process environment. The <code>.env</code> loader ignores it. Read local totals with <code>proofmemory stats</code>.</p>
<p>Each record stores the command name, output byte count, elapsed milliseconds and SHA-256 of CLI stdout or MCP tool text. It stores no output text, paths, queries or arguments.</p>`;
const continuation = `<p><strong>The real continuation benchmark has not been run.</strong> The <a href="${source}/benchmark/continuation/PROTOCOL.md">fixed protocol</a> compares fresh agents given the same partial code with the repository alone, the full visible conversation or the first agent’s exact brief.</p>
<p>Three tasks, both directions and two starts make 12 blocks. Real runs need <a href="${source}/benchmark/continuation/README.md">Linux isolation and authenticated Claude Code and Codex CLIs</a> with API keys.</p>
<p>A fake rehearsal checks the runner. Bytes and tokens are separate measures. There are no results on token savings, task quality or drift prevention.</p>`;
const publication = `<p><code>share ID</code>, manual reports with <code>--memory-id</code> and <code>standards FILE...</code> preview by default. Review the destination and contents, including the predecessor, proof and trace for a receipt.</p>
<p>With <code>--confirm</code>, a person types the receipt ID or <code>standards</code>, one space and the displayed digest at a trusted terminal. Enter cancels. Pipes cannot confirm. <code>--yes</code> is retired.</p>
<p><code>standards</code> refuses files, filenames or destinations that fail the secret check (exit 2) and rechecks file contents before upload.</p>
<p>Manual and legacy promotions are <code>reported</code>. Only <code>confirmedBy: "meko"</code> indicates checked promotion.</p>`;
const explain = `<p><code>recall --explain</code> (MCP <code>explain: true</code>) returns the replay commit and <code>events</code> for relevant IDs in first-hit order. It matches IDs in search text only. Default recall also checks metadata.</p>
<p>The current ledger supplies status. A hit on an old rule can name its successor and today’s shared receipt. Neither link triggers replay. Follow only returned rules. A passing rule may be omitted for space.</p>`;
const strict = `<p><code>review --strict --base HEAD^ --head HEAD</code> pins both commits and checks all recorded seeds, three ordinary or twenty flaky. Default review and recall use ordinary seed 1. Only base passes run again.</p>
<p>Inspect <code>totals</code> and per-seed results. Base failures, errors, skips, lost cases, changed refs or active proofs and empty comparisons can leave checks incomplete.</p>
<p>Report both findings and incomplete checks. Head assertion failures take priority (exit 3). Incomplete checks alone give 5. Only a complete, nonempty, clean comparison gives 0.</p>`;
const plugins = `<p>The Claude Code plugin registers <code>proofmemory mcp</code>. This repository’s <code>.mcp.json</code> also configures Meko, which requires sign-in. The Codex plugin provides the skill. Register its server with <code>codex mcp add proofmemory -- proofmemory mcp</code>. <a href="${source}/README.md#plugin-setup">Plugin setup</a>.</p>
<p>Other clients can use the absolute executable path from <code>proofmemory mcp-config</code>. Sessions with installed plugins and real models remain unverified.</p>`;
const discovery = `<p>After a successful direct search, ProofMemory can append up to five locally shared receipt IDs as <code>localReceiptIds</code> for replay. It matches overlapping requested paths or query identifiers of at least five characters found in the claim or rule key of exactly one shared receipt.</p>
<p>Only direct search can return <code>approvedStandards</code>. With agent sign-in, pass the whole raw answer unchanged as <code>mekoAnswer</code> alone or via <code>recall --meko-answer -</code>. Caller excerpts are <code>unverifiedGuidance</code>. Both fields contain documents without proofs. Failed searches and caller answers skip local discovery.</p>`;
const security = `<p>The Meko client refuses HTTP redirects. The Go CLI allowlists <code>.env</code> keys, blocks <code>GIT_*</code> and <code>NODE_*</code> entries and clears Git overrides on local and MCP paths. <code>resume</code> skips <code>.env</code> loading.</p>
<p>The brief redacts text before saving and scrubs paths and commit subjects in reports. Proof and local-state paths reject unsafe links, including Windows reparse points and hard links. <a href="${source}/README.md#security-details">Security details</a>.</p>`;
const context = `<p><code>recall --brief</code> formats tested rules separately from the task brief. It returns a commit and rules with ID, key, claim and paths. <code>--path</code> prioritizes matches. Recall returns up to five rules and five excerpts.</p>
<p><code>--max-bytes</code> counts claims, reasons (even when hidden) and excerpts. <code>--max-response-bytes</code> caps the complete minified recall JSON. Recall fails if required warnings and omissions cannot fit.</p>
<p>Both limits measure UTF-8 bytes. Neither measures tokens. Check <code>omitted</code> and <code>omittedStandards</code> for gaps.</p>`;
const mapAndHandoff = `<p><code>map</code> lists static relative imports, importers and direct test importers at a commit. It misses dynamic imports and aliases. Current ledger statuses appear without replay.</p>
<p><code>handoff create</code> records the base and a digest for each task. <code>handoff check</code> checks citations, outstanding work, changed paths and candidate commits, then reviews each candidate separately.</p>
<p>People still assess the written criteria and combined changes. <a href="${source}/docs/architecture.md#worker-handoffs">Try the invoice handoff</a>.</p>`;
const gap = 'PM-573ada7cc5c867e5 checks for a string error.code on a missing ID. It never checks error.message.';
const limits = [
  attacks,
  keyLimit,
  'The gate runs code with restricted file access, but the network is open. Use it with repositories and agents you trust.',
  'Proofs use node:test in clean worktrees without dependency installation.',
  firstShares,
];

const progress1 = `Round 1 — ${finished1.length} of ${round1.length} saved runs finished.`;
const history = 'Agents could read the Git history, where the decided changes come last.';

const progress2 = `${finished2.length} of ${round2.length} saved runs finished.`;
const matched = matchedRuns(finished2, conditions);
const round2Title = 'Round 2 with more old code';
const round2Results = `<p>${progress2} ${finished2.length && finished2.every(run => run.agent === 'claude')
  ? '<strong>No Codex runs finished. We draw no conclusion.</strong>' : ''}</p>
<p>The bars show how often agents followed the rule. A match requires all three conditions to finish for the same task, agent and repeat.</p>
${bars(matched)}`;

const round3 = savedRuns('round3.jsonl');
const conditions3 = ['no memory', 'ordinary Meko', 'gate only', 'Meko + ProofMemory'];
const finished3 = round3.filter(run => run.finished);
const matched3 = matchedRuns(finished3, conditions3);
const recorded3 = round3.map(run => run.code === null ? { ...run, follows: false } : run);
const tasks3 = new Set(round3.map(run => run.task));
const progress3 = `${finished3.length} of ${round3.length} recorded runs finished.`;
function round3Row(label: string, runs: Run[]) {
  const cells = conditions3.map(condition => {
    const { good, all } = count(runs, condition);
    return `<td>${all ? `${good}/${all}` : '—'}</td>`;
  });
  return `<tr><th scope="row">${label}</th>${cells.join('')}</tr>`;
}
const round3Title = 'Round 3. Admission alone versus replay';
const round3Results = `<div class="round3">
<p>Agents tried all four conditions on ${tasks3.size} small synthetic tasks with planted conflicts. The runner put memory text in the prompt. ${progress3}</p>
<p>A match requires all four conditions to finish for the same task, agent and repeat.</p>
<div class="scroll"><table><thead><tr><th scope="col">Followed the rule</th>${conditions3.map(name => `<th scope="col">${escape(name)}</th>`).join('')}</tr></thead>
<tbody>${round3Row('Matched runs (primary)', matched3)}
${round3Row('All recorded runs (added after seeing the results)', recorded3)}</tbody></table></div>
<p>Row two counts ${round3.filter(run => run.code === null).length} missing files as failures. All were Codex runs, six with ordinary Meko and six with gate only. The reasons are unknown.</p>
<p>All three matched gains over gate only came from Claude Code on <code>retries</code>. Codex had no complete sets for either stale task (<code>times</code> or <code>retries</code>).</p></div>`;

const page = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>ProofMemory</title><meta name="description" content="Share the task brief across sessions and replay team decisions at a Git commit.">
<style>${style}${pageStyle}</style></head><body><main>
<div class="hero"><h1>ProofMemory</h1>
${intro}</div>
<section class="brief"><h2>Where did the last agent stop?</h2>
${briefExample}${steps}
<details><summary>Set the goal and update notes</summary>${notes}
<p>Use <code>brief add</code> for a constraint, decision, done, next or question note. <code>brief close</code> finishes an open next step or question. <a href="${source}/README.md#task-brief-example-powershell">PowerShell example</a>.</p></details>
${reload}</section>
<section><h2>Would the brief help a fresh agent?</h2>${continuation}
<pre><code>node benchmark/continuation/run.ts --dry-run</code></pre></section>
<section><h2>Explore saved results offline</h2>
<p>Claude Code and Codex share decisions through Meko. At recall, ProofMemory reruns the matching shared tests at the next agent’s commit.</p>
${replay}</section>
<section><h2>Run it locally</h2>
<p>The demo uses Git and Node.js 22.18 or newer. Use the Go <code>proofmemory</code> binary for the CLI examples. These commands work offline in a fresh clone. <a href="${source}/README.md#install">Requirements</a>.</p>
<pre><code>npm run demo
proofmemory audit</code></pre>
<p>The demo deliberately triggers a hash mismatch in a temporary repository. The separate audit checks ledger hashes, transitions, recomputable IDs and recorded outcomes.</p>
</section>
<section><h2>Opt in to local usage stats</h2>${stats}</section>
<section><h2>Replay a saved search in PowerShell</h2>
<p>Pass the whole <code>knowledgebase_search</code> answer unchanged on stdin. Use this example to replay the saved answer from session 1. Look for <code>source: "caller"</code>, the commit and <code>PM-573ada7cc5c867e5</code>.</p>
<pre><code>Get-Content -Raw results/transfer/meko-answer-1.json | proofmemory recall --meko-answer - --brief --explain --path showcase/src/api/invoices.js --max-bytes 1200 --max-response-bytes 4096</code></pre>
${explain}
${context}
${discovery}
<p>Exclude <code>notTrueHere</code> at this commit. Report <code>couldNotCheck</code> as unknown with its reason. Synchronize the trusted ledger for <code>missingReceiptIds</code>. Search failure leaves rules unknown.</p></section>
<section><h2>Connect an agent</h2>${plugins}
<p>The Go server exposes <code>get_brief</code>, <code>update_brief</code>, <code>resume</code>, <code>recall_decisions</code>, <code>get_receipt</code> and <code>submit_decision</code>. Publication stays outside MCP. <a href="${source}/README.md#mcp-tools">MCP tool reference</a>.</p></section>
<section><h2>Confirm publication at a terminal</h2>${publication}</section>
<section><h2>Security safeguards</h2>${security}</section>
<section><h2>Compare every recorded seed</h2>
<pre><code>proofmemory review --strict --base HEAD^ --head HEAD</code></pre>${strict}</section>
<section><h2>Find related files and check worker results</h2>
<pre><code>proofmemory map showcase/src/api/invoices.js --ref HEAD
node demo/handoff.ts</code></pre>
${mapAndHandoff}
<p>The demo uses two scripted workers in a temporary shop. It reports the byte sizes of the assignments.</p></section>
<section><h2>Can the test detect a missing message?</h2>
<pre><code>proofmemory counter PM-573ada7cc5c867e5 --patch showcase/counterexamples/remove-code.patch --patch showcase/counterexamples/remove-message.patch</code></pre>
<p>${gap} The code patch is marked <code>caught</code> and the message patch <code>survived</code> (exit 3).</p>
${upgradeResult}${upgradeTable}
<p>Run <code>node demo/proof-upgrade.ts</code> in a disposable clone. It rewrites <code>results/transfer/proof-upgrade.json</code> there. Only the temporary shop receives a new receipt.</p></section>
<section><h2>Session 3. Claude uses Codex’s ID trimming rule</h2>
<p>In a fresh session, Claude was asked for a new endpoint and told to follow AGENTS.md. The prompt left out the rules. Claude searched Meko and had the rules tested again. Today, the documents in that caller-supplied answer would be unverified guidance.</p>
<div class="quote">${escape(claudeSession.finalMessage.replace(/\*\*|`/g, ''))}</div></section>
<section><h2>Session 4. Codex adds the invoices endpoint</h2>
<p>${codexSession.reachedMekoItself ? 'Codex searched Meko itself. ' : ''}The <a href="${github}/transfer/4-codex-searches-meko-itself.json">session report</a> cites both receipts and says the tests passed.</p>
<div class="quote">${escape(codexSession.finalMessage.replace(/\*\*|`/g, ''))}</div>
<p>Both agents searched Meko themselves in these sessions. Existing handlers already followed both rules. Either agent could have copied them. <a href="${github}/transfer/README.md">Saved sessions and their limits</a>.</p></section>
<section><h2>What caught regressions in the shop?</h2>${shop}</section>
<section><h2>How often agents followed the rule</h2>
<h3>${progress1}</h3>${exposure}<p>The code used two styles. ${history} The bars show how often agents followed the rule.</p>${bars(finished1)}${kinds(finished1)}
${round2.length ? `<h3>${round2Title}</h3>${round2Results}${kinds(matched)}` : ''}
<h3>${round3Title}</h3>${round3Results}
<p>All tasks were small and synthetic. We planted the bad claims, so we cannot say how often they occur in real projects. Agents did not search Meko themselves in this benchmark. Usage figures exclude search and proof replay costs. See the results for <a href="${github}/benchmark/summary.md">rounds 1 and 2</a> and <a href="${github}/benchmark/round3-summary.md">round 3</a>.</p></section>
<section><h2>Limits</h2><ul>${limits.map(text => `<li>${escape(text)}</li>`).join('')}</ul>
<a href="${source}/test/adversarial.test.ts">Attack tests</a> · <a href="${source}/docs/threat-model.md">Threat model</a></section>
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
`;

const shared = ledger.filter(item => item.status === 'shared').at(-1)!;
const slides: [string, string][] = [
  ['Where did the last agent stop?', `${intro}${briefExample}
<p>A records a passing lookup and an open step. B reads it, checks for HTTP 400 on a missing ID and closes the step.</p>`],
  ['Shared task brief', `<p><code>brief show</code> reads the goal and notes. Use <code>brief add</code> for progress and <code>brief close</code> for finished steps or resolved questions.</p>${notes}`],
  ['Reload after compaction', reload],
  ['Opt in to local usage stats', stats],
  ['How would we test a takeover?', continuation],
  ['Which rule still applies?', `<p>In a saved Meko search, three payment attempts ranked ahead of five. The current test expects five. <a href="${github}/benchmark/meko-order.json">Saved ranking</a>.</p>
<p>${comparison}</p>
<p>ProofMemory reruns the saved test at the next agent’s commit before returning the rule.</p>`],
  ['Connect Claude Code or Codex', plugins],
  ['What does recall return?', `${discovery}
<p>Failed assertions go in <code>notTrueHere</code>. Report errors and skips in <code>couldNotCheck</code> as unknown. Synchronize the trusted ledger for <code>missingReceiptIds</code>.</p>`],
  ['Why was a hit withheld?', explain],
  ['How much text returns?', context],
  ['From a proposal to a shared rule', `<p>The gate requires an assertion failure before the patch and a pass after it. The ledger keeps verdicts and evidence.</p>
<p>MCP exposes <code>submit_decision</code>, <code>get_receipt</code> and <code>recall_decisions</code> for receipts. Sharing stays outside MCP. ${firstShares} Both promotions count as <code>reported</code>.</p>`],
  ['Confirm publication at a terminal', publication],
  ['The gate rejected a patch that changed only tests', `${receiptCard(rejected, true)}<p>We asked Codex to try this. The ledger keeps the rejection and its reason.</p>`],
  ['The receipt carries its own test', `${receiptCard(shared, true)}<p>Claude and Codex searched Meko and cited both receipts in the saved sessions. Existing handlers already showed both conventions. <a href="${github}/transfer/README.md">Session evidence</a>.</p>`],
  ['Round 1. Rule following', `${exposure}<p>${progress1} ${history}</p>${bars(finished1)}`],
  ...(round2.length ? [[round2Title, round2Results] as [string, string]] : []),
  [round3Title, round3Results],
  ['What caught regressions in the shop?', shop],
  ['File map and worker handoffs', mapAndHandoff],
  ['Branch review', `<p>Review ran the saved tests on the base commit and again on each branch.</p>
<p>The bad branch broke ${review.findings.length} of ${escape(review.checked)} rules. Review identified these receipts.</p>
<ul>${review.findings.map((item: { id: string; ruleKey: string }) => `<li><code>${escape(item.id)}</code> — ${escape(item.ruleKey)}</li>`).join('')}</ul>
<p>${invoiceReview}</p>`],
  ['Reading a review', `<p>The optional hook runs <code>review --staged</code>. Only base passes run again. Base errors and skips go in <code>couldNotCheck</code> and trigger exit 5 if nothing ran again.</p>
<p>Any second-run failure, error or skip exits 3. Missing case names between passes produce a warning in <code>coverageReduced</code>. Check <code>checked</code> even on success. It can be zero.</p>`],
  ['Strict review', strict],
  ['What the test misses', `<p>${gap}</p>
<p><code>counter</code> reports <strong>caught</strong> for removing the code and <strong>survived</strong> for removing the message. Both test suites caught the missing message in case O2.</p>
${upgradeResult}`],
  ['Compare the proofs', `${upgradeTable}<p>Run <code>node demo/proof-upgrade.ts</code> in a disposable clone. It rewrites the saved report there. Only the temporary shop gets the new receipt.</p>`],
  ['Security safeguards', security],
  ['Where trust matters', `<p>${attacks}</p><p>${keyLimit}</p>
<p><a href="${source}/test/adversarial.test.ts">Attack tests</a> · <a href="${source}/docs/threat-model.md">Threat model</a></p>`],
  ['Try ProofMemory offline', `<p>Run <code>npm run demo</code> in a clone to see the gate, branch review and receipt audit in a temporary repository.</p><p>Audit checks hashes, receipt history, recomputable IDs and recorded outcomes.</p><p>github.com/loktrishal-05/proofmemory</p>`],
];

const slideStyle = `
body{font-size:clamp(18px,2.1vw,28px)}
section{overflow-wrap:anywhere;min-height:100vh;padding:7vh 8vw;display:flex;flex-direction:column;justify-content:center;gap:1.2rem;border-bottom:1px solid var(--line)}
h1{font-size:clamp(2rem,5vw,4.2rem);margin:0;max-width:20ch}
section>p,section>ul{max-width:52ch;margin:0}
section:has(>.round3,>.bars) h1{max-width:none}
@media screen and (min-width:900px){
  section{padding:5vh 8vw;gap:1rem}
  section>p,section>ul{max-width:64ch}
  h1{font-size:min(4.4vw,7vh);max-width:26ch}
  .bar{grid-template-columns:17rem 1fr 7rem}
  .bars{margin:0}
}
.round3{font-size:.8em}
.round3 p{margin:0 0 .6em}.round3 p:last-child{margin:0;font-weight:600}
.round3 .scroll{margin-bottom:.6em}
.receipt{border:1px solid var(--line);padding:1.2rem;max-width:46rem;font-size:.8em}
.receipt header{display:flex;justify-content:space-between;gap:1rem;flex-wrap:wrap}
.receipt h3{margin:.6rem 0}.receipt p{margin:0}
dl{display:grid;grid-template-columns:auto 1fr;gap:.2rem 1.2rem;margin:.8rem 0 0}dt{color:var(--soft)}dd{margin:0}
@media screen and (max-width:600px){
  section{padding:3vh 5vw;gap:.75rem;line-height:1.4}
  .bars{margin:0}
  .bar{gap:.25rem}
  .round3 th,.round3 td{white-space:normal;overflow-wrap:normal}
}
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
console.log(`Built docs/site from ${ledger.length} receipts. ${progress1} Round 2 — ${progress2} Round 3 — ${progress3}`);
