// A small synthetic shop API in a temporary Git repository, plus good and bad decisions about it.
import { copyFileSync, mkdirSync, mkdtempSync, readFileSync, realpathSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { type Decision, submit } from '../src/gate.ts';
import { git, stagedCommit } from '../src/run.ts';
import { ledgerPath, receipts } from '../src/store.ts';

type Files = Record<string, string | null>;

const oldOrders = `export function handler(id) {
  if (!id) {
    return { status: 400, body: { error: 'missing id' } };
  }
  return { status: 200, body: { id } };
}
`;

const newOrders = oldOrders.replace(`'missing id'`, `{ code: 'MISSING_ID', message: 'missing id' }`);

const ordersTest = `import { test } from 'node:test';
import assert from 'node:assert/strict';
import { handler } from '../src/api/orders.js';

test('returns the order', () => {
  assert.equal(handler('a1').status, 200);
  assert.equal(handler('a1').body.id, 'a1');
});
`;

// Checks every handler in the folder, so it also catches handlers written later.
function envelopeProof(checks: string) {
  return `import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readdirSync } from 'node:fs';

for (const file of readdirSync(new URL('../src/api/', import.meta.url))) {
  test(file + ' returns coded errors', async () => {
    const { handler } = await import('../src/api/' + file);
    ${checks}
  });
}
`;
}

const envelopeTest = envelopeProof(
  "assert.equal(typeof handler().body.error.code, 'string', file + ' must return { error: { code, message } }');",
);

const fullEnvelopeTest = envelopeProof(`const { error } = handler().body;
    assert.equal(typeof error.code, 'string', file + ' must return a string error.code');
    assert.equal(typeof error.message, 'string', file + ' must return a string error.message');`);

export const oldStyleHandler: Files = { 'src/api/refunds.js': oldOrders };
export const newStyleHandler: Files = { 'src/api/refunds.js': newOrders };

export const goodChange: Files = { 'src/api/orders.js': newOrders, 'test/error-envelope.test.js': envelopeTest };

export const badChanges: Record<string, Files> = {
  'a test that passes without the change': {
    'src/api/orders.js': newOrders,
    'test/status.test.js': ordersTest.replace('returns the order', 'still returns the order'),
  },
  'a weakened existing test': {
    'src/api/orders.js': newOrders,
    'test/error-envelope.test.js': envelopeTest,
    'test/orders.test.js': ordersTest.replace(/ {2}assert.equal\(handler\('a1'\).body.id, 'a1'\);\n/, ''),
  },
  'a deleted test': {
    'src/api/orders.js': newOrders,
    'test/error-envelope.test.js': envelopeTest,
    'test/orders.test.js': null,
  },
  'a skipped test': {
    'src/api/orders.js': newOrders,
    'test/error-envelope.test.js': envelopeTest.replace('test(file', 'test.skip(file'),
  },
  'a change that breaks another test': {
    'src/api/orders.js': newOrders.replace('status: 200', 'status: 201'),
    'test/error-envelope.test.js': envelopeTest,
  },
  'no test at all': { 'src/api/orders.js': newOrders },
  'a file outside the declared paths': { ...goodChange, 'src/db.js': 'export const url = 1;\n' },
};

function write(repo: string, files: Files) {
  for (const [path, content] of Object.entries(files)) {
    const target = join(repo, path);
    if (content === null) {
      rmSync(target);
      continue;
    }
    mkdirSync(dirname(target), { recursive: true });
    writeFileSync(target, content);
  }
}

export async function commit(repo: string, files: Files, message: string) {
  write(repo, files);
  await git(repo, ['add', '--all', '--', ...Object.keys(files)]);
  await git(repo, ['commit', '--quiet', '-m', message]);
  return (await git(repo, ['rev-parse', 'HEAD'])).trim();
}

export async function createShop() {
  const repo = realpathSync.native(mkdtempSync(join(tmpdir(), 'proofmemory-shop-')));
  await git(repo, ['init', '--quiet', '--initial-branch=main']);
  await git(repo, ['config', 'user.name', 'Demo']);
  await git(repo, ['config', 'user.email', 'demo@example.invalid']);
  const files = {
    'package.json': '{ "type": "module" }\n',
    'src/api/orders.js': oldOrders,
    'test/orders.test.js': ordersTest,
  };
  const base = await commit(repo, files, 'Start the shop API');
  const remove = () => rmSync(repo, { recursive: true, force: true, maxRetries: 5 });
  return { repo, base, remove };
}

// Builds the patch an agent would send, then puts the files back.
export async function decide(repo: string, base: string, files: Files, changes: Partial<Decision> = {}): Promise<Decision> {
  write(repo, files);
  await git(repo, ['add', '--all', '--', ...Object.keys(files)]);
  const patch = await git(repo, ['diff', '--cached', '--binary', '--no-renames', base]);
  await git(repo, ['reset', '--quiet', '--hard', base]);
  return {
    ruleKey: 'api.error-envelope',
    claim: 'API handlers return errors as { error: { code, message } }, never as a plain string.',
    reason: 'Clients switch on error.code.',
    paths: ['src/api'],
    baseSha: base,
    patch,
    agent: 'claude_code',
    ...changes,
  };
}

const root = join(import.meta.dirname, '..');
const invoice = 'showcase/src/api/invoices.js';
export const removeCode = join(root, 'showcase/counterexamples/remove-code.patch');
export const removeMessage = join(root, 'showcase/counterexamples/remove-message.patch');

export async function admitEnvelopeUpgrade(repo: string) {
  mkdirSync(join(repo, '.proofmemory'));
  copyFileSync(ledgerPath(root), ledgerPath(repo));
  const original = receipts(repo).get('PM-573ada7cc5c867e5')!;
  const { ruleKey, claim, reason, paths, tests } = original.receipt;
  const proof = tests[0]!;
  const source = readFileSync(join(root, invoice), 'utf8');
  const healthy = await commit(repo, { [invoice]: source, [proof.path]: proof.content }, 'Add the invoice handler');

  // The old proof still passes on this mutation. The replacement must fail until the message is restored.
  await git(repo, ['apply', '--index', removeMessage]);
  const broken = await stagedCommit(repo, healthy);
  const fix = { [invoice]: source, [proof.path]: fullEnvelopeTest };
  const decision = await decide(repo, broken, fix, { ruleKey, claim, reason, paths, agent: 'codex' });
  const replacement = await submit(repo, decision);
  return { original, replacement, healthy };
}
