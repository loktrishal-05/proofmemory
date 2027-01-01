import assert from 'node:assert/strict';
import { execFile, spawn, spawnSync } from 'node:child_process';
import { once } from 'node:events';
import { appendFileSync, readFileSync, writeFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { createInterface } from 'node:readline';
import { after, before, test } from 'node:test';
import { commit, createShop, decide, goodChange, newStyleHandler, oldStyleHandler } from '../demo/fixture.ts';
import { submit } from '../src/gate.ts';
import { revoke } from '../src/memory.ts';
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

test('commands reject misplaced options, extra arguments and duplicate single values', async () => {
  for (const args of [
    ['list', 'extra'], ['audit', '--staged'], ['doctor', '--ref', 'HEAD'],
    ['review', '--base', 'HEAD', '--head', 'missing', '--head', 'HEAD'],
    ['review', '--base', 'missing', '--base', 'HEAD', '--head', 'HEAD'],
    ['review', '--strict', '--staged'],
    ['counter', 'r', '--patch', 'good', '--patch='], ['map', 'src/api/orders.js', '--ref='],
    ['revoke', 'r', '--reason', '  '],
    ['handoff', 'bogus', '--file', 'absent.json'],
  ]) {
    const result = await run(...args);
    assert.equal(result.code, 2, args.join(' '));
    assert.equal(result.stdout, '');
  }
});

test('an empty ledger still requires real revisions for review, doctor and recall', async () => {
  for (const args of [
    ['review', '--base', 'HEAD', '--head', 'absent'],
    ['review', '--base', 'absent', '--head', 'HEAD'],
    ['doctor', '--rules', '--ref', 'absent'],
    ['recall', '--meko-answer', '-', '--ref', 'absent'],
  ]) {
    const result = spawnSync(process.execPath, [cli, ...args], {
      cwd: shop.repo, input: '{"results":[]}', encoding: 'utf8',
    });
    assert.notEqual(result.status, 0, args.join(' '));
    assert.equal(result.stdout, '');
    assert.match(result.stderr, /absent/);
  }
});

test('a revocation recorded while preparing another is written only once', async t => {
  const { repo, remove } = await createShop();
  t.after(remove);
  record(repo, { type: 'receipt', id: 'r', verdict: 'rejected' });
  const timestamp = new Date().toISOString();
  t.mock.method(Date.prototype, 'toISOString', () => {
    record(repo, { type: 'revoked', receiptId: 'r' });
    return timestamp;
  }, { times: 1 });
  revoke(repo, 'r', 'Replaced');
  assert.equal(audit(repo).ok, true);
});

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
  assert.equal(JSON.parse(noConfirm.stdout).receipt.evidence.replacement, undefined);
  assert.equal(share.code, 2);
  const fake = 'ghp_' + 'FAKEfakeFAKEfake1234'.repeat(2);
  writeFileSync(join(shop.repo, 'leak.md'), `# Guide\nUse ${fake} in examples.\n`);
  const leaked = spawnSync(process.execPath, [cli, 'standards', 'leak.md'], { cwd: shop.repo, env: environment(), encoding: 'utf8' });
  assert.equal(leaked.status, 2, leaked.stderr);
  assert.equal(leaked.stdout, '');
  assert.match(leaked.stderr, /leak\.md/);
  assert.doesNotMatch(leaked.stdout + leaked.stderr, new RegExp(fake));
  const env = { ...environment(), MEKO_API_KEY: 'never-print-this', MEKO_DATAPACK_ID: 'd1' };
  for (const args of [['share', id], ['share', id, '--memory-id', 'manual'], ['standards', 'package.json']]) {
    const options = { cwd: shop.repo, env, encoding: 'utf8' as const };
    const preview = spawnSync(process.execPath, [cli, ...args], options);
    assert.equal(preview.status, 2, preview.stderr);
    assert.doesNotMatch(preview.stdout + preview.stderr, /never-print-this/);
    const plan = JSON.parse(preview.stdout);
    assert.equal(plan.datapackId, 'd1');
    if (args.includes('--memory-id')) {
      assert.equal(plan.mode, 'unconfirmed report');
      assert.equal(plan.memoryId, 'manual');
    }
    if (args[0] === 'standards') {
      assert.equal(plan.mode, 'maintainer standards');
      assert.equal(plan.documents[0].filename, 'package.json');
      assert.match(plan.documents[0].digest, /^[a-f0-9]{64}$/);
    }
    const name = args[0] === 'standards' ? 'standards' : id;
    const input = `${name} ${plan.digest}\n`;
    const piped = spawnSync(process.execPath, [cli, ...args, '--confirm'], { ...options, input });
    assert.equal(piped.status, 2);
    assert.match(piped.stderr, /terminal/);
    assert.equal(receipts(shop.repo).get(id)!.status, 'verified');
  }
  assert.equal(recall.code, 4);
  assert.equal(audited.code, 0);
  assert.equal(missing.code, 2);
  assert.equal(unknown.code, 2);
  assert.equal(doctor.code, 4);
  assert.equal(JSON.parse(doctor.stdout).testLimits, 'ok');
});

