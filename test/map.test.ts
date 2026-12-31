import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { writeFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { after, before, test } from 'node:test';
import { commit, createShop } from '../demo/fixture.ts';
import { record } from '../src/store.ts';

const cli = resolve('src/cli.ts');
const file = 'src/api/orders.js';
let shop: Awaited<ReturnType<typeof createShop>>;

before(async () => {
  shop = await createShop();
  const { repo } = shop;
  await commit(repo, {
    [file]: `import {
      value
    } from /* local */ '../value';
    import './setup.js';
    export * from './tools';
    const helper = require('../helper.cjs');
    import './ambiguous';
    import './missing';
    import 'node:fs';
    throw new Error('never execute project code');
    `,
    'src/value.ts': 'export const value = 1;',
    'src/api/setup.js': '',
    'src/api/tools/index.ts': '',
    'src/helper.cjs': '',
    'src/資料 set.js': '',
    'src/資料 set/index.js': '',
    'src/資料 set/local.js': "require('.');\r\n",
    'src/資料 set/sub/test.spec.ts': "require('..');\r\n",
    'src/api/ambiguous.js': '',
    'src/api/ambiguous.ts': '',
    'src/index.ts': "export { handler } from './api/orders.js';",
    'test/orders.spec.ts': "import '../src/api/orders';\nimport '../src/api/orders.js';",
    'test/dynamic.test.js': "await import('../src/api/orders.js');",
    'src/decoys.js': `// import './api/orders.js'
      /* export * from './api/orders.js' */
      const example = "import { handler } from './api/orders.js'";
      const quoted = 'require("./api/orders.js")';
      const template = \`export * from './api/orders.js'\`;
      require('./api/orders.js' + suffix);
    `,
  }, 'Add import examples');
  writeFileSync(join(repo, file), '');
  writeFileSync(join(repo, 'src/index.ts'), '');
  record(repo, { type: 'receipt', id: 'one', ruleKey: 'api', paths: ['src/api'], verdict: 'verified' });
  record(repo, { type: 'revoked', receiptId: 'one' });
  record(repo, { type: 'receipt', id: 'two', ruleKey: 'other', paths: ['src/ap'], verdict: 'rejected' });
});

after(() => shop.remove());

function run(...args: string[]) {
  return spawnSync(process.execPath, [cli, 'map', ...args], { cwd: shop.repo, encoding: 'utf8' });
}

test('map reads committed imports, re-exports and test importers, skipping ambiguous and non-static references', () => {
  const result = run(file);
  assert.equal(result.status, 0, result.stderr);
  const report = JSON.parse(result.stdout);
  assert.equal(result.stdout.trim(), JSON.stringify(report));
  assert.equal(report.file, file);
  assert.deepEqual(report.imports, ['src/api/setup.js', 'src/api/tools/index.ts', 'src/helper.cjs', 'src/value.ts']);
  assert.deepEqual(report.importers, ['src/index.ts', 'test/orders.spec.ts', 'test/orders.test.js']);
  assert.deepEqual(report.tests, ['test/orders.spec.ts', 'test/orders.test.js']);
  assert.deepEqual(report.receipts, [{ id: 'one', ruleKey: 'api', status: 'revoked' }]);
  assert.match(report.note, /incomplete.*dynamic imports.*computed paths.*aliases/i);
  assert.match(report.note, /ledger.*without replay/i);
});

test('map uses the requested commit for both directions and the current ledger for status', () => {
  const result = run(file, '--ref', shop.base);
  assert.equal(result.status, 0, result.stderr);
  const report = JSON.parse(result.stdout);
  assert.deepEqual(report.imports, []);
  assert.deepEqual(report.importers, ['test/orders.test.js']);
  assert.equal(report.receipts[0].status, 'revoked');
});

test('map resolves bare relative directory imports under a Windows-style Unicode path', () => {
  const result = run('src\\資料 set\\index.js');
  assert.equal(result.status, 0, result.stderr);
  const report = JSON.parse(result.stdout);
  assert.deepEqual(report.importers, ['src/資料 set/local.js', 'src/資料 set/sub/test.spec.ts']);
  assert.deepEqual(report.tests, ['src/資料 set/sub/test.spec.ts']);
});

test('map rejects paths outside the repository, missing files and non-source files', () => {
  for (const path of ['../outside.js', 'src/missing.ts', 'package.json']) {
    const result = run(path);
    assert.equal(result.status, 2, result.stderr);
    assert.equal(result.stdout, '');
  }
});
