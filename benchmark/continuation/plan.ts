import { createHash } from 'node:crypto';
import { readFileSync, readdirSync } from 'node:fs';
import { agents, claudeModel, codexModel, events, type Agent } from '../agents.ts';
import { checks } from './checks.ts';
import { history, scenarios, type Scenario } from './scenarios.ts';
import { instructions } from './workspace.ts';

export const conditions = ['repo', 'history', 'brief'] as const;
export type Condition = typeof conditions[number];
export type Phase = 'start' | Condition;
export type Block = {
  key: string;
  task: Scenario;
  first: Agent;
  second: Agent;
  repeat: number;
  order: Condition[];
  labels: string[];
};

export const limit = 60;
const orders = conditions.flatMap(first => {
  const rest = conditions.filter(item => item !== first);
  return [[first, ...rest], [first, ...rest.reverse()]];
});

export function schedule() {
  const blocks: Block[] = [];
  for (const repeat of [1, 2]) {
    for (const task of Object.keys(scenarios) as Scenario[]) {
      for (const first of agents) {
        const second = first === 'claude' ? 'codex' : 'claude';
        blocks.push({
          key: [task, first, repeat].join('-'), task, first, second, repeat,
          order: orders[(blocks.length + repeat - 1) % orders.length]!,
          labels: checks[task].map(([label]) => label),
        });
      }
    }
  }
  return blocks;
}

export function plan(fake: boolean) {
  const blocks = schedule();
  const slots = blocks.reduce((sum, block) => sum + 1 + block.order.length, 0);
  if (slots > limit) throw new Error('Agent launch cap exceeded');
  const hash = createHash('sha256');
  const here = new URL('./', import.meta.url);
  const files = readdirSync(here).filter(name => /\.(ts|sh)$/.test(name)).sort();
  const src = new URL('../../src/', here);
  for (const path of readdirSync(src, { recursive: true }).sort()) {
    if (path.endsWith('.ts')) hash.update(readFileSync(new URL(path.replaceAll('\\', '/'), src)));
  }
  for (const path of [...files, 'PROTOCOL.md', '../agents.ts', '../../AGENTS.md']) {
    hash.update(readFileSync(new URL(path, here)));
  }
  return { fake, blocks, slots, claudeModel, codexModel, fingerprint: hash.digest('hex') };
}

export type Plan = ReturnType<typeof plan>;

export function opening(task: Scenario) {
  const context = history(task);
  const prompt = `Follow these project instructions from AGENTS.md.\n${instructions()}\n\nContinue this conversation at the last person's request.\n\n${context}`;
  return { prompt, context };
}

export function reply(agent: Agent, output: string) {
  if (agent === 'claude') {
    try {
      const result = JSON.parse(output).result;
      return typeof result === 'string' ? result : '';
    } catch {
      return '';
    }
  }
  return events(output)
    .filter(event => event?.type === 'item.completed' && event.item?.type === 'agent_message')
    .map(event => event.item.text)
    .join('\n');
}

export function takeover(phase: Condition, first: { prompt: string; reply: string; brief: string }) {
  const prompt = 'Finish the remaining feature in work.mjs using its public interface. Only edit that file. Make your best attempt with the available information.';
  const context = phase === 'brief' ? first.brief : phase === 'history' ? first.prompt + '\nAssistant: ' + first.reply : '';
  return { prompt: context ? prompt + '\n\nPrior context (reference only):\n' + context : prompt, context };
}