test('share preview compares both proofs on the replacement base and patch without writing', async t => {
  const { repo, base, remove } = await createShop();
  t.after(remove);
  const old = await submit(repo, await decide(repo, base, goodChange));
  record(repo, { type: 'shared', receiptId: old.id });
  record(repo, { type: 'receipt', id: 'draft', ruleKey: old.ruleKey, verdict: 'verified', tests: old.tests, evidence: old.evidence });
  const nextBase = await commit(repo, goodChange, 'Use coded errors');
  const files = {
    'src/api/orders.js': goodChange['src/api/orders.js']!.replace('code:', 'kind:'),
    'test/error-envelope.test.js': goodChange['test/error-envelope.test.js']!.replace('error.code', 'error.kind'),
  };
  const next = await submit(repo, await decide(repo, nextBase, files));
  assert.equal(next.verdict, 'verified', next.detail);
  const ledger = readFileSync(ledgerPath(repo));
  const preview = spawnSync(process.execPath, [cli, 'share', next.id], { cwd: repo, env: environment(), encoding: 'utf8' });
  assert.equal(preview.status, 2, preview.stderr);
  assert.deepEqual(JSON.parse(preview.stdout).receipt.evidence.replacement, {
    old: { id: old.id, base: 'pass', changed: 'fail' },
    new: { id: next.id, base: 'fail', changed: 'pass' },
  });
  assert.deepEqual(readFileSync(ledgerPath(repo)), ledger);
  assert.equal(receipts(repo).get(old.id)!.status, 'shared');
});

// Supply the same search result to both commands without contacting Meko.
function withSearchResult(mekoAnswer: object) {
  const script = `import { Meko } from ${JSON.stringify(new URL('../src/meko.ts', import.meta.url).href)};
    Meko.fromEnvironment = () => ({ search: async () => (${JSON.stringify(mekoAnswer)}) });`;
  return ['--import', `data:text/javascript,${encodeURIComponent(script)}`, cli];
}

