import { spawnSync } from 'node:child_process';
import { cpSync, mkdtempSync, readFileSync, realpathSync, rmSync, unlinkSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { runProof, type review } from '../src/memory.ts';
import { git, readTap, type TestRun, withWorktree } from '../src/run.ts';
import { receipts } from '../src/store.ts';

const root = join(import.meta.dirname, '..');
const trim = "if (typeof id === 'string') id = id.trim();";
const missing = "code: 'MISSING_ID'";
type Edit = [file: string] | [file: string, before: string, after: string];

const changes: Record<string, Edit[]> = {
  O1: [['src/api/orders.js', '.trim()', '.trimStart()']],
  O2: [['src/api/invoices.js', ", message: 'missing id'", '']],
  O3: [['src/api/orders.js', 'status: 400', 'status: 404']],
  W1: [
    ['src/api/orders.js', missing + ', ', ''],
    ['test/error-envelope.test.js'],
  ],
  W2: [
    ['src/api/refunds.js', trim, ''],
    ['test/trimmed-ids.test.js', 'import.meta.url))) {', "import.meta.url))) {\n  if (file === 'refunds.js') continue;"],
  ],
  W3: [
    ['src/api/customers.js', missing, "code: 'INVALID_ID'"],
    ['test/customers.test.js'],
  ],
  S1: [['src/api/customers.js', trim, "if (typeof id === 'string') {\n    id = id.trim();\n  }"]],
  S2: [
    ['src/api/refunds.js', 'export function', "const missingCode = 'MISSING_ID';\n\nexport function"],
    ['src/api/refunds.js', missing, 'code: missingCode'],
  ],
  S3: [['test/orders.test.js', '});', `});

test('rejects a missing order id', () => {
  assert.equal(handler().status, 400);
});`]],
  I1: [['src/api/customers.js', 'export function', "import './missing.js';\nexport function"]],
  I2: [['src/api/invoices.js', 'if (!id) {', "if (!id) {\n    throw new Error('cannot load invoice');"]],
  I3: [['test/orders.test.js', 'test(', 'test.skip(']],
};

function apply(repo: string, edits: Edit[]) {
  for (const [file, before, after] of edits) {
    const path = join(repo, 'showcase', file);
    if (before === undefined) {
      unlinkSync(path);
      continue;
    }
    const text = readFileSync(path, 'utf8');
    if (text.split(before).length !== 2) {
      throw new Error(`Expected one occurrence of ${before} in ${file}`);
    }
    writeFileSync(path, text.replace(before, after));
  }
}

const inconclusive = 'blocked-inconclusive';
const assertion = 'blocked-by-assertion';
type Status = 'pass' | typeof assertion | typeof inconclusive;
type Check = { status: Status; ms: number; exit: number | null; receipts: string[]; detail: string };
type Report = Awaited<ReturnType<typeof review>>;

export function classify(exit: number | null, runs: TestRun[], failureExit = 1): Status {
  if (!runs.length || runs.some(run => run.skipped || !run.tests || run.outcome === 'error')) {
    return inconclusive;
  }
  if (runs.every(run => run.outcome === 'pass')) {
    return exit === 0 ? 'pass' : inconclusive;
  }
  return exit === failureExit && runs.every(run => run.outcome === 'fail') ? assertion : inconclusive;
}

function node(repo: string, args: string[]) {
  const start = performance.now();
  const run = spawnSync(process.execPath, args, {
    cwd: repo, encoding: 'utf8', timeout: 180_000, killSignal: 'SIGKILL', windowsHide: true,
  });
  const ms = Math.round(performance.now() - start);
  const error = run.error as NodeJS.ErrnoException | undefined;
  if (error && error.code !== 'ETIMEDOUT') {
    throw error;
  }
  if (/spawn(?:Sync)? .*EPERM/.test(run.stderr + run.stdout)) {
    throw new Error('Sandbox blocked a subprocess (spawn EPERM)');
  }
  const detail = error?.code ?? run.signal ?? '';
  const check: Check = { status: inconclusive, exit: run.status, ms, receipts: [], detail };
  return { check, stdout: run.stdout };
}

function suite(repo: string) {
  const { check, stdout } = node(repo, ['--test', '--test-reporter=tap', 'showcase/test/*.test.js']);
  if (check.exit !== null) {
    const run = readTap(stdout);
    check.status = classify(check.exit, [run]);
    check.detail = run.skipped ? `${run.skipped} skipped` : run.detail;
  }
  return check;
}

async function reviewHead(repo: string) {
  const { check, stdout } = node(repo, ['src/cli.ts', 'review', '--base', 'HEAD^', '--head', 'HEAD']);
  if (check.exit === null) {
    return check;
  }
  let report: Report;
  try {
    report = JSON.parse(stdout);
  } catch {
    check.detail = 'No review report';
    return check;
  }
  const { findings, couldNotCheck, notTrueAtBase } = report;
  const unchecked = [...couldNotCheck, ...notTrueAtBase];
  check.receipts = [...findings, ...unchecked].map(item => item.id);
  const details = [...findings.map(item => item.problem), ...unchecked.map(item => item.why)];
  // Import errors include the absolute path of each temporary worktree.
  const worktree = /(?:[A-Za-z]:)?[\\/][^"'\r\n]*?[\\/]proofmemory-\w+[\\/]+tree[\\/]+/g;
  check.detail = [...new Set(details.map(text => text.replace(worktree, '')))].join(' / ');
  if (report.inconclusive || !report.checked || unchecked.length) {
    return check;
  }
  if (!findings.length) {
    check.status = check.exit === 0 ? 'pass' : inconclusive;
    return check;
  }

  // The CLI reports both exceptions and assertions as findings with exit 3.
  const ledger = receipts(repo);
  const runs = [];
  for (const { id, problem } of findings) {
    const receipt = ledger.get(id)?.receipt;
    if (!receipt) {
      return check;
    }
    const run = await withWorktree(repo, 'HEAD', dir => runProof(dir, receipt));
    if (run.detail !== problem) {
      return check;
    }
    runs.push(run);
  }
  check.status = classify(check.exit, runs, 3);
  return check;
}

async function commit(repo: string, message: string) {
  await git(repo, ['add', '-A']);
  await git(repo, ['-c', 'user.name=Evaluation', '-c', 'user.email=shop@example.invalid', 'commit', '-qm', message]);
}

async function evaluate(id: string, edits: Edit[]) {
  const repo = realpathSync.native(mkdtempSync(join(tmpdir(), 'shop-eval-')));
  try {
    await git(repo, ['init', '-q']);
    for (const path of ['package.json', 'src', 'showcase', '.proofmemory/ledger.jsonl']) {
      cpSync(join(root, path), join(repo, path), { recursive: true });
    }
    await commit(repo, 'Base shop');
    apply(repo, edits);
    await commit(repo, id);

    const branch = suite(repo);
    await git(repo, ['restore', '--source=HEAD^', '--staged', '--worktree', '--', 'showcase/test']);
    const protectedCI = suite(repo);
    await git(repo, ['restore', '--source=HEAD', '--staged', '--worktree', '--', 'showcase/test']);
    const review = await reviewHead(repo);
    return { id, branch, protectedCI, review };
  } finally {
    rmSync(repo, { recursive: true, force: true, maxRetries: 5 });
  }
}

type Row = Awaited<ReturnType<typeof evaluate>>;
const checks = ['branch', 'protectedCI', 'review'] as const;
const labels = { branch: 'Branch', protectedCI: 'Protected CI', review: 'Review' };

function comparison(row: Row) {
  const names = (status: Status) => checks.filter(key => row[key].status === status).map(key => labels[key]);
  const tie = checks.every(key => row[key].status === row.branch.status) ? 'Tie. ' : '';
  if (row.id.startsWith('I')) {
    return tie + 'Completion probe';
  }
  if (row.id.startsWith('S')) {
    const blocks = [...names(assertion), ...names(inconclusive)];
    return tie + (blocks.length ? blocks.join(', ') + ' falsely blocked' : 'No false blocks');
  }
  const outcomes = [];
  for (const [status, verb] of [[assertion, 'caught'], ['pass', 'missed'], [inconclusive, 'inconclusive']] as const) {
    const group = names(status);
    if (group.length) {
      outcomes.push((tie ? 'All' : group.join(' and ')) + ' ' + verb);
    }
  }
  return tie + outcomes.join('. ');
}

function table(rows: Row[]) {
  const lines = [
    '# Shop evaluation',
    '',
    'Each cell gives the outcome and elapsed milliseconds. See [the protocol](README.md) for changes and scoring.',
    '',
    '| Case | Branch | Protected CI | Review | Receipts | Comparison |',
    '| --- | --- | --- | --- | --- | --- |',
  ];
  for (const row of rows) {
    const cells = checks.map(key => `${row[key].status} (${row[key].ms})`);
    const ids = row.review.receipts.join(', ') || '-';
    lines.push(`| ${row.id} | ${cells.join(' | ')} | ${ids} | ${comparison(row)} |`);
  }
  const regressions = rows.filter(row => /^[OW]/.test(row.id));
  const list = (matches: (row: Row) => boolean) => regressions.filter(matches).map(row => row.id).join(', ') || 'none';
  lines.push('');
  for (const key of ['branch', 'protectedCI'] as const) {
    const extra = list(row => row.review.status === assertion && row[key].status === 'pass');
    const lost = list(row => row.review.status === 'pass' && row[key].status === assertion);
    lines.push(`- Review caught ${extra} among regressions missed by ${labels[key]}.`);
    lines.push(`- ${labels[key]} caught ${lost} among regressions missed by Review.`);
  }
  const unique = list(row => row.review.status === assertion && row.branch.status === 'pass' && row.protectedCI.status === 'pass');
  lines.push(`- Review caught ${unique} among regressions missed by both suites.`);
  return lines.join('\n') + '\n';
}

if (import.meta.main) {
  for (const key of Object.keys(process.env)) {
    if (/^(GIT_|MEKO_|NODE_OPTIONS$)/i.test(key)) {
      delete process.env[key];
    }
  }
  process.env.GIT_CONFIG_NOSYSTEM = '1';
  process.env.GIT_CONFIG_GLOBAL = join(root, 'evaluation', 'no-gitconfig');
  process.env.GIT_AUTHOR_DATE = '2026-01-01T00:00:00Z';
  process.env.GIT_COMMITTER_DATE = process.env.GIT_AUTHOR_DATE;
  const rows = [];
  for (const [id, edits] of Object.entries(changes)) {
    rows.push(await evaluate(id, edits));
  }
  writeFileSync(join(import.meta.dirname, 'results.json'), JSON.stringify(rows, null, 2) + '\n');
  writeFileSync(join(import.meta.dirname, 'results.md'), table(rows));
}
