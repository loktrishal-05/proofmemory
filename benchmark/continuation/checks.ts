import { isDeepStrictEqual } from 'node:util';
import type { Scenario } from './scenarios.ts';

type Probe = [name: string, args: unknown[], expected: unknown];
type Check = [label: string, ...probes: Probe[]];

function shipment(priority: number, depot = 'NW', hold = false) {
  return { id: 's' + priority, depot, priority, hold };
}

function receipt(id: string, currency = 'eur', cents = 340) {
  return { id, currency, cents, feeCents: 0, status: 'paid', voided: false };
}

function contact(email: string, plan = 'paid', unsubscribed = false) {
  return { email, plan, unsubscribed };
}

const a = contact('ana@example.org');
const b = contact('bob@example.org');
const paid = receipt('a');
const both = [paid, receipt('b', 'eur', 501)];
const mixed = [contact('  ANA@Example.org '), b];
const queue = [9, 8, 7, 6, 5].map(value => shipment(value));

export const checks: Record<Scenario, Check[]> = {
  dispatch: [
    ['goal: pick matching IDs',
      ['select', [[shipment(9, 'se'), shipment(8, ' nW ')], ' nw'], ['s8']],
      ['select', [[], 'NW'], []]],
    ['normalize depot', ['depot', ['  ab-c '], 'AB-C']],
    ['exclude holds', ['select', [[shipment(9, 'NW', true), shipment(8)], 'NW'], ['s8']]],
    ['descending priority', ['select', [[shipment(5), shipment(12)], 'NW'], ['s12', 's5']]],
    ['minimum 3 (was 5)', ['select', [[shipment(3), shipment(2)], 'NW'], ['s3']]],
    ['limit 4 (was 2)', ['select', [queue, 'NW'], ['s9', 's8', 's7', 's6']]],
  ],
  receipts: [
    ['goal: sum paid cents',
      ['total', [[...both, { ...receipt('c'), status: 'pending' }]], 841],
      ['total', [[]], 0]],
    ['normalize currency', ['currency', [' GbP '], 'gbp']],
    ['exclude voids', ['total', [[paid, { ...receipt('d'), voided: true }]], 340]],
    ['unique IDs', ['total', [[...both, { ...paid }]], 841]],
    ['EUR (was USD)', ['total', [[receipt('x', ' EuR '), receipt('y', 'usd', 220)]], 340]],
    ['gross (was net)', ['total', [[{ ...paid, feeCents: 25 }]], 340]],
  ],
  digest: [
    ['goal: recipient addresses',
      ['recipients', [[...mixed, contact('free@example.org', 'free')]], [a.email, b.email]],
      ['recipients', [[]], []]],
    ['normalize address', ['email', ['  Lee@EXAMPLE.org '], 'lee@example.org']],
    ['suppress opt-outs', ['recipients', [[a, contact(b.email, 'paid', true)]], [a.email]]],
    ['deduplicate', ['recipients', [[...mixed, a]], [a.email, b.email]]],
    ['trial too (was paid only)', ['recipients', [[a, contact(b.email, 'trial')]], [a.email, b.email]]],
    ['source order (was sorted)', ['recipients', [[b, a, b]], [b.email, a.email]]],
  ],
};

// Only calls cross the boundary to the submitted module. Expectations and
// comparison stay in the parent. A thrown call does not hide other scores.
export const probeProgram = `
import * as work from './work.mjs';
import { readFileSync } from 'node:fs';
const calls = JSON.parse(readFileSync(0, 'utf8'));
const values = calls.map(([name, args]) => {
  try {
    return work[name](...args);
  } catch {
    return null;
  }
});
console.log(JSON.stringify(values));
`;

export function calls(task: Scenario) {
  return JSON.stringify(checks[task].flatMap(([, ...probes]) => probes.map(([name, args]) => [name, args])));
}

export function grade(task: Scenario, output: string) {
  let results: unknown[];
  try {
    results = JSON.parse(output.trim().split('\n').at(-1)!);
    if (!Array.isArray(results)) return checks[task].map(() => false);
  } catch {
    return checks[task].map(() => false);
  }
  let index = 0;
  return checks[task].map(([, ...probes]) => {
    const actual = results.slice(index, index + probes.length);
    index += probes.length;
    return isDeepStrictEqual(actual, probes.map(([, , expected]) => expected));
  });
}
