import { readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { start, type Agent } from '../agents.ts';
import type { Scenario } from './scenarios.ts';

const helpers = {
  dispatch: 'export const depot = value => value.trim().toUpperCase();',
  receipts: 'export const currency = value => value.trim().toLowerCase();',
  digest: 'export const email = value => value.trim().toLowerCase();',
};

// Deliberately incomplete answers. The rehearsal exercises failures as well as passes.
const completions = {
  dispatch: 'export const select = rows => rows.map(row => row.id);',
  receipts: 'export const total = rows => rows.reduce((sum, row) => sum + row.cents, 0);',
  digest: 'export const recipients = rows => rows.map(row => email(row.email));',
};

export async function fakeAgent(repo: string, task: Scenario, agent: Agent, prompt: string, first: boolean) {
  const began = performance.now();
  const file = join(repo, 'work.mjs');
  const original = readFileSync(file, 'utf8');
  const change = first ? helpers[task] : completions[task];
  writeFileSync(file, original + change + '\n');
  if (first) {
    // The stand-in can only record what it sees in the prompt and its own edit.
    const person = prompt.split('\n').filter(line => line.startsWith('Person: '));
    const goal = person[0]!.slice('Person: '.length);
    const remaining = original.split(' and ')[1]!.split('\n')[0]!;
    for (const args of [['show'], ['goal', goal], ['add', 'done', change, '--agent', agent],
      ['add', 'next', remaining, '--agent', agent]]) {
      const result = await start([process.execPath, 'src/cli.ts', 'brief', ...args], repo, '');
      if (result.code !== 0) throw new Error(result.stderr);
    }
  }
  const output = agent === 'claude'
    ? JSON.stringify({ result: change })
    : JSON.stringify({ type: 'item.completed', item: { type: 'agent_message', text: change } });
  return { code: 0, output, stderr: '', timedOut: false, seconds: (performance.now() - began) / 1000 };
}
