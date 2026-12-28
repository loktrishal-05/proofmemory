// Runs the benchmark: node benchmark/run.ts --round 1 --repeats 3. It spends Claude and Codex usage.
// Finished runs are kept, so running it again only fills in what is missing. --report only rewrites the summary.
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

const results = new URL('../results/benchmark/', import.meta.url);
const runsFile = new URL('runs.jsonl', results);
const order = JSON.parse(readFileSync(new URL('meko-order.json', results), 'utf8'));
const conditions = ['no memory', 'ordinary Meko', 'Meko + ProofMemory'] as const;
const agents = ['claude', 'codex'] as const;
const claudeModel = 'claude-sonnet-5-6';
const codexModel = 'gpt-6.2-sol';
const limitMs = 240_000;

type Condition = typeof conditions[number];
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

async function memoryFor(repo: string, memories: Awaited<ReturnType<typeof buildRepo>>['memories'], task: Task, condition: Condition) {
  if (condition === 'no memory') {
    return '';
  }
  const text = (key: string, field: 'plain' | 'text') => memories.find(memory => memory.ruleKey === key)![field];
  if (condition === 'ordinary Meko') {
    return order.ordinary[task.id].map((key: string) => `- ${text(key, 'plain')}`).join('\n');
  }
  const answer = { results: order.gated[task.id].map((key: string) => ({ chunk_text: text(key, 'text'), metadata_filters: { source: 'memory' } })) };
  const { rules } = await recall(repo, answer, 'HEAD');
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

function savedRuns(): Run[] {
  if (!existsSync(runsFile)) {
    return [];
  }
  const lines = readFileSync(runsFile, 'utf8').trim().split('\n').filter(Boolean);
  // A retry replaces the attempt that did not finish.
  return [...new Map<string, Run>(lines.map(line => JSON.parse(line)).map(run => [run.key, run])).values()];
}

function report() {
  const all = savedRuns();
  const cell = (list: Run[], field: 'works' | 'follows') => list.length ? `${list.filter(run => run[field]).length}/${list.length}` : '—';
  const average = (list: Run[], field: 'seconds' | 'inputTokens' | 'outputTokens') => {
    const values = list.map(run => run[field]).filter(value => value !== null);
    return values.length ? String(Math.round(values.reduce((sum, value) => sum + value, 0) / values.length)) : 'not reported';
  };
  const head = (first: string) => [`| ${first} | ${conditions.join(' | ')} |`, `|---|${conditions.map(() => '---').join('|')}|`];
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
      '| Condition | Code works | Seconds | Input tokens | Output tokens |', '|---|---|---|---|---|',
      ...conditions.map(condition => {
        const list = runs.filter(run => run.condition === condition);
        return `| ${condition} | ${cell(list, 'works')} | ${average(list, 'seconds')} | ${average(list, 'inputTokens')} | ${average(list, 'outputTokens')} |`;
      }), '',
      'Seconds and tokens are averages per run. Input tokens include cached ones.', '',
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

const { values } = parseArgs({ options: { round: { type: 'string', default: '1' }, repeats: { type: 'string', default: '1' }, report: { type: 'boolean' }, only: { type: 'string' }, agent: { type: 'string' } } });
if (!values.report) {
  const round = Number(values.round);
  const { repo, memories, remove } = await buildRepo(round);
  try {
    const memory = new Map<string, string>();
    for (const task of tasks) {
      for (const condition of conditions) {
        memory.set(`${task.id}/${condition}`, await memoryFor(repo, memories, task, condition));
      }
    }
    writeFileSync(new URL('memory-given.json', results), `${JSON.stringify(Object.fromEntries(memory), null, 1)}\n`);
    const done = new Set(savedRuns().filter(run => run.finished).map(run => run.key));
    const jobs = [];
    for (let repeat = 1; repeat <= Number(values.repeats); repeat++) {
      for (const task of tasks) {
        for (const condition of conditions) {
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
      const run = await runOne(repo, memory.get(`${job.task.id}/${job.condition}`)!, job);
      appendFileSync(runsFile, `${JSON.stringify(run)}\n`);
      console.log(run.key, run.finished ? '' : 'UNFINISHED', run.works ? 'works' : 'broken', run.follows ? 'follows' : 'differs', `${run.seconds}s`);
    }, 2);
  } finally {
    remove();
  }
}
report();
