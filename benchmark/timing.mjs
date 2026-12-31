import { spawnSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { cpus, totalmem } from 'node:os';
import { join, resolve } from 'node:path';

// Usage: go build -o <path> ./cmd/proofmemory, then node benchmark/timing.mjs <path>
if (!process.argv[2]) throw new Error('Pass the path of the built Go program');
const go = resolve(process.argv[2]);
const answer = readFileSync(join('results', 'transfer', 'meko-answer-1.json'), 'utf8');
const commands = [
  ['--help'],
  ['brief', 'show'],
  ['audit'],
  ['recall', '--meko-answer', '-', '--brief', '--path', 'showcase/src/api/invoices.js'],
  ['doctor', '--rules', '--ref', 'HEAD'],
];
const runs = 15;

function once(program, args) {
  const start = process.hrtime.bigint();
  const result = spawnSync(program[0], [...program.slice(1), ...args], { input: answer, encoding: 'utf8' });
  const ms = Number(process.hrtime.bigint() - start) / 1e6;
  return { ms, status: result.status, out: result.stdout };
}

const median = values => [...values].sort((a, b) => a - b)[Math.floor(values.length / 2)];
console.log(`${cpus()[0].model}, ${Math.round(totalmem() / 2 ** 30)} GB, Node ${process.version}, ${runs} runs each, median`);
for (const args of commands) {
  const times = { ts: [], go: [] };
  let last;
  for (let i = 0; i < runs; i++) {
    const ts = once([process.execPath, 'src/cli.ts'], args);
    const native = once([go], args);
    times.ts.push(ts.ms);
    times.go.push(native.ms);
    last = [ts, native];
  }
  const [ts, native] = last;
  console.log(args.join(' '), '| ts', median(times.ts).toFixed(0), 'ms | go', median(times.go).toFixed(0), 'ms | exit', ts.status, native.status, '| output bytes', ts.out.length, native.out.length);
}
