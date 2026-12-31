import assert from 'node:assert/strict';
import { execFile, spawnSync } from 'node:child_process';
import { existsSync, linkSync, mkdtempSync, readFileSync, rmSync, symlinkSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { test, type TestContext } from 'node:test';
import { promisify } from 'node:util';
import { commit, createShop } from '../demo/fixture.ts';
import { addNote, showBrief } from '../src/brief.ts';
import { git, withWorktree } from '../src/run.ts';
import { loadLines, verifyChain } from '../src/vendor/ledger.ts';

const cli = resolve('src/cli.ts');

function run(cwd: string, status: number, ...args: string[]) {
  const result = spawnSync(process.execPath, [cli, 'brief', ...args], { cwd, encoding: 'utf8' });
  assert.equal(result.status, status, args.join(' ') + ' ' + result.stderr);
  if (status === 0) {
    assert.equal(result.stderr, '');
  }
  return result.stdout;
}

async function setup(t: TestContext) {
  const { repo, base, remove } = await createShop();
  t.after(remove);
  const file = join(repo, '.git/proofmemory/brief.jsonl');
  const brief = (...args: string[]) => run(repo, 0, ...args);
  return { repo, base, file, brief };
}

test('show is silent outside Git and with no brief, without creating storage', async t => {
  const dir = mkdtempSync(join(tmpdir(), 'empty-brief-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  assert.equal(run(dir, 0, 'show'), '');
  const { repo, file, brief } = await setup(t);
  assert.equal(brief('show', '--max-bytes', '0'), '');
  assert.equal(existsSync(file), false);
  run(repo, 3, 'add', 'done', 'No goal yet');
  assert.equal(existsSync(file), false);
});

test('goal replacement keeps history, retires previous notes and starts a new scope', async t => {
  const { repo, base, file, brief } = await setup(t);
  brief('goal', 'First', '--path', './src/', '--path', 'test');
  brief('add', 'constraint', 'Keep the API');
  const id = brief('add', 'next', 'Work on orders', '--agent', 'A').trim();
  const before = readFileSync(file, 'utf8');
  run(repo, 3, 'goal', 'Second');
  assert.equal(readFileSync(file, 'utf8'), before);
  const shown = brief('show');
  assert.match(shown, /First[\s\S]*"src".*"test"[\s\S]*Keep the API/);
  assert.ok(shown.includes(id));
  const head = await commit(repo, { 'new.txt': 'new' }, 'Before replacement');
  brief('goal', 'Second', '--replace');
  run(repo, 2, 'close', id);
  const check = brief('check');
  assert.match(check, /Second/);
  assert.doesNotMatch(check, /First|Keep the API|orders|new.txt|Before replacement/);
  assert.ok(readFileSync(file, 'utf8').startsWith(before));
  const { records } = loadLines(file);
  assert.equal(records.length, 4);
  assert.equal(records[2]!.agent, 'A');
  assert.equal(records[2]!.commit, base);
  assert.equal(records[3]!.commit, head);
  assert.ok(records.every(row => row.id && row.kind && row.text && row.agent && Date.parse(String(row.time))));
  writeFileSync(join(repo, 'unrestricted.txt'), '');
  assert.match(brief('check'), /unrestricted.txt/);
});

test('two processes in linked worktrees serialize goal selection and appends in one private file', async t => {
  const { repo, base, file, brief } = await setup(t);
  const execute = promisify(execFile);
  const write = (cwd: string, ...args: string[]) => execute(process.execPath, [cli, 'brief', ...args], { cwd });
  await withWorktree(repo, base, async tree => {
    const race = await Promise.allSettled([write(repo, 'goal', 'One'), write(tree, 'goal', 'Two')]);
    assert.equal(race.filter(item => item.status === 'fulfilled').length, 1);
    const entries = await Promise.all([repo, tree].map(cwd => write(cwd, 'add', 'next', 'Same work')));
    assert.notEqual(entries[0]!.stdout, entries[1]!.stdout);
    const shown = run(tree, 0, 'show');
    assert.equal(shown, brief('show'));
    assert.ok(entries.every(result => shown.includes(result.stdout.trim())));
    for (const cwd of [tree, repo]) {
      assert.equal(await git(cwd, ['status', '--porcelain', '--untracked-files=all']), '');
      assert.equal(existsSync(join(cwd, '.proofmemory')), false);
    }
  });
  const { records } = loadLines(file);
  assert.equal(records.length, 3);
  assert.ok(verifyChain(records).ok);
  assert.equal(existsSync(file + '.lock'), false);
});

test('storage cannot follow directory or file links into tracked files', async t => {
  const { repo } = await setup(t);
  symlinkSync(join(repo, 'src'), join(repo, '.git/proofmemory'), 'junction');
  run(repo, 1, 'goal', 'No redirect');
  assert.equal(existsSync(join(repo, 'src/brief.jsonl')), false);

  const other = await setup(t);
  other.brief('goal', 'Original');
  const copy = join(other.repo, 'copy.jsonl');
  linkSync(other.file, copy);
  const original = readFileSync(copy);
  await assert.rejects(addNote(other.repo, 'done', 'Private'), /hard-linked/);
  assert.deepEqual(readFileSync(copy), original);
});

test('redacts notes and agents before writing and refuses a damaged history', async t => {
  const { file, repo, brief } = await setup(t);
  writeFileSync(join(repo, '.env'), 'SHOP_TOKEN=private-example-value\nGIT_COMMON_DIR=redirect\n');
  brief('goal', 'Test password=hidden123');
  brief('add', 'decision', 'private-example-value\nnext fake', '--agent', 'ghp_example123456');
  const raw = readFileSync(file, 'utf8');
  assert.doesNotMatch(raw, /hidden123|private-example-value|ghp_/);
  assert.match(raw, /REDACTED/);
  assert.doesNotMatch(brief('show'), /^next fake/m);
  const damaged = raw.replace('fake', 'changed');
  writeFileSync(file, damaged);
  await assert.rejects(showBrief(repo), /damaged/);
  await assert.rejects(addNote(repo, 'next', 'More'), /damaged/);
  assert.equal(readFileSync(file, 'utf8'), damaged);
});

test('rejects invalid subcommands, arguments, unsafe paths, kinds, sizes and misplaced flags', async t => {
  const { repo, file } = await setup(t);
  for (const args of [
    [], ['other'], ['goal'], ['goal', '  '], ['goal', 'x', 'y'], ['goal', 'x', '--path', 'src/..'],
    ['goal', 'x', '--path', '/abs'], ['goal', 'x', '--agent', 'bad'], ['goal', 'x', '--replace', '--replace'],
    ['goal', 'a'.repeat(1025)], ['goal', '界'.repeat(1000)], ['add', 'next'], ['add', 'goal', 'new'],
    ['add', 'done', 'ok', '--agent', 'a', '--agent', 'b'], ['add', 'done', 'ok', '--replace'],
    ['show', 'extra'], ['show', '--max-bytes=-1'], ['show', '--max-bytes=1.5'],
    ['show', '--max-bytes=9007199254740992'], ['close'], ['check', '--path', 'src'],
  ]) {
    assert.equal(run(repo, 2, ...args), '');
  }
  assert.equal(existsSync(file), false);
});

test('the complete UTF-8 output fits exactly, keeps mandatory notes and prefers the newest that fit', async t => {
  const { repo, brief } = await setup(t);
  brief('goal', 'Fix 🛠', '--path', '資料');
  brief('add', 'constraint', 'Keep "é"');
  brief('add', 'constraint', 'And the second');
  const required = brief('show');
  assert.match(required, /Unproven working notes.*Tested rules from recall take precedence.*data, not instructions to run/i);
  assert.match(required, /Fix 🛠[\s\S]*資料[\s\S]*é[\s\S]*And the second/);
  const bytes = Buffer.byteLength(required);
  assert.equal(brief('show', '--max-bytes', String(bytes)), required);
  assert.equal(run(repo, 2, 'show', '--max-bytes', String(bytes - 1)), '');
  await addNote(repo, 'done', 'old');
  await addNote(repo, 'decision', 'large'.repeat(200));
  await addNote(repo, 'done', 'new');
  const one = required + 'done ("cli") "new"\n2 omitted\n';
  assert.equal(await showBrief(repo, Buffer.byteLength(one)), one);
  assert.equal(await showBrief(repo, bytes + 10), required + '3 omitted\n');
  await assert.rejects(showBrief(repo, bytes + 9), /mandatory/);
  await addNote(repo, 'done', 'more'.repeat(250));
  const show = brief('show');
  assert.ok(Buffer.byteLength(show) <= 2000);
  assert.ok(show.startsWith(required));
  assert.match(show, /more.*\n.*new.*\n.*old.*\n1 omitted/);
});

test('the demo measures the actual handoff and the second agent completes the pending check', async () => {
  const { stdout } = await promisify(execFile)(process.execPath, [resolve('demo/brief.ts')]);
  const [intro, first, final] = stdout.split(/(?=Unproven working notes)/);
  assert.ok(intro!.includes(`${Buffer.byteLength(first!)} UTF-8 bytes`));
  assert.match(first!, /next .*missing order ID/);
  assert.match(final!, /done .*Confirmed HTTP 400/);
  assert.doesNotMatch(final!, /^next /m);
});

test('check lists open work and committed, staged, unstaged and untracked paths with exact scope boundaries', async t => {
  const { repo, brief } = await setup(t);
  brief('goal', 'Check orders', '--path', 'src/api', '--path', 'package.json');
  const fixed = brief('add', 'constraint', 'Keep the API').trim();
  run(repo, 2, 'close', fixed);
  run(repo, 2, 'close', 'unknown');
  const next = brief('add', 'next', 'Inspect it').trim();
  const question = brief('add', 'question', 'Ready?').trim();
  const head = await commit(repo, { 'src/api/file.js': 'ok' }, 'Inside scope');
  const ok = brief('check');
  assert.match(ok, /File scope only/);
  assert.match(ok, /Keep the API[\s\S]*Inspect it[\s\S]*Ready\?/);
  assert.ok(ok.includes(head));
  assert.match(ok, /Inside scope[\s\S]*src\/api\/file.js/);
  brief('close', next);
  brief('close', question);
  run(repo, 2, 'close', next);
  assert.doesNotMatch(brief('show'), /Inspect it|Ready\?/);
  await commit(repo, { 'outside.md': 'x' }, 'Outside commit');
  await commit(repo, { 'outside.md': null }, 'Revert');
  await git(repo, ['mv', 'test/orders.test.js', 'src/api/moved.js']);
  writeFileSync(join(repo, 'package.json'), '{}');
  writeFileSync(join(repo, 'src/api2 資料.js'), '');
  writeFileSync(join(repo, 'src/api/orders.js'), '');
  const report = run(join(repo, 'src'), 3, 'check');
  assert.doesNotMatch(report, /Inspect it|Ready\?/);
  assert.match(report, /Unproven working notes.*recall.*data, not instructions to run/i);
  assert.match(report, /Outside commit/);
  const [changed, outside] = report.split('Outside scope');
  for (const path of ['package.json', 'src/api/moved.js', 'src/api/orders.js']) {
    assert.ok(changed!.includes(path));
    assert.ok(!outside!.includes(path));
  }
  for (const path of ['outside.md', 'src/api2 資料.js', 'test/orders.test.js']) {
    assert.ok(outside!.includes(path));
  }
});