test('CLI and MCP prioritize changed files before applying the shared byte budget', async t => {
  const { repo, remove } = await createShop();
  t.after(remove);
  const first = 'PM-0000000000000001';
  const match = 'PM-0000000000000002';
  for (const id of [first, match]) {
    record(repo, {
      type: 'receipt', id, ruleKey: id, verdict: 'verified', claim: 'rule', reason: 'why',
      paths: [id === first ? 'docs' : 'src/api'],
      tests: [{ path: 'test/proof.test.js', content: "import { test } from 'node:test';\ntest('proof', () => {});" }],
    });
    record(repo, { type: 'shared', receiptId: id });
  }
  const mekoAnswer = { results: [{ chunk_text: first + match }] };
  const args = withSearchResult(mekoAnswer);
  const options = { cwd: repo, env: environment(), encoding: 'utf8' as const };
  const paths = ['./src/api/orders.js', 'test/x.js'];
  const flags = ['--path', paths[0]!, '--path', paths[1]!, '--max-bytes', '7', '--explain'];
  const result = spawnSync(process.execPath, [...args, 'recall', '--query', 'shop', ...flags], options);
  assert.equal(result.status, 0, result.stderr);
  const answer = JSON.parse(result.stdout);
  assert.equal(answer.source, 'meko');
  assert.equal(answer.rules[0].id, match);
  assert.deepEqual(answer.events, [{ id: first, status: 'omitted' }, { id: match, status: 'passed' }]);
  assert.deepEqual(answer.omitted, [{ id: first, why: 'over the byte budget' }]);
  const supplied = spawnSync(process.execPath, [cli, 'recall', '--meko-answer', '-', ...flags], {
    ...options, input: JSON.stringify(mekoAnswer, null, 2),
  });
  assert.equal(supplied.status, 0, supplied.stderr);
  const caller = JSON.parse(supplied.stdout);
  assert.deepEqual(caller, { ...answer, source: 'caller' });
  const input = [{ query: 'shop' }, { mekoAnswer }].map((source, id) => JSON.stringify({
    jsonrpc: '2.0', id, method: 'tools/call',
    params: { name: 'recall_decisions', arguments: { ...source, paths, maxBytes: 7, explain: true } },
  })).join('\n');
  const mcp = spawnSync(process.execPath, [...args, 'mcp'], { ...options, input });
  assert.equal(mcp.status, 0, mcp.stderr);
  const answers = mcp.stdout.trim().split(/\r?\n/).map(line => JSON.parse(JSON.parse(line).result.content[0].text));
  assert.deepEqual(answers, [answer, caller]);
});

test('MCP submission and brief recall expand by ID, with identical CLI and MCP response bytes', async t => {
  const { repo, base, remove } = await createShop();
  t.after(remove);
  const decision = await decide(repo, base, goodChange, { claim: 'Return "é"\nwith 🧭 and \\.' });
  const options = { cwd: repo, env: environment(), encoding: 'utf8' as const };
  function call(name: string, args: object) {
    const input = JSON.stringify({ jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name, arguments: args } });
    const mcp = spawnSync(process.execPath, [cli, 'mcp'], { ...options, input });
    assert.equal(mcp.status, 0, mcp.stderr);
    return JSON.parse(mcp.stdout).result;
  }
  const submitted = JSON.parse(call('submit_decision', decision).content[0].text);
  const { id } = submitted;
  assert.deepEqual(submitted, { id, verdict: 'verified', detail: '' });
  const show = spawnSync(process.execPath, [cli, 'show', id], options);
  assert.equal(show.status, 0, show.stderr);
  const detail = JSON.parse(call('get_receipt', { id }).content[0].text);
  assert.deepEqual(detail, JSON.parse(show.stdout));
  assert.equal(detail.receipt.reason, decision.reason);
  assert.equal(detail.receipt.agent, decision.agent);
  assert.ok(detail.receipt.evidence.withChange.length);
  assert.match(detail.receipt.tests[0].content, /readdirSync/);

  record(repo, { type: 'shared', receiptId: id });
  const head = await commit(repo, goodChange, 'Use coded errors');
  const mekoAnswer = { results: [{ chunk_text: id }] };
  const input = JSON.stringify(mekoAnswer);
  const args = [cli, 'recall', '--meko-answer', '-', '--brief'];
  const first = spawnSync(process.execPath, args, { ...options, input });
  assert.equal(first.status, 0, first.stderr);
  const answer = JSON.parse(first.stdout);
  assert.equal(first.stdout, JSON.stringify(answer));
  assert.equal(answer.commit, head);
  const { ruleKey, claim, paths } = decision;
  assert.deepEqual(answer.rules, [{ id, ruleKey, claim, paths }]);
  const size = Buffer.byteLength(first.stdout);
  for (const maxResponseBytes of [size, size - 1, 0]) {
    const result = spawnSync(process.execPath, [...args, '--max-response-bytes', String(maxResponseBytes)], { ...options, input });
    const mcp = call('recall_decisions', { mekoAnswer, brief: true, maxResponseBytes });
    if (!maxResponseBytes) {
      assert.equal(result.status, 2);
      assert.equal(mcp.isError, true);
      assert.equal(mcp.content[0].text, result.stderr.trim());
      assert.match(result.stderr, /maxResponseBytes/);
    } else {
      assert.equal(result.status, 0, result.stderr);
      assert.equal(mcp.content[0].text, result.stdout);
      assert.ok(Buffer.byteLength(result.stdout) <= maxResponseBytes);
      assert.equal(JSON.parse(result.stdout).rules.length, maxResponseBytes === size ? 1 : 0);
    }
  }
});

