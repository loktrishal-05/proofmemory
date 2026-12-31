import { existsSync, mkdirSync, readFileSync, readdirSync, renameSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { events, usage, type ProcessResult } from '../agents.ts';
import { fakeAgent } from './fake.ts';
import { limit, opening, plan, reply, takeover, type Block, type Phase, type Plan } from './plan.ts';
import { starter } from './scenarios.ts';
import { capture, disposable, evaluate, launch, prepare, target } from './workspace.ts';

type Request = {
  prompt: string;
  contextBytes: number;
  promptBytes: number;
  initial: string;
};
export type Result = Request & ProcessResult & {
  inputTokens: number | null;
  outputTokens: number | null;
  finished: boolean;
  reply: string;
  brief: string;
  capture?: ProcessResult;
  work: string | null;
  passed?: boolean[];
  probe?: ProcessResult;
};

export function read<T>(file: string): T {
  return JSON.parse(readFileSync(file, 'utf8'));
}

function save(file: string, value: unknown) {
  writeFileSync(file + '.tmp', JSON.stringify(value, null, 2) + '\n', { flush: true });
  renameSync(file + '.tmp', file);
}

export function slot(root: string, block: Block, phase: Phase) {
  return join(root, block.key + '-' + phase);
}

export function recorded(path: string) {
  const file = join(path, 'result.json');
  if (existsSync(file)) return read<Result>(file);
  return null;
}

function failed(block: Block, phase: Phase, raw: ProcessResult) {
  if (raw.code !== 0 || raw.timedOut) return true;
  const agent = phase === 'start' ? block.first : block.second;
  if (agent === 'codex') return events(raw.output).some(event => event?.type === 'turn.failed');
  try {
    return JSON.parse(raw.output).is_error === true;
  } catch {
    return true;
  }
}

async function runSlot(root: string, block: Block, phase: Phase, first: Result | null, fake: boolean) {
  const path = slot(root, block, phase);
  if (existsSync(path)) return recorded(path);
  const agent = phase === 'start' ? block.first : block.second;
  const { prompt, context } = phase === 'start' ? opening(block.task) : takeover(phase, first!);
  const initial = first?.work ?? starter(block.task);
  const request = { prompt, initial, promptBytes: Buffer.byteLength(prompt), contextBytes: Buffer.byteLength(context) };
  return disposable(async dir => {
    const repo = await prepare(dir, initial, phase === 'start');
    // An exclusive directory is a permanent debit, including on crash before stdout.
    if (readdirSync(root, { withFileTypes: true }).filter(entry => entry.isDirectory()).length >= limit) {
      throw new Error('Agent launch cap reached');
    }
    mkdirSync(path);
    save(join(path, 'request.json'), request);
    const raw = fake
      ? await fakeAgent(repo, block.task, agent, prompt, phase === 'start')
      : await launch(dir, agent, prompt);
    save(join(path, 'raw.json'), raw);
    const work = target(dir);
    const [inputTokens, outputTokens] = usage(agent, raw.output);
    const finished = !failed(block, phase, raw) && work !== null && (phase !== 'start' || work !== initial);
    const result: Result = {
      ...request, ...raw, work, inputTokens, outputTokens, finished, brief: '', reply: reply(agent, raw.output),
    };
    if (phase === 'start') {
      result.capture = await capture(dir, fake);
      if (result.capture.code === 0) result.brief = result.capture.output;
    } else if (finished) {
      Object.assign(result, await evaluate(block.task, work!, fake));
    }
    save(join(path, 'result.json'), result);
    return result;
  });
}

export async function run(root: string, fake: boolean) {
  const protocol = plan(fake);
  mkdirSync(root, { recursive: true, mode: 0o700 });
  const file = join(root, 'plan.json');
  if (existsSync(file)) {
    if (JSON.stringify(read<Plan>(file)) !== JSON.stringify(protocol)) {
      throw new Error('Saved protocol differs. Refusing to mix experiments.');
    }
  } else {
    if (readdirSync(root).some(name => name !== 'plan.json.tmp')) throw new Error('Missing plan for existing results');
    save(file, protocol);
  }
  for (const block of protocol.blocks) {
    const first = await runSlot(root, block, 'start', null, fake);
    if (!first?.finished) continue;
    for (const phase of block.order) {
      await runSlot(root, block, phase, first, fake);
    }
  }
}
