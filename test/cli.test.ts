import assert from 'node:assert/strict';
import { execFile, spawn } from 'node:child_process';
import { appendFileSync, readFileSync, writeFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { createInterface } from 'node:readline';
import { after, before, test } from 'node:test';
import { createShop, decide, goodChange } from '../demo/fixture.ts';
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