test('invalid recall options fail before searching Meko', async () => {
  for (const flag of ['--max-bytes=-1', '--max-bytes=0.5', '--max-bytes=', '--path=../other',
    '--max-response-bytes=-1', '--max-response-bytes=0.5', '--max-response-bytes=9007199254740992']) {
    const result = await run('recall', '--query', 'shop', flag);
    assert.equal(result.code, 2, result.stderr);
  }
});

test('CLI and MCP reject ambiguous sources, incomplete answers and explicit search failures', () => {
  const options = { cwd: shop.repo, env: environment(), encoding: 'utf8' as const };
  const args = [cli, 'recall', '--meko-answer', '-'];
  for (const input of ['', '{', 'null', '{"results":[{}]}']) {
    const invalid = spawnSync(process.execPath, args, { ...options, input });
    assert.equal(invalid.status, 2, invalid.stderr);
    assert.match(invalid.stderr, /knowledgebase_search/);
  }
  const mixed = spawnSync(process.execPath, [...args, '--query', 'x'], options);
  assert.equal(mixed.status, 2);
  assert.equal(spawnSync(process.execPath, [cli, 'recall', '--meko-answer', 'file'], options).status, 2);
  const mekoAnswer = { error: 'access denied', results: [] };
  const failed = spawnSync(process.execPath, args, { ...options, input: JSON.stringify(mekoAnswer) });
  assert.equal(failed.status, 4);
  assert.match(failed.stderr, /access denied/);
  const direct = spawnSync(process.execPath, [...withSearchResult(mekoAnswer), 'recall', '--query', 'shop'], options);
  assert.equal(direct.status, failed.status);
  assert.equal(direct.stderr, failed.stderr);
  const input = [{ mekoAnswer }, { query: 'x', mekoAnswer }, { mekoAnswer: { results: [null] } }].map((args, id) =>
    JSON.stringify({ jsonrpc: '2.0', id, method: 'tools/call', params: { name: 'recall_decisions', arguments: args } })
  ).join('\n');
  const mcp = spawnSync(process.execPath, [cli, 'mcp'], { ...options, input });
  assert.equal(mcp.status, 0, mcp.stderr);
  const errors = mcp.stdout.trim().split(/\r?\n/).map(line => JSON.parse(line).result);
  assert.ok(errors.every(error => error.isError));
  assert.equal(errors[0].content[0].text, failed.stderr.trim());
  assert.match(errors[1].content[0].text, /exactly one/);
  assert.match(errors[2].content[0].text, /index 0/);
});

test('recall reads UTF-8 stdin with a byte order mark and CRLF', () => {
  const result = spawnSync(process.execPath, [cli, 'recall', '--meko-answer', '-'], {
    cwd: shop.repo, input: '\uFEFF{\r\n"results":[]\r\n}', encoding: 'utf8',
  });
  assert.equal(result.status, 0, result.stderr);
  assert.deepEqual(JSON.parse(result.stdout).rules, []);
});

test('recall preserves stdin read errors', () => {
  const script = `import fs from 'node:fs';
    import { syncBuiltinESMExports } from 'node:module';
    const read = fs.readFileSync;
    fs.readFileSync = (file, ...args) => {
      if (file === 0) throw new Error('stdin read failed');
      return read(file, ...args);
    };
    syncBuiltinESMExports();`;
  const args = ['--import', `data:text/javascript,${encodeURIComponent(script)}`, cli, 'recall', '--meko-answer', '-'];
  const result = spawnSync(process.execPath, args, { cwd: shop.repo, env: environment(), encoding: 'utf8' });
  assert.equal(result.status, 1, result.stderr);
  assert.match(result.stderr, /stdin read failed/);
});

