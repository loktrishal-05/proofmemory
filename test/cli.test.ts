import assert from 'node:assert/strict';
import { execFile, spawn, spawnSync } from 'node:child_process';
import { appendFileSync, readFileSync, writeFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { createInterface } from 'node:readline';
import { after, before, test } from 'node:test';
import { commit, createShop, decide, goodChange, newStyleHandler, oldStyleHandler } from '../demo/fixture.ts';
import { submit } from '../src/gate.ts';
import { git, resolveCommit } from '../src/run.ts';
import { audit, ledgerPath, receipts, record } from '../src/store.ts';

const cli = resolve('src/cli.ts');
let shop: Awaited<ReturnType<typeof createShop>>;

before(async () => {
  shop = await createShop();
});

after(() => shop.remove());

function environment() {
  const { MEKO_API_KEY, MEKO_DATAPACK_ID, ...env } = process.env;
  return env;
}

function run(...args: string[]) {
  return new Promise<{ code: number; stdout: string; stderr: string }>(done => {
    execFile(process.execPath, [cli, ...args], { cwd: shop.repo, env: environment() }, (error, stdout, stderr) => {
      done({ code: Number(error?.code ?? 0), stdout, stderr });
    });
  });
}

test('commands use the documented exit codes', async () => {
  const good = join(shop.repo, 'good.json');
  writeFileSync(good, JSON.stringify(await decide(shop.repo, shop.base, goodChange)));
  const submitted = await run('submit', '--file', good);
  assert.equal(submitted.code, 0, submitted.stderr);
  const { id } = JSON.parse(submitted.stdout);

  const [noConfirm, share, recall, audited, missing, unknown, doctor] = await Promise.all([
    run('share', id),
    run('share', id, '--yes'),
    run('recall', '--query', 'errors'),
    run('audit'),
    run('submit'),
    run('nonsense'),
    run('doctor'),
  ]);
  assert.equal(noConfirm.code, 2);
  assert.match(noConfirm.stdout, /readdirSync/, 'the human sees the test before sharing');
  assert.equal(share.code, 4);
  assert.equal(recall.code, 4);
  assert.equal(audited.code, 0);
  assert.equal(missing.code, 2);
  assert.equal(unknown.code, 2);
  assert.equal(doctor.code, 4);
  assert.equal(JSON.parse(doctor.stdout).testLimits, 'ok');
});

test('staged review and the pre-commit hook check the index despite conflicting unstaged edits', async () => {
  const { repo, base } = shop;
  const receipt = await submit(repo, await decide(repo, base, goodChange));
  assert.equal(receipt.verdict, 'verified', receipt.detail);
  const head = await commit(repo, goodChange, 'Use coded errors');
  const file = 'src/api/refunds.js';
  const refunds = join(repo, file);
  const index = join(repo, '.git', 'index');
  writeFileSync(refunds, newStyleHandler[file]!);
  await git(repo, ['add', file]);
  writeFileSync(refunds, oldStyleHandler[file]!);
  const allowed = await run('review', '--staged');
  assert.equal(allowed.code, 0, allowed.stderr);
  assert.equal(JSON.parse(allowed.stdout).checked, 1);
  assert.equal(readFileSync(refunds, 'utf8'), oldStyleHandler[file]);

  await git(repo, ['add', file]);
  writeFileSync(refunds, newStyleHandler[file]!);
  const before = readFileSync(index);
  const blocked = await run('review', '--staged');
  assert.equal(blocked.code, 3, blocked.stderr);
  assert.equal(JSON.parse(blocked.stdout).findings[0].id, receipt.id);
  assert.deepEqual(readFileSync(index), before);
  assert.equal(readFileSync(refunds, 'utf8'), newStyleHandler[file]);
  assert.equal(await resolveCommit(repo, 'HEAD'), head);

  await git(repo, ['config', 'core.hooksPath', 'team hooks']);
  const installed = await run('hook', 'install');
  assert.equal(installed.code, 0, installed.stderr);
  const attempt = spawnSync('git', ['commit', '-m', 'Break refunds'], { cwd: repo, encoding: 'utf8' });
  assert.equal(attempt.status, 1, attempt.stderr);
  assert.match(attempt.stderr, /refunds\.js must return/);
  assert.equal(await resolveCommit(repo, 'HEAD'), head);

  // A path-limited commit gives the hook a different index containing the fix.
  const fixed = spawnSync('git', ['commit', '-m', 'Fix refunds', '--only', file], { cwd: repo, encoding: 'utf8' });
  assert.equal(fixed.status, 0, fixed.stderr);
  assert.equal(await git(repo, ['show', `HEAD:${file}`]), newStyleHandler[file]);
});

test('hook install leaves an existing pre-commit hook intact', async () => {
  await git(shop.repo, ['config', 'core.hooksPath', '.git/hooks']);
  const hook = join(shop.repo, '.git', 'hooks', 'pre-commit');
  const original = '#!/bin/sh\necho existing\n';
  writeFileSync(hook, original);
  const install = await run('hook', 'install');
  assert.equal(install.code, 2);
  assert.match(install.stderr, /already exists/);
  assert.match(install.stderr, /review --staged/);
  assert.equal(readFileSync(hook, 'utf8'), original);
});

test('the MCP server offers no way to share', async () => {
  const child = spawn(process.execPath, [cli, 'mcp'], { cwd: shop.repo, env: environment(), stdio: ['pipe', 'pipe', 'inherit'] });
  const lines = createInterface({ input: child.stdout })[Symbol.asyncIterator]();
  const ask = async (message: object) => {
    child.stdin.write(`${JSON.stringify({ jsonrpc: '2.0', id: 1, ...message })}\n`);
    return JSON.parse((await lines.next()).value!);
  };
  try {
    const start = await ask({ method: 'initialize', params: { protocolVersion: '2025-06-18' } });
    assert.equal(start.result.serverInfo.name, 'proofmemory');
    child.stdin.write('{"jsonrpc":"2.0","method":"notifications/initialized"}\n');
    const { result } = await ask({ method: 'tools/list' });
    assert.deepEqual(result.tools.map((tool: { name: string }) => tool.name), ['submit_decision', 'recall_decisions', 'get_receipt']);
    const bad = await ask({ method: 'tools/call', params: { name: 'submit_decision', arguments: { claim: 'x' } } });
    assert.equal(bad.result.isError, true);
    const recall = await ask({ method: 'tools/call', params: { name: 'recall_decisions', arguments: { query: 'x' } } });
    assert.match(recall.result.content[0].text, /MEKO_API_KEY/);
    assert.equal((await ask({ method: 'nope' })).error.code, -32601);
  } finally {
    child.kill();
  }
});

test('a complete revocation missing its newline blocks reads and appends', async t => {
  const other = await createShop();
  t.after(other.remove);
  const file = ledgerPath(other.repo);
  record(other.repo, { type: 'receipt', id: 'r1', verdict: 'verified' });
  record(other.repo, { type: 'revoked', receiptId: 'r1' });
  const unterminated = readFileSync(file, 'utf8').slice(0, -1);
  writeFileSync(file, unterminated);
  assert.throws(() => receipts(other.repo), /newline/);
  assert.throws(() => record(other.repo, { type: 'note' }), /newline/);
  assert.equal(readFileSync(file, 'utf8'), unterminated);
});

test('the ledger survives a torn last line and parallel writers, and shows edits', async () => {
  const other = await createShop();
  try {
    record(other.repo, { type: 'note', n: 0 });
    appendFileSync(ledgerPath(other.repo), '{"type":"no');
    const script = `import { record } from ${JSON.stringify(new URL('../src/store.ts', import.meta.url).href)};
      for (let n = 0; n < 10; n++) record(process.argv[1], { type: 'note', n });`;
    const writers = Array.from({ length: 4 }, () => new Promise<void>((done, fail) => {
      execFile(process.execPath, ['--input-type=module', '-e', script, other.repo], error => (error ? fail(error) : done()));
    }));
    await Promise.all(writers);
    const result = audit(other.repo);
    assert.equal(result.ok, true, result.reason);
    assert.equal(result.records.length, 41);
    const file = ledgerPath(other.repo);
    writeFileSync(file, readFileSync(file, 'utf8').replace('"n":5', '"n":6'));
    assert.equal(audit(other.repo).ok, false);
  } finally {
    other.remove();
  }
});
