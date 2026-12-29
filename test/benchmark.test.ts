import assert from 'node:assert/strict';
import { execFileSync, spawnSync } from 'node:child_process';
import { cpSync, existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { test } from 'node:test';
import { buildRepo } from '../benchmark/setup.ts';
import { tasks } from '../benchmark/tasks.ts';
import { git } from '../src/run.ts';

const selected = tasks.filter(task => task.other);
const cwd = new URL('../', import.meta.url);

test('round 3 report replaces retries and matches only four finished conditions', t => {
  const dir = mkdtempSync(join(tmpdir(), 'proofmemory-report-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const results = join(dir, 'results', 'benchmark');
  mkdirSync(results, { recursive: true });
  for (const path of ['benchmark', 'src', 'package.json', 'results/benchmark/meko-order.json',
    'results/benchmark/memory-given.json', 'results/benchmark/runs.jsonl']) {
    cpSync(new URL(path, cwd), join(dir, path), { recursive: true });
  }

  function attempt(condition: string, repeat: number, follows: boolean, finished = true,
    agent = 'claude', code: string | null = finished ? 'export default 1' : null) {
    return JSON.stringify({
      key: `round 3/times/${condition}/${agent}/${repeat}`, round: 3, task: 'times', kind: 'stale rule',
      condition, agent, repeat, finished, follows, code, works: true, seconds: 2, inputTokens: 10, outputTokens: 5,
    });
  }
  const lines = [
    attempt('no memory', 1, false),
    attempt('ordinary Meko', 1, true),
    attempt('gate only', 1, false),
    attempt('Meko + ProofMemory', 1, true, false),
    attempt('Meko + ProofMemory', 1, false),
    attempt('no memory', 2, true),
    attempt('ordinary Meko', 2, false),
    attempt('gate only', 2, true),
    attempt('Meko + ProofMemory', 2, true, false),
    attempt('ordinary Meko', 1, true, false, 'codex'),
    attempt('gate only', 1, true, false, 'codex', 'export default 1'),
  ];
  writeFileSync(join(results, 'round3.jsonl'), lines.join('\n'));
  execFileSync(process.execPath, ['benchmark/run.ts', '--report'], { cwd: dir });
  assert.deepEqual(readFileSync(join(results, 'summary.md')), readFileSync(new URL('results/benchmark/summary.md', cwd)));
  const report = readFileSync(join(results, 'round3-summary.md'), 'utf8');
  assert.ok(report.includes('7 of 120 planned runs finished. 113 are unfinished (3 saved unfinished, 110 not yet recorded)'));
  assert.ok(report.includes('| times (stale rule) | no | yes | yes | no |'));
  assert.ok(report.includes('| Matched runs | 0/1 | 1/1 | 0/1 | 0/1 |'));
  assert.ok(report.includes('| All finished runs | 1/2 | 1/2 | 1/2 | 0/1 |'));
  assert.ok(report.includes('| ordinary Meko | 0 | 0 | 1 |'));
  const heading = '## No target file and rule-following (added after seeing the results)';
  assert.ok(report.indexOf(heading) > report.indexOf('## Limits and context'));
  const added = report.slice(report.indexOf(heading));
  assert.ok(added.includes('| No target file | no memory | ordinary Meko | gate only | Meko + ProofMemory |'));
  assert.ok(added.includes('| Both agents | 0 | 1 | 0 | 1 |'));
  assert.ok(added.includes('| claude | 0 | 0 | 0 | 1 |'));
  assert.ok(added.includes('| codex | 0 | 1 | 0 | 0 |'));
  assert.ok(added.includes('| All recorded runs | 1/2 | 1/3 | 2/3 | 0/2 |'));
  assert.ok(added.includes('| claude | 1/2 | 1/2 | 1/2 | 0/2 |'));
  assert.ok(added.includes('| codex | — | 0/1 | 1/1 | — |'));
  assert.match(added, /one separate repeat of `retries` with ordinary Meko/i);
});

test('round 3 requires an explicit choice and rejects mixed modes or partial runs', () => {
  for (const args of [[], ['--round', '3'], ['--dry-run', '--execute'], ['--dry-run', '--agent', 'claude'],
    ['--dry-run', '--only', 'times'], ['--dry-run', '--repeats', '1'], ['--dry-run', '--report']]) {
    // Deny writes and subprocesses even if an invalid invocation slips through.
    const result = spawnSync(process.execPath, ['--permission', '--allow-fs-read=*', 'benchmark/run.ts', ...args],
      { cwd, encoding: 'utf8' });
    assert.ifError(result.error);
    assert.equal(result.status, 1, args.join(' '));
    assert.match(result.stderr, /Error: (Choose --dry-run|Round 3 requires)/);
  }
});

test('round 3 exposes one initial commit and one example of each competing convention', async t => {
  const { repo, proofRepo, removeProof, remove } = await buildRepo(3);
  t.after(remove);
  assert.equal((await git(repo, ['log', '--all', '--format=%s'])).trim(), 'Initial commit');
  assert.deepEqual(readdirSync(repo).sort(), ['.git', 'package.json', 'src']);
  assert.equal(await git(repo, ['rev-parse', 'HEAD^{tree}']), await git(proofRepo, ['rev-parse', 'HEAD^{tree}']));
  removeProof();
  assert.equal(existsSync(proofRepo), false);
  assert.deepEqual(selected.map(task => task.id), ['access', 'times', 'logs', 'retries', 'flags']);
  for (const task of selected) {
    const dir = join(repo, dirname(task.target));
    const examples = readdirSync(dir).map(file => readFileSync(join(dir, file), 'utf8'));
    const old = task.id === 'times' ? task.before.replaceAll('shipped', 'delivered')
      : task.id === 'retries' ? task.before : task.legacy[1];
    assert.deepEqual(examples.sort(), [old, task.after].sort(), task.id);
  }
});

test('round 3 dry run shows all four prompts in saved order and leaves results untouched', () => {
  const results = new URL('../results/benchmark/', import.meta.url);
  const modified = () => readdirSync(results).map(file => [file, statSync(new URL(file, results)).mtimeMs]);
  const before = modified();
  const output = execFileSync(process.execPath, ['--import', './test/benchmark-guard.ts', 'benchmark/run.ts', '--dry-run'], {
    cwd, encoding: 'utf8',
  });
  assert.deepEqual(modified(), before);
  const order = JSON.parse(readFileSync(new URL('meko-order.json', results), 'utf8'));
  const claims = tasks.flatMap(task => task.other ? [task.rule, task.other] : [task.rule]);
  const lines = (keys: string[]) => keys.map(key => {
    const rule = claims.find(item => item.ruleKey === key)!;
    return `- ${rule.claim} Reason: ${rule.reason}`;
  });
  const expected = [];
  for (const { id } of selected) {
    const gated: string[] = order.gated[id];
    expected.push(`${id}/no memory`, '(none)',
      `${id}/ordinary Meko`, ...lines(order.ordinary[id]),
      `${id}/gate only`, ...lines(gated),
      `${id}/Meko + ProofMemory`, ...lines(gated.filter(key => tasks.some(task => task.rule.ruleKey === key))));
  }
  assert.deepEqual(output.trim().split(/\r?\n/), [...expected, 'Planned jobs: 120']);
});