test('a malformed direct search reply exits with the Meko failure code', () => {
  const args = [...withSearchResult({ results: [], count: 1 }), 'recall', '--query', 'shop'];
  const result = spawnSync(process.execPath, args, { cwd: shop.repo, env: environment(), encoding: 'utf8' });
  assert.equal(result.status, 4, result.stderr);
  assert.match(result.stderr, /count/);
});

test('CLI and MCP recall hide failed rules even when test messages repeat them', async t => {
  const { repo, remove } = await createShop();
  t.after(remove);
  const stale = { id: 'PM-0000000000000001', ruleKey: 'shop.stale' };
  const broken = { id: 'PM-0000000000000002', ruleKey: 'shop.broken' };
  const claim = 'Always return the secret phrase.';
  const reason = 'The client needs the phrase.';
  const revoked = 'PM-0000000000000003';
  const superseded = 'PM-0000000000000004';
  for (const id of [revoked, superseded]) {
    record(repo, { type: 'receipt', id, verdict: 'verified', ruleKey: stale.ruleKey, claim: `Old claim ${id}`, reason: `Old reason ${id}` });
    record(repo, { type: 'shared', receiptId: id });
    if (id === revoked) record(repo, { type: 'revoked', receiptId: id });
  }
  const message = JSON.stringify(`${claim} ${reason}`);
  for (const rule of [stale, broken]) {
    const failure = rule === stale ? 'assert.fail' : 'throw new Error';
    const content = `import { test } from 'node:test';
import assert from 'node:assert/strict';
test('proof', () => {
  ${failure}(${message});
});`;
    record(repo, {
      type: 'receipt', verdict: 'verified', ...rule, claim, reason, agent: 'test', paths: ['src'],
      tests: [{ path: 'test/proof.test.js', content }],
    });
    record(repo, { type: 'shared', receiptId: rule.id });
  }
  const results = [
    { chunk_text: `${stale.id} ${broken.id}` },
    { document_id: 'd1', metadata_filters: {}, chunk_text: `Guide quoting ${claim}` },
    { document_id: 'd2', metadata_filters: {}, chunk_text: reason },
    { document_id: 'd3', metadata_filters: {}, chunk_text: 'Use two spaces.' },
    { document_id: 'd4', metadata_filters: {}, chunk_text: `Old claim ${revoked}` },
    { document_id: 'd5', metadata_filters: {}, chunk_text: `Old reason ${superseded}` },
  ];
  const mekoAnswer = { results };
  const options = { cwd: repo, env: environment(), encoding: 'utf8' as const };
  const directArgs = [...withSearchResult(mekoAnswer), 'recall', '--query', 'shop', '--brief', '--max-response-bytes', '1000'];
  const recall = spawnSync(process.execPath, directArgs, options);
  assert.equal(recall.status, 0, recall.stderr);
  const direct = JSON.parse(recall.stdout);
  assert.deepEqual(direct.approvedStandards, ['Use two spaces.']);
  assert.deepEqual(direct.unverifiedGuidance, []);
  assert.equal(direct.omitted.length, 4);
  assert.ok(direct.omitted.every((item: { why: string }) => item.why === 'quotes a withheld rule'));
  assert.ok(Buffer.byteLength(recall.stdout) <= 1000);
  const supplied = spawnSync(process.execPath, [cli, 'recall', '--meko-answer', '-'], {
    ...options, input: JSON.stringify(mekoAnswer),
  });
  assert.equal(supplied.status, 0, supplied.stderr);
  const show = spawnSync(process.execPath, [cli, 'show', stale.id], options);
  assert.equal(show.status, 0, show.stderr);
  const input = [
    { name: 'recall_decisions', arguments: { mekoAnswer, source: 'meko' } },
    { name: 'get_receipt', arguments: { id: stale.id } },
    { name: 'recall_decisions', arguments: { query: 'shop', brief: true, maxResponseBytes: 1000 } },
  ].map((params, id) => JSON.stringify({ jsonrpc: '2.0', id, method: 'tools/call', params })).join('\n');
  const mcp = spawnSync(process.execPath, [...withSearchResult(mekoAnswer), 'mcp'], { ...options, input });
  assert.equal(mcp.status, 0, mcp.stderr);
  const [answer, detail, queried] = mcp.stdout.trim().split(/\r?\n/).map(line => JSON.parse(JSON.parse(line).result.content[0].text));
  assert.deepEqual(queried, direct);
  assert.deepEqual(answer, JSON.parse(supplied.stdout));
  assert.deepEqual(answer.notTrueHere, [{ ...stale, why: 'Assertion failed' }]);
  assert.deepEqual(answer.couldNotCheck, [{ ...broken, why: 'Proof test error' }]);
  assert.deepEqual(answer.approvedStandards, []);
  assert.deepEqual(answer.unverifiedGuidance, ['Use two spaces.']);
  assert.equal(answer.omittedStandards, 4);
  assert.ok(!recall.stdout.includes(claim));
  assert.ok(!recall.stdout.includes(reason));
  assert.deepEqual(detail, JSON.parse(show.stdout));
  assert.equal(detail.receipt.claim, claim);
  assert.equal(detail.receipt.reason, reason);
  assert.match(detail.receipt.tests[0].content, /assert.fail/);
});

