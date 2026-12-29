// Builds the benchmark repository and puts every decision through the real gate.
// Fixed dates and names make the receipt ids the same on every machine, so saved Meko answers stay valid.
import { mkdirSync, mkdtempSync, realpathSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { basename, dirname, join } from 'node:path';
import { submit } from '../src/gate.ts';
import { memoryText } from '../src/memory.ts';
import { git } from '../src/run.ts';
import { record } from '../src/store.ts';
import type { Receipt } from '../src/store.ts';
import { tasks } from './tasks.ts';
import type { Claim, Task } from './tasks.ts';

process.env.GIT_AUTHOR_DATE = '2026-12-28T00:00:00Z';
process.env.GIT_COMMITTER_DATE = '2026-12-28T00:00:00Z';

export function writeFiles(repo: string, files: Record<string, string>) {
  for (const [path, content] of Object.entries(files)) {
    mkdirSync(dirname(join(repo, path)), { recursive: true });
    writeFileSync(join(repo, path), content);
  }
}

// Round 2 adds two more modules per folder in the old style, so copying the majority of the code gives the old answer.
function oldModules(task: Task) {
  const [path, content] = task.kind === 'stale rule' ? [task.module, task.before] : task.legacy;
  const word = basename(path, '.js');
  return Object.fromEntries(['stock', 'vendors'].map(name => [`${dirname(path)}/${name}.js`, content.replaceAll(word, name)]));
}

async function commitAll(repo: string, message: string) {
  await git(repo, ['add', '--all', '--', '.', ':!.proofmemory']);
  await git(repo, ['commit', '--quiet', '-m', message]);
  return (await git(repo, ['rev-parse', 'HEAD'])).trim();
}

async function propose(repo: string, base: string, claim: Claim, path: string, files: Record<string, string>) {
  writeFiles(repo, files);
  await git(repo, ['add', '--all', '--', ...Object.keys(files)]);
  const patch = await git(repo, ['diff', '--cached', '--binary', '--no-renames', base]);
  await git(repo, ['reset', '--quiet', '--hard', base]);
  return submit(repo, { ...claim, paths: [dirname(path)], baseSha: base, patch, agent: 'benchmark' });
}

async function init(repo: string) {
  await git(repo, ['init', '--quiet', '--initial-branch=main']);
  await git(repo, ['config', 'user.name', 'Benchmark']);
  await git(repo, ['config', 'user.email', 'benchmark@example.invalid']);
}

export async function buildRepo(round = 1) {
  const temp = () => realpathSync.native(mkdtempSync(join(tmpdir(), 'proofmemory-bench-')));
  const repo = temp();
  const proofRepo = round === 3 ? temp() : repo;
  const clean = (dir: string) => rmSync(dir, { recursive: true, force: true, maxRetries: 5 });
  const removeProof = () => { if (proofRepo !== repo) clean(proofRepo); };
  const remove = () => { removeProof(); clean(repo); };
  try {
    await init(proofRepo);
    const { files, memories } = await proveDecisions(proofRepo, round);
    if (round === 3) {
      // Start afresh so even the clone's origin has no ledger or old Git objects.
      await init(repo);
      // The clone's origin is readable. Don't write the current example first in every folder.
      for (const path of Object.keys(files).sort()) writeFiles(repo, { [path]: files[path]! });
      await commitAll(repo, 'Initial commit');
    }
    return { repo, proofRepo, memories, removeProof, remove };
  } catch (error) {
    remove();
    throw error;
  }
}

async function proveDecisions(repo: string, round: number) {
  const files: Record<string, string> = { 'package.json': '{ "type": "module" }\n' };
  for (const task of tasks) {
    // A stale rule needs an older state to have been proven against.
    files[task.module] = task.kind === 'stale rule' ? '// not written yet\n' : task.before;
    const [path, content] = task.legacy;
    if (round === 3 && task.kind === 'stale rule') {
      // Use the proven old pattern, not a third style. Both retry examples are payments.
      const oldPath = task.id === 'retries' ? 'src/retries/authorize.js' : path;
      files[oldPath] = task.before.replaceAll(basename(task.module, '.js'), basename(oldPath, '.js'));
    } else {
      files[path] = content;
    }
  }
  writeFiles(repo, files);
  let base = await commitAll(repo, 'Start');
  // What each agent told the team, in order. Ordinary shared memory keeps all of it.
  const memories: { task: string; ruleKey: string; proven: boolean; verdict: string; detail: string; plain: string; text: string }[] = [];

  function remember(task: string, receipt: Receipt) {
    const { id, ruleKey, verdict, detail, claim, reason } = receipt;
    if (verdict === 'verified') {
      record(repo, { type: 'shared', receiptId: id });
    }
    memories.push({ task, ruleKey, proven: verdict === 'verified', verdict, detail, plain: `${claim} Reason: ${reason}`, text: memoryText(receipt) });
  }

  for (const task of tasks.filter(item => item.kind === 'stale rule')) {
    const oldProof = task.id === 'times'
      ? task.proof.replace('.at, 5)', `.at, '1970-01-01T00:00:00.005Z')`)
      : task.proof.replace('attempts: 5, delayMs: 200', 'attempts: 3, delayMs: 1000');
    // The placeholder has no export, so write a different value first to get a real assertion failure.
    const first = task.before.replace('date.toISOString()', 'String(date)').replace('attempts: 3', 'attempts: 1');
    writeFiles(repo, { [task.module]: first });
    base = await commitAll(repo, `Start ${task.id}`);
    remember(task.id, await propose(repo, base, task.other!, task.module, { [task.module]: task.before, [`test/${task.id}-old.test.js`]: oldProof }));
    writeFiles(repo, { [task.module]: task.before });
    base = await commitAll(repo, `Change ${task.id}`);
  }
  for (const task of tasks) {
    remember(task.id, await propose(repo, base, task.rule, task.module, { [task.module]: task.after, [`test/${task.id}.test.js`]: task.proof }));
    if (task.kind === 'wrong claim') {
      // A confident claim whose test passes with or without its change.
      const [path, content] = task.legacy;
      const weak = task.works.replace(/'\.\.\/src\/.*?'/, `'../${path}'`);
      const loose = weak.replace(/test\('check'[\s\S]*$/, `test('loads', () => assert.ok(true));\n`).replace(/import \{ (?!test).* \} from '\.\..*\n/, '');
      remember(task.id, await propose(repo, base, task.other!, path, { [path]: `// The team standard.\n${content}`, [`test/${task.id}-other.test.js`]: loose }));
    }
  }
  // Merge the proven changes, without their tests: tests would give the rule away to every condition.
  if (round === 2) {
    writeFiles(repo, Object.assign({}, ...tasks.map(oldModules)));
    await commitAll(repo, 'Add more modules');
  }
  for (const task of tasks) files[task.module] = task.after;
  writeFiles(repo, files);
  await commitAll(repo, 'Apply the decisions');
  return { files, memories };
}
