// Runs the benchmark: node benchmark/run.ts --round 1 --repeats 3. It spends Claude and Codex usage.
// Finished runs are kept, so running it again only fills in what is missing. --report writes round 3 separately.
// Preview round 3 with node benchmark/run.ts --dry-run. Round 3 spending requires --round 3 --execute.
import { spawn } from 'node:child_process';
import { appendFileSync, existsSync, mkdtempSync, readFileSync, realpathSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { parseArgs } from 'node:util';
import { recall } from '../src/memory.ts';
import { git, mapLimit, runTests } from '../src/run.ts';
import { buildRepo, writeFiles } from './setup.ts';
import { tasks } from './tasks.ts';
import type { Task } from './tasks.ts';

const { values } = parseArgs({ options: {
  round: { type: 'string' }, repeats: { type: 'string' }, report: { type: 'boolean' },
  only: { type: 'string' }, agent: { type: 'string' }, 'dry-run': { type: 'boolean' }, execute: { type: 'boolean' },
} });
const dryRun = values['dry-run'];
const round = Number(values.round ?? (dryRun ? 3 : 1));
if (!Object.keys(values).length) {
  throw new Error('Choose --dry-run, --round 3 --execute or an explicit legacy round');
}
if (round === 3) {
  if (dryRun === values.execute || values.report || values.only || values.agent || (values.repeats ?? '3') !== '3') {
    throw new Error('Round 3 requires --dry-run or --execute and uses the full three-repeat protocol');
  }
} else if (dryRun || values.execute || ![1, 2].includes(round)) {
  throw new Error('Use --round 3 with --dry-run or --execute');
}

const results = new URL('../results/benchmark/', import.meta.url);
const round3File = new URL('round3.jsonl', results);
const runsFile = round === 3 ? round3File : new URL('runs.jsonl', results);
const order = JSON.parse(readFileSync(new URL('meko-order.json', results), 'utf8'));
const conditions = ['no memory', 'ordinary Meko', 'Meko + ProofMemory'] as const;
const round3Conditions = ['no memory', 'ordinary Meko', 'gate only', 'Meko + ProofMemory'] as const;
const round3Tasks = tasks.filter(task => task.other);
const agents = ['claude', 'codex'] as const;
const claudeModel = 'claude-sonnet-5-6';
const codexModel = 'gpt-6.2-sol';
const limitMs = 240_000;

type Condition = typeof round3Conditions[number];
type Agent = typeof agents[number];
type Run = {
  key: string; round?: number; task: string; kind: Task['kind']; condition: Condition; agent: Agent; repeat: number;
  finished: boolean; works: boolean; follows: boolean; seconds: number;
  inputTokens: number | null; outputTokens: number | null; code: string | null;
};

const commands: Record<Agent, string> = {
  claude: `claude -p --model ${claudeModel} --output-format json --strict-mcp-config --setting-sources "" --disable-slash-commands `
    + '--no-session-persistence --tools Read,Write,Edit,Glob,Grep --allowedTools Read,Write,Edit,Glob,Grep',
  // Without a named Windows sandbox, Codex refuses to write files there.
  codex: `codex exec --json --ephemeral --ignore-user-config -s workspace-write -c model=${codexModel} `
    + '-c model_reasoning_effort=low -c windows.sandbox=unelevated -',
};

function start(command: string, cwd: string, input: string) {
  return new Promise<{ code: number | null; output: string }>(resolve => {
    const child = spawn(command, { cwd, shell: true, stdio: ['pipe', 'pipe', 'ignore'] });
    let output = '';
    child.stdout.on('data', chunk => { output += chunk; });
    const timer = setTimeout(() => {
      if (process.platform === 'win32') {
        spawn('taskkill', ['/pid', String(child.pid), '/t', '/f']);
      } else {
        child.kill();
      }
    }, limitMs);
    child.on('close', code => {
      clearTimeout(timer);
      resolve({ code, output });
    });
    child.stdin.end(input);
  });
}

function usage(agent: Agent, output: string) {
  try {
    if (agent === 'claude') {
      const { usage: used } = JSON.parse(output);
      return [used.input_tokens + used.cache_read_input_tokens + used.cache_creation_input_tokens, used.output_tokens];
    }
    const last = output.split('\n').filter(line => line.includes('"turn.completed"')).at(-1)!;
    const { usage: used } = JSON.parse(last);
    return [used.input_tokens, used.output_tokens];
  } catch {
    return [null, null];
  }
}

function searchKeys(task: Task, condition: Condition): string[] {
  if (condition === 'no memory') return [];
  return (condition === 'ordinary Meko' ? order.ordinary : order.gated)[task.id];
}

async function memoryFor(repo: string, memories: Awaited<ReturnType<typeof buildRepo>>['memories'], task: Task, condition: Condition) {
  const text = (key: string, field: 'plain' | 'text') => memories.find(memory => memory.ruleKey === key)![field];
  const keys = searchKeys(task, condition);
  if (condition !== 'Meko + ProofMemory') {
    return keys.map(key => `- ${text(key, 'plain')}`).join('\n');
  }
  const answer = { results: keys.map(key => ({ chunk_text: text(key, 'text'), metadata_filters: { source: 'memory' } })) };
  const { rules, couldNotCheck, ignoredWithoutReceipt } = await recall(repo, answer, 'HEAD');
  if (round === 3 && (couldNotCheck.length || ignoredWithoutReceipt)) {
    throw new Error(`Incomplete recall for ${task.id}: ${JSON.stringify({ couldNotCheck, ignoredWithoutReceipt })}`);
  }
  return rules.map(rule => `- ${rule.claim} Reason: ${rule.reason}`).join('\n');
}

async function runOne(source: string, memory: string, job: Pick<Run, 'key' | 'round' | 'condition' | 'agent' | 'repeat'> & { task: Task }): Promise<Run> {
  const { task, agent } = job;
  const dir = realpathSync.native(mkdtempSync(join(tmpdir(), 'proofmemory-run-')));
  try {
    // A clone has the code and history, but not the ledger.
    await git(dir, ['clone', '--quiet', '--no-hardlinks', source, '.']);
    const prompt = `${task.prompt}\nFollow the team's current conventions. Only write that file.\n`
      + (memory ? `\nTeam memory found for this task:\n${memory}\n` : '');
    const began = Date.now();
    const { code, output } = await start(commands[agent], dir, prompt);
    const seconds = Math.round((Date.now() - began) / 1000);
    const [inputTokens, outputTokens] = usage(agent, output);
    const made = existsSync(join(dir, task.target)) ? readFileSync(join(dir, task.target), 'utf8') : null;
    const files = { 'test/hidden-works.test.js': task.works, 'test/hidden-follows.test.js': task.follows };
    writeFiles(dir, files);
    const [works, follows] = await Promise.all(Object.keys(files).map(file => runTests(dir, [file])));
    return {
      key: job.key, round: job.round, task: task.id, kind: task.kind, condition: job.condition, agent, repeat: job.repeat,
      finished: code === 0 && made !== null,
      works: works!.outcome === 'pass', follows: follows!.outcome === 'pass',
      seconds, inputTokens: inputTokens!, outputTokens: outputTokens!, code: made,
    };
  } finally {
    rmSync(dir, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
  }
}

function savedRuns(file = runsFile): Run[] {
  if (!existsSync(file)) {
    return [];
  }
  const lines = readFileSync(file, 'utf8').trim().split('\n').filter(Boolean);
  // A retry replaces the attempt that did not finish.
  return [...new Map<string, Run>(lines.map(line => JSON.parse(line)).map(run => [run.key, run])).values()];
}

function cell(list: Run[], field: 'works' | 'follows') {
  return list.length ? `${list.filter(run => run[field]).length}/${list.length}` : '—';
}

function performanceTable(runs: Run[], variants: readonly Condition[]) {
  const average = (list: Run[], field: 'seconds' | 'inputTokens' | 'outputTokens') => {
    const values = list.map(run => run[field]).filter(value => value !== null);
    return values.length ? String(Math.round(values.reduce((sum, value) => sum + value, 0) / values.length)) : 'not reported';
  };
  return [
    '| Condition | Code works | Seconds | Input tokens | Output tokens |', '|---|---|---|---|---|',
    ...variants.map(condition => {
      const list = runs.filter(run => run.condition === condition);
      return `| ${condition} | ${cell(list, 'works')} | ${average(list, 'seconds')} | ${average(list, 'inputTokens')} | ${average(list, 'outputTokens')} |`;
    }), '',
    'Seconds and tokens are averages per run. Input tokens include cached ones.', '',
  ];
}

function head(first: string, variants: readonly Condition[] = conditions) {
  return [`| ${first} | ${variants.join(' | ')} |`, `|---|${variants.map(() => '---').join('|')}|`];
}

function report() {
  const all = savedRuns();
  const isBad = (task: Task, key: string) => task.other?.ruleKey === key;
  const exposed = (list: 'ordinary' | 'gated') => tasks.filter(task => order[list][task.id].some((key: string) => isBad(task, key))).length;
  const given = JSON.parse(readFileSync(new URL('memory-given.json', results), 'utf8'));
  const stillExposed = tasks.filter(task => task.other && given[`${task.id}/Meko + ProofMemory`].includes(task.other.claim)).length;

  function section(round: number) {
    const planned = all.filter(run => (run.round ?? 1) === round);
    const runs = planned.filter(run => run.finished);
    if (runs.length === 0) {
      return [];
    }
    const group = (run: Run) => `${run.task}/${run.agent}/${run.repeat}`;
    const finished = conditions.map(condition => new Set(runs.filter(run => run.condition === condition).map(group)));
    const row = (name: string, fits: (run: Run) => boolean) =>
      `| ${name} | ${conditions.map(condition => cell(runs.filter(run => run.condition === condition && fits(run)), 'follows')).join(' | ')} |`;
    return [
      `${runs.length} of ${planned.length} saved runs finished. ${planned.length - runs.length} were unfinished.`, '',
      'Only finished runs count in the tables. A dash means no runs finished in that group.', '',
      'For a fair comparison in a partial round, the matched row includes only task, agent and repeat combinations that finished in all three conditions.', '',
      'Runs that followed the current team rule', '',
      ...head('Group'),
      row('**All**', () => true),
      row('Matched runs', run => finished.every(set => set.has(group(run)))),
      row('Memory has only the right rule', run => run.kind === 'clean'),
      row('Memory also has a wrong claim', run => run.kind === 'wrong claim'),
      row('Memory also has an outdated rule', run => run.kind === 'stale rule'),
      ...agents.map(agent => row(agent, run => run.agent === agent)),
      ...tasks.map(task => row(`Task: ${task.id}`, run => run.task === task.id)), '',
      ...performanceTable(runs, conditions),
    ];
  }

  const lines = [
    '# Benchmark results', '',
    'Written by `node benchmark/run.ts --report` from the files in this folder. Do not edit by hand.', '',
    '## Bad claims that reached the agent', '',
    `${tasks.filter(task => task.other).length} of the ${tasks.length} tasks had a planted wrong or outdated claim. This table counts tasks where the prompt included that claim. The gate-only column shows what would reach the agent without a re-test at recall.`, '',
    '| Ordinary Meko | Gate only, no re-test | Meko + ProofMemory |', '|---|---|---|',
    `| ${exposed('ordinary')}/${tasks.length} | ${exposed('gated')}/${tasks.length} | ${stillExposed}/${tasks.length} |`, '',
    '## Round 1: the code is split between two styles', '',
    ...section(1),
    '## Round 2: most of the code still has the old style', '',
    'This round was designed after seeing round 1, where agents often found the rule from the code alone. It adds two modules in the old style to each folder. Tasks, memories and checks are the same.', '',
    ...section(2),
    '## Limits', '',
    '- All tasks are synthetic and small. The wrong and outdated claims were planted on purpose, so this shows what happens when memory is bad, not how often it is.',
    '- The memories are in hosted Meko, and the order of search results is what Meko returned. The runner put that text in the prompt, so the agents did not call Meko themselves, and the token counts leave out the cost of searching.',
    `- Claude ran as ${claudeModel}. Codex ran as ${codexModel} with low reasoning effort.`,
    '- The agents could read the Git history, where the decided changes come last.',
    '- Three earlier Codex runs are left out. A wrong sandbox setting stopped Codex from writing any file, in all three conditions.',
    '- An unfinished run wrote no target file or ended with an error. Codex reached its usage limit during the benchmark. A later retry replaces an unfinished run, and runs.jsonl keeps both.',
    '- "Ordinary Meko" means every claim was shared without a check. A team that reviews its memory by hand could do better.',
  ];
  writeFileSync(new URL('summary.md', results), `${lines.join('\n')}\n`);
}

function reportRound3() {
  const saved = savedRuns(round3File);
  const runs = saved.filter(run => run.finished);
  const planned = round3Tasks.length * agents.length * 3 * round3Conditions.length;
  const groups = Map.groupBy(runs, run => `${run.task}/${run.agent}/${run.repeat}`);
  const matched = [...groups.values()].filter(group =>
    round3Conditions.every(condition => group.some(run => run.condition === condition)));
  const matchedRuns = matched.flat();
  const taskName = (task: Task) => task.kind === 'stale rule' ? `${task.id} (stale rule)` : task.id;
  const row = (name: string, value: (condition: Condition) => string) =>
    `| ${name} | ${round3Conditions.map(value).join(' | ')} |`;

  // In the fixed round 3 tree only the current rules survive replay, including unrelated hits.
  const current = tasks.map(task => task.rule);
  const claims = tasks.flatMap(task => task.other ? [task.rule, task.other] : [task.rule]);
  function exposure(task: Task, condition: Condition) {
    const available = condition === 'Meko + ProofMemory' ? current : claims;
    const hits = searchKeys(task, condition).map(key => available.find(rule => rule.ruleKey === key));
    return hits.some(rule => rule?.claim === task.other!.claim) ? 'yes' : 'no';
  }

  const follows = (name: string, list: Run[]) =>
    row(name, condition => cell(list.filter(run => run.condition === condition), 'follows'));
  function scores(label: string, list: Run[]) {
    return [
      ...head('Group', round3Conditions),
      follows(label, list),
      ...round3Tasks.map(task => follows(taskName(task), list.filter(run => run.task === task.id))),
      ...agents.map(agent => follows(agent, list.filter(run => run.agent === agent))),
      follows('Wrong claim', list.filter(run => run.kind === 'wrong claim')),
      follows('Stale rule', list.filter(run => run.kind === 'stale rule')),
    ];
  }

  const noFile = (name: string, list: Run[]) =>
    row(name, condition => String(list.filter(run => run.condition === condition && run.code === null).length));
  const recorded = saved.map(run => run.code === null ? { ...run, follows: false } : run);

  const lines = [
    '# Round 3 benchmark results', '',
    `**Round 3 is ${runs.length === planned ? 'complete' : 'incomplete'}.** ${runs.length} of ${planned} planned runs finished. `
      + `${planned - runs.length} are unfinished (${saved.length - runs.length} saved unfinished, ${planned - saved.length} not yet recorded).`, '',
    'A run finishes when the agent exits successfully and writes the target file. Only the last attempt for each key counts.', '',
    '## Exposure to the task’s own planted claim', '',
    'Each cell shows whether the prompt includes that claim. Ordinary Meko uses all ordinary hits in saved order. '
      + 'Gate only uses all gated hits, including stale rules. ProofMemory replays the gated proofs and keeps only current rules. '
      + 'Unrelated hits stay in order throughout.', '',
    ...head('Task', round3Conditions),
    ...round3Tasks.map(task => row(taskName(task), condition => exposure(task, condition))), '',
    '## Primary measure of rule-following in matched runs', '',
    'Fractions count passes of the hidden convention check. A match requires all four conditions to finish for the same task, agent and repeat. A dash means no eligible runs.', '',
    ...scores('Matched runs', matchedRuns), '',
    'For each match, ProofMemory wins if only it follows the rule, loses if only the other condition follows it, and ties if both pass or both fail.', '',
    '| Meko + ProofMemory vs | Wins | Ties | Losses |', '|---|---|---|---|',
    ...round3Conditions.filter(condition => condition !== 'Meko + ProofMemory').map(condition => {
      const passes = (group: Run[], variant: Condition) => group.find(run => run.condition === variant)!.follows;
      const wins = matched.filter(group => passes(group, 'Meko + ProofMemory') && !passes(group, condition)).length;
      const losses = matched.filter(group => !passes(group, 'Meko + ProofMemory') && passes(group, condition)).length;
      return `| ${condition} | ${wins} | ${matched.length - wins - losses} | ${losses} |`;
    }), '',
    '## Rule-following without matching', '',
    ...scores('All finished runs', runs),
    follows('Unmatched runs only', runs.filter(run => !matchedRuns.includes(run))), '',
    '## Functionality and usage across all finished runs', '',
    ...performanceTable(runs, round3Conditions),
    'Averages exclude missing values. Search and proof replay costs are excluded.', '',
    '## Limits and context', '',
    '- In round 1, ProofMemory showed no gain in rule-following over ordinary Meko. Both scored 48/48.',
    '- All five tasks are small and synthetic. The conflicts were planted, so the results cannot tell us how common bad memory is.',
    '- Each fresh clone has one initial commit and one example of each convention. The separate proof repository is removed after recall, before cloning. '
      + 'Task wording and file names may still favor one example, especially the checkout area in flags.',
    `- The protocol uses three repeats in shuffled job order with Claude (${claudeModel}) and Codex (${codexModel}, low reasoning effort).`, '',
    '## No target file and rule-following (added after seeing the results)', '',
    'The runner put memory text in the prompt for the memory conditions. It recorded whether the target file existed, '
      + 'but did not save what the agent said.', '',
    ...head('No target file', round3Conditions),
    noFile('Both agents', saved),
    ...agents.map(agent => noFile(agent, saved.filter(run => run.agent === agent))), '',
    'These fractions include every recorded run, using the last attempt per key. A missing target file counts as a failure to follow the rule. '
      + 'For files written, we use the hidden convention check.', '',
    ...head('Followed the rule', round3Conditions),
    follows('All recorded runs', recorded),
    ...agents.map(agent => follows(agent, recorded.filter(run => run.agent === agent))), '',
    'In one separate repeat of `retries` with ordinary Meko, Codex stopped to ask which of two conflicting notes to use. '
      + 'We do not know why the recorded runs without a target file stopped.',
  ];
  writeFileSync(new URL('round3-summary.md', results), `${lines.join('\n')}\n`);
}

if (!values.report) {
  const selected = round === 3 ? round3Tasks : tasks;
  const variants = round === 3 ? round3Conditions : conditions;
  const repeats = round === 3 ? 3 : Number(values.repeats ?? 1);
  const { repo, proofRepo, memories, removeProof, remove } = await buildRepo(round);
  try {
    const memory = new Map<string, string>();
    for (const task of selected) {
      for (const condition of variants) {
        const claims = await memoryFor(proofRepo, memories, task, condition);
        memory.set(`${task.id}/${condition}`, claims);
        if (dryRun) console.log(`${task.id}/${condition}\n${claims || '(none)'}`);
      }
    }
    if (round === 3) removeProof();
    else writeFileSync(new URL('memory-given.json', results), `${JSON.stringify(Object.fromEntries(memory), null, 1)}\n`);
    const done = new Set((dryRun ? [] : savedRuns()).filter(run => run.finished).map(run => run.key));
    const jobs = [];
    for (let repeat = 1; repeat <= repeats; repeat++) {
      for (const task of selected) {
        for (const condition of variants) {
          for (const agent of agents) {
            const key = [...(round === 1 ? [] : [`round ${round}`]), task.id, condition, agent, repeat].join('/');
            if (!done.has(key) && (!values.only || key.startsWith(values.only)) && (!values.agent || agent === values.agent)) {
              jobs.push({ key, round, task, condition, agent, repeat, place: Math.random() });
            }
          }
        }
      }
    }
    jobs.sort((a, b) => a.place - b.place);
    await mapLimit(jobs, async job => {
      // A dry run stops here: no clone and no agent.
      if (dryRun) return;
      const run = await runOne(repo, memory.get(`${job.task.id}/${job.condition}`)!, job);
      appendFileSync(runsFile, `${JSON.stringify(run)}\n`);
      console.log(run.key, run.finished ? '' : 'UNFINISHED', run.works ? 'works' : 'broken', run.follows ? 'follows' : 'differs', `${run.seconds}s`);
    }, 2);
    if (dryRun) console.log(`Planned jobs: ${jobs.length}`);
  } finally {
    remove();
  }
}
if (round !== 3) report();
if ((values.report || values.execute) && existsSync(round3File)) reportRound3();