test('doctor --rules checks active receipts offline without changing the ledger', async t => {
  const { repo, base, remove } = await createShop();
  t.after(remove);
  const receipt = await submit(repo, await decide(repo, base, goodChange));
  assert.equal(receipt.verdict, 'verified', receipt.detail);
  const { id, ruleKey, claim } = receipt;
  await commit(repo, goodChange, 'Use coded errors');
  const args = [cli, 'doctor', '--rules'];
  const options = { cwd: repo, env: environment(), encoding: 'utf8' as const };
  const file = ledgerPath(repo);
  const verified = readFileSync(file);
  const passing = spawnSync(process.execPath, args, options);
  assert.equal(passing.status, 0, passing.stderr);
  const report = JSON.parse(passing.stdout);
  assert.deepEqual(report.holds, [{ id, ruleKey, claim, why: 'Proof test passed' }]);
  assert.deepEqual(report.broken, []);
  assert.deepEqual(report.couldNotCheck, []);
  assert.deepEqual(readFileSync(file), verified);

  record(repo, { type: 'shared', receiptId: id, memoryId: 'local' });
  const other = { id: 'PM-0123456789abcdef', ruleKey: 'shop.config', claim: 'The configuration loads' };
  record(repo, {
    type: 'receipt', verdict: 'verified', ...other,
    tests: [{ path: 'test/config.test.js', content: `import { test } from 'node:test';
      test('config', () => {
        throw new Error('Missing configuration');
      });` }],
  });
  const before = readFileSync(file);
  const uncertain = spawnSync(process.execPath, args, options);
  assert.equal(uncertain.status, 5, uncertain.stderr);
  const mixed = JSON.parse(uncertain.stdout);
  assert.deepEqual(mixed.holds, report.holds);
  assert.deepEqual(mixed.broken, []);
  assert.equal(mixed.couldNotCheck.length, 1);
  const { why: error, ...unchecked } = mixed.couldNotCheck[0];
  assert.deepEqual(unchecked, other);
  assert.match(error, /Missing configuration/);
  assert.deepEqual(readFileSync(file), before);

  const failing = spawnSync(process.execPath, [...args, '--ref', base], options);
  assert.equal(failing.status, 3, failing.stderr);
  const result = JSON.parse(failing.stdout);
  assert.deepEqual(result.holds, []);
  assert.deepEqual(result.couldNotCheck, mixed.couldNotCheck);
  assert.equal(result.broken.length, 1);
  const { why, nextSteps, ...broken } = result.broken[0];
  assert.deepEqual(broken, { id, ruleKey, claim });
  assert.match(why, /orders\.js must return/);
  assert.equal(nextSteps[0], `node src/cli.ts revoke ${id} --reason "Rule no longer holds"`);
  assert.match(nextSteps[1], /submit --file decision\.json.*same ruleKey.*api\.error-envelope/);
  assert.deepEqual(readFileSync(file), before);
});

