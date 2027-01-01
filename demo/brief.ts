import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';
import { runTests, withWorktree } from '../src/run.ts';
import { createShop } from './fixture.ts';

function brief(cwd: string, ...args: string[]) {
  const cli = join(import.meta.dirname, '../src/cli.ts');
  return execFileSync(process.execPath, [cli, 'brief', ...args], { cwd, encoding: 'utf8' });
}

async function firstAgent(tree: string) {
  const run = await runTests(tree, ['test/orders.test.js']);
  assert.equal(run.outcome, 'pass', run.detail);
  brief(tree, 'add', 'done', 'The existing order lookup test passed.', '--agent', 'A');
  brief(tree, 'add', 'next', 'Check the response for a missing order ID.', '--agent', 'A');
}

async function secondAgent(repo: string) {
  const notes = brief(repo, 'show');
  console.log(`Agent B received ${Buffer.byteLength(notes)} UTF-8 bytes from brief show`);
  process.stdout.write(notes);
  const task = /^\[unproven\] next (\S+) .*"Check the response for a missing order ID\."$/m.exec(notes);
  assert.ok(task);
  // Only the demo chooses executable code. The brief supplies the pending entry ID.
  const { handler } = await import(pathToFileURL(join(repo, 'src/api/orders.js')).href);
  assert.equal(handler().status, 400);
  brief(repo, 'add', 'done', 'Confirmed HTTP 400 for a missing ID.', '--agent', 'B');
  brief(repo, 'close', task[1]!);
  process.stdout.write(brief(repo, 'show'));
}

const { repo, base, remove } = await createShop();
try {
  brief(repo, 'goal', 'Verify order lookup responses.', '--path', 'src/api');
  brief(repo, 'add', 'constraint', 'Leave the handlers unchanged.');
  await withWorktree(repo, base, firstAgent);
  await secondAgent(repo);
} finally {
  remove();
}
