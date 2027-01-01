// Runs Git and tests. Everything here takes argument lists, never a shell string.
import { execFile } from 'node:child_process';
import { copyFileSync, mkdirSync, mkdtempSync, realpathSync, rmdirSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { setTimeout as delay } from 'node:timers/promises';
import { promisify } from 'node:util';

const execute = promisify(execFile);
const maxOutput = 8 * 1024 * 1024;
const testTimeoutMs = 60_000;

export type TestRun = {
  outcome: 'pass' | 'fail' | 'error';
  tests: number;
  skipped: number;
  detail: string;
  passed?: string[];
  failedAssertions?: number;
};

// Hooks, fsmonitor and line-ending conversion could run code or change the tested bytes.
const gitConfig = ['-c', 'core.hooksPath=/dev/null', '-c', 'core.fsmonitor=false', '-c', 'core.autocrlf=false'];

export async function git(cwd: string, args: string[], env = process.env) {
  const { stdout } = await execute('git', [...gitConfig, ...args], { cwd, env, maxBuffer: maxOutput, windowsHide: true });
  return stdout;
}

export async function repoRoot(cwd: string) {
  return (await git(cwd, ['rev-parse', '--show-toplevel'])).trim();
}

export async function commonDir(repo: string) {
  return (await git(repo, ['rev-parse', '--path-format=absolute', '--git-common-dir'])).trim();
}

export async function resolveCommit(repo: string, ref: string) {
  return (await git(repo, ['rev-parse', '--verify', '--end-of-options', `${ref}^{commit}`])).trim();
}

export async function stagedCommit(repo: string, base: string) {
  // A hook can receive a temporary index. Copy it because write-tree can update its cache.
  const index = (await git(repo, ['rev-parse', '--path-format=absolute', '--git-path', 'index'])).trim();
  const dir = mkdtempSync(join(tmpdir(), 'proofmemory-index-'));
  try {
    const copy = join(dir, 'index');
    copyFileSync(index, copy);
    const { stdout } = await execute('git', [...gitConfig, 'write-tree'], {
      cwd: repo, env: { ...process.env, GIT_INDEX_FILE: copy }, windowsHide: true,
    });
    const tree = stdout.trim();
    if (tree === (await git(repo, ['rev-parse', `${base}^{tree}`])).trim()) {
      return base;
    }
    return (await git(repo, [
      '-c', 'user.name=ProofMemory', '-c', 'user.email=review@example.invalid',
      'commit-tree', tree, '-p', base, '-m', 'Review staged changes',
    ])).trim();
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}

// Git's worktree commands read each other's half-written files when they overlap, seen on Windows.
// Linked checkouts share this directory. Hold the lock only for Git administration, never for tests.
async function worktree(repo: string, lock: string, args: string[]) {
  const deadline = Date.now() + 60_000;
  while (true) {
    try {
      mkdirSync(lock);
      break;
    } catch (error) {
      if ((error as NodeJS.ErrnoException).code !== 'EEXIST' || Date.now() >= deadline) {
        throw error;
      }
      await delay(25);
    }
  }
  try {
    return await git(repo, ['worktree', ...args]);
  } finally {
    rmdirSync(lock);
  }
}

// Gives the callback a clean checkout, and always removes it. Never touches the developer's files.
export async function withWorktree<T>(repo: string, commit: string, use: (dir: string) => Promise<T>) {
  const lock = join(await commonDir(repo), 'proofmemory-worktree.lock');
  const parent = realpathSync.native(mkdtempSync(join(tmpdir(), 'proofmemory-')));
  const dir = join(parent, 'tree');
  try {
    await worktree(repo, lock, ['add', '--detach', '--quiet', dir, commit]);
    try {
      return await use(dir);
    } finally {
      await worktree(repo, lock, ['remove', '--force', dir]).catch(() => undefined);
    }
  } finally {
    rmSync(parent, { recursive: true, force: true, maxRetries: 5 });
    await worktree(repo, lock, ['prune']).catch(() => undefined);
  }
}

// Tests get no keys, tokens or NODE_OPTIONS from the parent process.
function testEnvironment(seed: number) {
  const env: Record<string, string> = { FLAKE_SEED: String(seed), NO_COLOR: '1' };
  for (const name of ['PATH', 'Path', 'SystemRoot', 'TEMP', 'TMP']) {
    const value = process.env[name];
    if (value !== undefined) {
      env[name] = value;
    }
  }
  return env;
}

function summary(output: string, name: string) {
  const values = [...output.matchAll(new RegExp(`^# ${name} (\\d+)\\r?$`, 'gm'))];
  return Number(values.at(-1)?.[1] ?? Number.NaN);
}

// Node numbers cases in discovery order. Keep their names and enclosing suites instead.
function passedCases(output: string) {
  const names: string[] = [];
  const path: string[] = [];
  for (const line of output.split(/\r?\n/)) {
    const row = /^((?:    )*)(# Subtest: |ok \d+ - )([^\r\n]*)$/.exec(line);
    if (row) {
      path.length = row[1]!.length / 4;
      path.push(row[3]!.replace(/\\([\\#])/g, '$1'));
      if (row[2]!.startsWith('ok')) {
        names.push(path.join(' > '));
      }
    } else if (/^ *type: 'suite'$/.test(line)) {
      // TAP reports a successful suite as another "ok" before identifying its type.
      names.pop();
    }
  }
  return names;
}

export function readTap(output: string): TestRun {
  const tests = summary(output, 'tests');
  const failed = summary(output, 'fail') + summary(output, 'cancelled');
  const skipped = summary(output, 'skipped') + summary(output, 'todo');
  if (Number.isNaN(tests + failed + skipped)) {
    return { outcome: 'error', tests: 0, skipped: 0, detail: 'The test run gave no summary' };
  }
  if (tests === 0) {
    return { outcome: 'error', tests, skipped, detail: 'No tests ran' };
  }
  if (failed === 0) {
    return { outcome: 'pass', tests, skipped, detail: '', passed: skipped ? [] : passedCases(output) };
  }
  // A missing import also "fails". Only a failed assertion shows the behaviour is wrong.
  const failures = [...output.matchAll(/^( *)not ok .*\r?\n\1  ---\r?\n([\s\S]*?)^\1  \.\.\.\r?$/gm)];
  const real = failures.filter(match => !new RegExp(`^${match[1]}  failureType: 'subtestsFailed'\r?$`, 'm').test(match[2]!));
  const assertions = real.filter(match => new RegExp(`^${match[1]}  code: 'ERR_ASSERTION'\r?$`, 'm').test(match[2]!));
  const shown = assertions[0] ?? real[0];
  const details = shown?.[2] ?? '';
  // A literal block ends when the indentation returns to the level of the error key.
  const block = /^( *)error: \|-\r?\n((?:\1 [^\n]*\n|\r?\n)+)/m.exec(details);
  const message = block
    ? block[2]!.split('\n').map(line => line.trim()).filter(Boolean).join(' ')
    : /error: (.+)/.exec(details)?.[1] ?? 'Unknown failure';
  const outcome = assertions.length > 0 && assertions.length === real.length ? 'fail' : 'error';
  return { outcome, tests, skipped, failedAssertions: assertions.length, detail: message.trim().slice(0, 300) };
}

// ponytail: Node's permission flags block writes, child processes and reads outside the checkout,
// but not the network, and Node does not promise they stop hostile code. Use a container for that.
export async function runTests(dir: string, files: string[], seed = 1): Promise<TestRun> {
  const args = [
    '--permission',
    `--allow-fs-read=${dir}`,
    '--test',
    '--test-isolation=none',
    '--test-reporter=tap',
    '--',
    ...files,
  ];
  const options = {
    cwd: dir,
    env: testEnvironment(seed),
    timeout: testTimeoutMs,
    killSignal: 'SIGKILL' as const,
    maxBuffer: maxOutput,
    windowsHide: true,
  };
  try {
    const { stdout } = await execute(process.execPath, args, options);
    return readTap(stdout);
  } catch (error) {
    const failure = error as { killed?: boolean; stdout?: string };
    if (failure.killed) {
      return { outcome: 'error', tests: 0, skipped: 0, detail: 'Timed out or printed too much' };
    }
    const result = readTap(failure.stdout ?? '');
    if (result.outcome === 'pass') {
      return { ...result, outcome: 'error', detail: 'Tests passed but the process failed' };
    }
    return result;
  }
}

// Four at a time keeps a laptop responsive.
export async function mapLimit<T, R>(items: T[], work: (item: T) => Promise<R>, limit = 4) {
  const results: R[] = [];
  for (let start = 0; start < items.length; start += limit) {
    results.push(...await Promise.all(items.slice(start, start + limit).map(work)));
  }
  return results;
}