test('strict review catches an admitted ordinary proof regressing only on seed 2', async t => {
  const { repo, base, remove } = await createShop();
  t.after(remove);
  function compare(code: number, from: string, to: string, strict = true) {
    const args = [cli, 'review', '--base', from, '--head', to];
    if (strict) {
      args.push('--strict');
    }
    const run = spawnSync(process.execPath, args, { cwd: repo, env: environment(), encoding: 'utf8' });
    assert.equal(run.status, code, run.stderr + run.stdout);
    return JSON.parse(run.stdout);
  }
  assert.equal(compare(5, base, base).totals.active, 0);
  const file = 'src/api/orders.js';
  const proof = await submit(repo, await decide(repo, base, goodChange));
  assert.equal(proof.verdict, 'verified', proof.detail);
  const healthy = await commit(repo, goodChange, 'Use coded errors');
  const broken = goodChange[file]!.replace("code: 'MISSING_ID'", "code: process.env.FLAKE_SEED === '2' ? null : 'MISSING_ID'");
  const head = await commit(repo, { [file]: broken }, 'Break seed two');
  assert.equal(compare(0, healthy, 'HEAD', false).checked, 1);
  const clean = compare(0, healthy, healthy);
  assert.equal(clean.totals.eligible, 1);
  const report = compare(3, healthy, 'HEAD');
  assert.equal(report.head, head);
  assert.deepEqual(report.totals.head, { expected: 3, attempted: 3, failedAssertions: 1, errors: 0, skipped: 0 });
  assert.deepEqual(report.findings, [{ id: proof.id, seed: 2, problem: 'Assertion failed' }]);
  assert.equal(compare(5, head, healthy).notTrueAtBase[0].seed, 2);
  record(repo, { type: 'receipt', id: 'invalid', verdict: 'verified', tests: proof.tests });
  const mixed = compare(5, healthy, healthy);
  assert.equal(mixed.totals.base.expected, 6);
  assert.equal(mixed.totals.base.attempted, 3);
  assert.equal(mixed.couldNotCheck[0].id, 'invalid');
  assert.equal(compare(3, healthy, head).couldNotCheck[0].id, 'invalid');
});

test('review distinguishes stale rules, base errors and findings', async t => {
  const { repo, base, remove } = await createShop();
  t.after(remove);
  const options = { cwd: repo, env: environment(), encoding: 'utf8' as const };
  const review = (code: number, ...args: string[]) => {
    const result = spawnSync(process.execPath, [cli, 'review', ...args], options);
    assert.equal(result.status, code, result.stderr);
    return JSON.parse(result.stdout);
  };
  assert.equal(review(0, '--staged').checked, 0);
  const receipt = await submit(repo, await decide(repo, base, goodChange));
  const stale = review(0, '--staged');
  assert.equal(stale.notTrueAtBase[0].id, receipt.id);
  assert.deepEqual(stale.couldNotCheck, []);

  const id = 'PM-0123456789abcdef';
  record(repo, {
    type: 'receipt', id, ruleKey: 'shop.config', verdict: 'verified',
    tests: [{ path: 'test/config.test.js', content: "import './missing.js';" }],
  });
  const uncertain = review(5, '--staged');
  assert.equal(uncertain.inconclusive, true);
  assert.equal(uncertain.checked, 0);
  assert.deepEqual(uncertain.findings, []);
  assert.deepEqual(uncertain.notTrueAtBase, stale.notTrueAtBase);
  assert.equal(uncertain.couldNotCheck.length, 1);
  assert.equal(uncertain.couldNotCheck[0].id, id);
  assert.ok(uncertain.couldNotCheck[0].why);

  const head = await commit(repo, goodChange, 'Use coded errors');
  const mixed = review(0, '--base', head, '--head', head);
  assert.equal(mixed.checked, 1);
  assert.equal(mixed.couldNotCheck[0].id, id);
  assert.equal(mixed.inconclusive, false);
  assert.equal(review(3, '--base', head, '--head', base).findings[0].id, receipt.id);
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
  assert.match(attempt.stderr, /"elapsedMs": \d+/);
  assert.match(attempt.stderr, /refunds\.js must return/);
  assert.equal(await resolveCommit(repo, 'HEAD'), head);

  // A path-limited commit gives the hook a different index containing the fix.
  const fixed = spawnSync('git', ['commit', '-m', 'Fix refunds', '--only', file], { cwd: repo, encoding: 'utf8' });
  assert.equal(fixed.status, 0, fixed.stderr);
  assert.match(fixed.stderr, /"elapsedMs": \d+/);
  assert.equal(await git(repo, ['show', `HEAD:${file}`]), newStyleHandler[file]);
});

