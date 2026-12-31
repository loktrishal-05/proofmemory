import { existsSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { usage, type ProcessResult } from '../agents.ts';
import { read, recorded, slot, type Result } from './experiment.ts';
import { conditions, type Block, type Condition, type Phase, type Plan } from './plan.ts';

type Row = {
  block: Block;
  phase: Phase;
  result: Result | null;
  measurements: Partial<Result>;
  passed: boolean[];
  count: number;
};

// A crash after the CLI exits can leave raw usage without a completed score.
function interrupted(path: string, block: Block, phase: Phase): Partial<Result> {
  const file = join(path, 'raw.json');
  if (!existsSync(file)) return {};
  const raw = read<ProcessResult>(file);
  const agent = phase === 'start' ? block.first : block.second;
  const [inputTokens, outputTokens] = usage(agent, raw.output);
  const request = read<Pick<Result, 'promptBytes' | 'contextBytes'>>(join(path, 'request.json'));
  return { ...request, seconds: raw.seconds, inputTokens, outputTokens };
}

function row(root: string, block: Block, phase: Phase): Row {
  const path = slot(root, block, phase);
  const result = recorded(path);
  const measurements = result ?? interrupted(path, block, phase);
  const passed = block.labels.map((_, index) => Boolean(result?.finished && result.passed?.[index]));
  return { block, phase, result, measurements, passed, count: passed.filter(Boolean).length };
}

function mean(rows: Row[], field: 'seconds' | 'inputTokens' | 'outputTokens' | 'contextBytes' | 'promptBytes') {
  const values = rows.map(row => row.measurements[field]).filter(value => typeof value === 'number');
  if (!values.length) return 'missing (0)';
  const average = values.reduce((total, value) => total + value, 0) / values.length;
  return average.toFixed(2) + ' (' + values.length + ')';
}

export function summary(root: string) {
  const plan = read<Plan>(join(root, 'plan.json'));
  const attempts: Row[] = [];
  const matched: Row[][] = [];
  let pending = 0;
  let excluded = 0;
  for (const block of plan.blocks) {
    if (!existsSync(slot(root, block, 'start'))) {
      pending += 1 + block.order.length;
      continue;
    }
    const first = row(root, block, 'start');
    attempts.push(first);
    if (!first.result?.finished) {
      excluded++;
      continue;
    }
    const group = conditions.filter(phase => existsSync(slot(root, block, phase)))
      .map(phase => row(root, block, phase));
    attempts.push(...group);
    pending += conditions.length - group.length;
    if (group.length === conditions.length) matched.push(group);
  }
  const missing = attempts.filter(row => row.phase === 'start' && row.result?.finished && !row.result.brief);
  const interrupted = attempts.filter(row => !row.result).length;
  const lines = [
    plan.fake ? '# Fake rehearsal only — no agent results' : '# Continuation benchmark',
    '',
    'Small synthetic handoffs. No inference about real-world prevalence or same-session compaction.',
    '',
    `Models: Claude ${plan.claudeModel}, Codex ${plan.codexModel} (low effort).`,
    '',
    `${attempts.length}/${plan.slots} slots reserved, ${pending} pending, ${interrupted} interrupted. `
      + `${excluded} unfinished starts excluded (${excluded * 3} takeovers skipped). `
      + `${missing.length} finished starts with missing or unreadable briefs.`,
    '',
    `## Checks passed in ${matched.length} matched blocks`,
    '',
    'Unfinished takeovers score zero. A block needs all three reservations to enter the comparison.',
    '',
    '| Group | repo | history | brief |',
    '|---|---|---|---|',
  ];
  const scored = matched.flat();
  function scores(label: string, rows: Row[], index?: number) {
    const cells = conditions.map(phase => {
      const selected = rows.filter(row => row.phase === phase);
      if (!selected.length) return '—';
      const flags = selected.flatMap(row => index === undefined ? row.passed : [row.passed[index]]);
      return flags.filter(Boolean).length + '/' + flags.length;
    });
    lines.push(`| ${label} | ${cells.join(' | ')} |`);
  }
  scores('All', scored);
  for (const first of new Set(plan.blocks.map(block => block.first))) {
    const second = plan.blocks.find(block => block.first === first)!.second;
    scores(first + ' → ' + second, scored.filter(row => row.block.first === first));
  }
  const tasks = new Map(plan.blocks.map(block => [block.task, block.labels]));
  for (const [task, labels] of tasks) {
    const rows = scored.filter(row => row.block.task === task);
    scores(task, rows);
    labels.forEach((label, index) => scores(task + ' / ' + label, rows, index));
  }
  lines.push('', '| Brief vs | Difference in checks | Wins | Ties | Losses |', '|---|---|---|---|---|');
  const count = (group: Row[], phase: Condition) => group.find(row => row.phase === phase)!.count;
  for (const baseline of ['repo', 'history'] as const) {
    const changes = matched.map(group => count(group, 'brief') - count(group, baseline));
    const wins = changes.filter(change => change > 0).length;
    const ties = changes.filter(change => change === 0).length;
    const losses = changes.length - wins - ties;
    const total = changes.reduce((sum, change) => sum + change, 0);
    const delta = total > 0 ? '+' + total : String(total);
    lines.push(`| ${baseline} | ${matched.length ? delta : '—'} | ${wins} | ${ties} | ${losses} |`);
  }
  lines.push('', '## All attempts, including failures', '',
    '| Phase | Attempts | Unfinished | Seconds | Prompt bytes | Context bytes | Input tokens | Output tokens |',
    '|---|---|---|---|---|---|---|---|');
  for (const phase of ['start', ...conditions]) {
    const rows = attempts.filter(row => row.phase === phase);
    const unfinished = rows.filter(row => !row.result?.finished).length;
    const fields = ['seconds', 'promptBytes', 'contextBytes', 'inputTokens', 'outputTokens'] as const;
    const means = fields.map(field => mean(rows, field));
    lines.push(`| ${phase} | ${rows.length} | ${unfinished} | ${means.join(' | ')} |`);
  }
  lines.push('', 'Means show the number observed in parentheses. Missing measurements are omitted individually.',
    'Input includes reported cache usage. Bytes measure supplied UTF-8 text, excluding file reads.',
    'The shared start is charged once. These comparisons measure takeover cost only.', '');
  return lines.join('\n');
}

export function report(root: string) {
  const markdown = summary(root);
  writeFileSync(join(root, 'summary.md'), markdown);
  return markdown;
}