test('the hook shows lost staged coverage and allows the commit', async t => {
  const { repo, base, remove } = await createShop();
  t.after(remove);
  const receipt = await submit(repo, await decide(repo, base, goodChange));
  await commit(repo, { ...goodChange, ...newStyleHandler }, 'Use coded errors');
  const options = { cwd: repo, encoding: 'utf8' as const };
  const install = spawnSync(process.execPath, [cli, 'hook', 'install'], options);
  assert.equal(install.status, 0, install.stderr);
  await git(repo, ['rm', '--cached', 'src/api/refunds.js']);
  const result = spawnSync('git', ['commit', '-m', 'Remove refunds'], options);
  assert.equal(result.status, 0, result.stderr);
  assert.match(result.stderr, /coverageReduced/);
  assert.ok(result.stderr.includes(receipt.id));
  assert.match(result.stderr, /refunds\.js returns coded errors/);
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
    const names = result.tools.map((tool: { name: string }) => tool.name);
    assert.deepEqual(names, ['submit_decision', 'recall_decisions', 'get_receipt', 'get_brief', 'update_brief']);
    const denied = await ask({ method: 'tools/call', params: { name: 'share', arguments: {} } });
    assert.equal(denied.result.isError, true);
    assert.match(denied.result.content[0].text, /Unknown tool/);
    const schema = result.tools[1].inputSchema.properties;
    assert.equal(schema.paths.items.type, 'string');
    assert.equal(schema.maxBytes.minimum, 0);
    assert.equal(schema.brief.type, 'boolean');
    assert.equal(schema.explain.type, 'boolean');
    assert.equal(schema.maxResponseBytes.minimum, 0);
    for (const args of [{ paths: 'x' }, { paths: [1] }, { maxBytes: '10' }, { maxBytes: -1 },
      { brief: 'true' }, { explain: 'true' }, { maxResponseBytes: -1 }, { maxResponseBytes: 0.1 }, { maxResponseBytes: '10' }]) {
      const params = { name: 'recall_decisions', arguments: { query: 'x', ...args } };
      const invalid = await ask({ method: 'tools/call', params });
      assert.equal(invalid.result.isError, true);
      assert.match(invalid.result.content[0].text, /paths|maxBytes|brief|explain|maxResponseBytes/);
    }
    const bad = await ask({ method: 'tools/call', params: { name: 'submit_decision', arguments: { claim: 'x' } } });
    assert.equal(bad.result.isError, true);
    const recall = await ask({ method: 'tools/call', params: { name: 'recall_decisions', arguments: { query: 'x' } } });
    assert.match(recall.result.content[0].text, /MEKO_API_KEY/);
    assert.equal((await ask({ method: 'nope' })).error.code, -32601);
  } finally {
    child.stdin.end();
    await once(child, 'close');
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

test('an invalid unterminated ledger cannot be discarded as a torn record', async t => {
  const { repo, remove } = await createShop();
  t.after(remove);
  record(repo, { type: 'note' });
  const file = ledgerPath(repo);
  for (const invalid of ['garbage', '{"oops":}', '{"type":"note" broken']) {
    writeFileSync(file, invalid);
    assert.equal(audit(repo).ok, false, invalid);
    assert.throws(() => record(repo, { type: 'note' }), /line 1/);
    assert.equal(readFileSync(file, 'utf8'), invalid);
  }
  for (const partial of ['{', '{"type":', '{"type":"no', '{"type":"note"']) {
    writeFileSync(file, partial);
    assert.equal(audit(repo).ok, true, partial);
    assert.equal(record(repo, { type: 'note' })!.seq, 1);
  }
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
