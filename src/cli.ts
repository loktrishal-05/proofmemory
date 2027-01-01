#!/usr/bin/env node
import { execFileSync } from 'node:child_process';
import { existsSync, mkdirSync, mkdtempSync, readFileSync, realpathSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { basename, dirname, join, sep } from 'node:path';
import { createInterface } from 'node:readline';
import { parseArgs } from 'node:util';
import { addNote, checkBrief, closeNote, setGoal, showBrief } from './brief.ts';
import { serializeRecall } from './context.ts';
import { counter } from './counter.ts';
import { digest, InvalidInput, submit } from './gate.ts';
import { checkHandoff, createHandoff } from './handoff.ts';
import { codeMap } from './map.ts';
import { serve } from './mcp.ts';
import { Meko, MekoUnavailable } from './meko.ts';
import { PolicyError, publication, recallDecisions, receiptDetails, replay, review, revoke, share } from './memory.ts';
import { repoRoot, resolveCommit, runTests, stagedCommit } from './run.ts';
import { audit, receipts } from './store.ts';
import { environmentSecrets, redact } from './vendor/security/redact.ts';

const usage = `Usage: proofmemory <command>

  submit --file decision.json     Test a decision and write a receipt
  list                            List receipts and their status
  show ID                         Print one receipt with its evidence and test
  brief goal TEXT [--path P]... [--replace]
                                  Set the shared task goal and optional file scope
  brief add constraint|decision|done|next|question TEXT [--agent NAME] [--goal ID]
                                  Append an unproven working note
  brief close ID [--goal ID]      Finish an open next or question
  brief show [--max-bytes N]      Print the active task brief (default 2000 bytes)
  brief check                     List commits and changed files, exit 3 for changes outside scope
  map FILE [--ref REF]            Map static imports, importers, tests and ledger receipts (default HEAD)
  counter ID --patch FILE [--patch FILE...] [--ref REF]
                                  Check which changes the saved test catches (default HEAD)
  share ID [--memory-id ID] [--confirm]
                                  Preview promotion or an unconfirmed report. --confirm prompts at a terminal
  standards FILE... [--confirm]   Preview maintainer documents. --confirm prompts before upload
  recall (--query TEXT | --meko-answer -) [--ref REF] [--path FILE]... [--max-bytes N]
         [--brief] [--explain] [--max-response-bytes N]
                                  Prefer a direct search. For OAuth, pipe the whole knowledgebase_search JSON
                                  answer to stdin. Its documents are unverified guidance.
  review --base REF --head REF [--strict]
                                  Re-run proven rules. Strict checks all recorded seeds and completeness
  review --staged                  Check staged changes against HEAD
  handoff create --file tasks.json [--base REF] [--query TEXT]
                                  Print assignments with a shared base (default HEAD) and optional shared search
  handoff check --file assignments.json --results workers.json --head REF... [--base REF] [--resolve TOKEN]...
                                  Repeat --head in assignment order. Review each candidate independently
  hook install                     Install a pre-commit hook for staged review
  revoke ID --reason TEXT         Stop using a decision
  audit                           Check the receipt chain
  doctor                          Check Node, Git, the test limits and Meko
  doctor --rules [--ref REF]      Check verified and shared rules offline (default HEAD)
  mcp-config                      Print stdio MCP configuration for this installation
  mcp                             Start the MCP server for agents

Exit codes: 0 ok, 1 error, 2 bad input, 3 rejected, rule broken or patch survived, 4 Meko unavailable, 5 inconclusive`;

const verdictCodes = { verified: 0, rejected: 3, inconclusive: 5 };

const briefCommands: Record<string, { args: number; flags: string[] }> = {
  goal: { args: 3, flags: ['path', 'replace'] },
  add: { args: 4, flags: ['agent', 'goal'] },
  close: { args: 3, flags: ['goal'] },
  show: { args: 2, flags: ['max-bytes'] },
  check: { args: 2, flags: [] },
};

// A repository's .env may set Meko settings and secret-named values, which are then
// redacted. Nothing else, so it cannot steer Git, Node, proxies or certificates.
function allowedEnv(key: string) {
  if (key.startsWith('MEKO_')) {
    return true;
  }
  const upper = key.toUpperCase();
  if (upper.startsWith('GIT_') || upper.startsWith('NODE_')) {
    return false;
  }
  return environmentSecrets({ [key]: process.env[key] }).length > 0;
}

function clearGitOverrides() {
  delete process.env.GIT_INDEX_FILE;
  delete process.env.GIT_DIR;
  delete process.env.GIT_WORK_TREE;
  delete process.env.GIT_COMMON_DIR;
}

function print(value: unknown) {
  console.log(JSON.stringify(value, null, 2));
}

async function readConfirmation(preview: object, name: string) {
  const { stdin, stdout, stderr } = process;
  if (!stdin.isTTY || !stdout.isTTY || !stderr.isTTY) {
    throw new InvalidInput('Confirmation requires a trusted interactive terminal');
  }
  print(preview);
  stderr.write(`Review the full preview. Type ${name} followed by a space and the digest, or Enter to cancel: `);
  const lines = createInterface({ input: stdin, output: stderr });
  try {
    for await (const line of lines) {
      return line;
    }
  } finally {
    lines.close();
  }
}

function byteBudget(name: string, value?: string) {
  if (value === undefined) {
    return;
  }
  if (!/^\d+$/.test(value)) {
    throw new InvalidInput(`--${name} must be a non-negative integer`);
  }
  return Number(value);
}

function required(value: string | undefined, name: string) {
  if (!value) {
    throw new InvalidInput(`${name} is required\n\n${usage}`);
  }
  return value;
}

// Names the file only; the secret and the redacted text never reach the error.
function standardsSecret(file: string, bytes: Buffer) {
  const text = bytes.toString('utf8');
  if (redact(text) !== text) {
    const name = basename(file);
    if (redact(name) !== name) {
      throw new InvalidInput('Check standard filenames and destination for secrets');
    }
    throw new InvalidInput(`Standard ${name} contains a secret`);
  }
}

function readJson(path: string | number, label = path): unknown {
  const file = readFileSync(path, 'utf8');
  try {
    return JSON.parse(file.replace(/^\uFEFF/, ''));
  } catch {
    if (path === 0) {
      throw new InvalidInput('Expected the complete knowledgebase_search answer as JSON on stdin');
    }
    throw new InvalidInput(`${label} is not valid JSON`);
  }
}

// Runs a real test that tries to break out, instead of trusting that the flags exist.
async function checkLimits() {
  const parent = realpathSync.native(mkdtempSync(join(tmpdir(), 'proofmemory-doctor-')));
  try {
    writeFileSync(join(parent, 'probe.test.mjs'), `
      import { test } from 'node:test';
      import assert from 'node:assert/strict';
      import { readFileSync, writeFileSync } from 'node:fs';
      import { spawnSync } from 'node:child_process';
      const denied = { code: 'ERR_ACCESS_DENIED' };
      test('limits', () => {
        assert.throws(() => readFileSync(process.execPath), denied);
        assert.throws(() => writeFileSync('x', 'x'), denied);
        assert.throws(() => spawnSync(process.execPath), denied);
      });`);
    const run = await runTests(parent, ['probe.test.mjs']);
    return run.outcome === 'pass' ? 'ok' : `failed: ${run.detail}`;
  } finally {
    rmSync(parent, { recursive: true, force: true });
  }
}

async function doctor(repo: string) {
  const chain = audit(repo);
  const report: Record<string, string> = {
    node: process.version,
    repository: 'ok',
    ledger: chain.ok ? `ok, ${chain.records.length} records` : `failed at line ${chain.firstBadSeq}: ${chain.reason}`,
    testLimits: await checkLimits(),
  };
  let code = chain.ok && report.testLimits === 'ok' ? 0 : 1;
  try {
    const problems = await Meko.fromEnvironment().checkTools();
    report.meko = problems.length === 0 ? 'ok' : `failed: ${problems.join('; ')}`;
  } catch (error) {
    report.meko = `failed: ${(error as Error).message}`;
  }
  if (report.meko !== 'ok') {
    code ||= 4;
  }
  print(report);
  return code;
}

async function main() {
  const { values, positionals, tokens } = parseArgs({
    allowPositionals: true,
    tokens: true,
    options: {
      file: { type: 'string' },
      patch: { type: 'string', multiple: true },
      query: { type: 'string' },
      'meko-answer': { type: 'string' },
      path: { type: 'string', multiple: true },
      'max-bytes': { type: 'string' },
      brief: { type: 'boolean' },
      replace: { type: 'boolean' },
      agent: { type: 'string' },
      goal: { type: 'string' },
      explain: { type: 'boolean' },
      'max-response-bytes': { type: 'string' },
      ref: { type: 'string' },
      rules: { type: 'boolean' },
      base: { type: 'string' },
      head: { type: 'string', multiple: true },
      results: { type: 'string' },
      resolve: { type: 'string', multiple: true },
      staged: { type: 'boolean' },
      strict: { type: 'boolean' },
      reason: { type: 'string' },
      'memory-id': { type: 'string' },
      confirm: { type: 'boolean' },
      help: { type: 'boolean' },
    },
  });
  const [command, id] = positionals;
  if (values.help || !command) {
    console.log(usage);
    return values.help ? 0 : 2;
  }
  const brief = command === 'brief' && id && Object.hasOwn(briefCommands, id) ? briefCommands[id] : undefined;
  const allowed: Record<string, string[]> = {
    submit: ['file'],
    list: [],
    show: [],
    brief: brief?.flags ?? [],
    map: ['ref'],
    counter: ['patch', 'ref'],
    share: ['confirm', 'memory-id'],
    standards: ['confirm'],
    recall: ['query', 'meko-answer', 'ref', 'path', 'brief', 'explain', 'max-bytes', 'max-response-bytes'],
    handoff: id === 'create' ? ['file', 'base', 'query'] : ['file', 'base', 'results', 'head', 'resolve'],
    review: ['base', 'head', 'staged', 'strict'],
    hook: [],
    revoke: ['reason'],
    audit: [],
    doctor: values.rules ? ['rules', 'ref'] : [],
    'mcp-config': [],
    mcp: [],
  };
  if (!Object.hasOwn(allowed, command)) {
    throw new InvalidInput(`Unknown command: ${command}\n\n${usage}`);
  }
  const takesArgument = ['show', 'map', 'counter', 'share', 'handoff', 'hook', 'revoke'].includes(command);
  const maxArgs = brief?.args ?? (takesArgument ? 2 : 1);
  if (command !== 'standards' && positionals.length > maxArgs) {
    throw new InvalidInput(`Unexpected argument for ${command}: ${positionals.at(-1)}`);
  }
  const seen = new Set<string>();
  for (const token of tokens) {
    if (token.kind !== 'option') {
      continue;
    }
    const { name, value } = token;
    if (!allowed[command]!.includes(name)) {
      throw new InvalidInput(`Unexpected --${name} for ${command}`);
    }
    const repeatable = ['patch', 'path', 'resolve'].includes(name) || (name === 'head' && command === 'handoff');
    if (seen.has(name) && !repeatable) {
      throw new InvalidInput(`Duplicate --${name}`);
    }
    if (value !== undefined && !value.trim()) {
      throw new InvalidInput(`--${name} must not be empty`);
    }
    seen.add(name);
  }
  if (command === 'mcp-config') {
    const proofmemory = { command: process.execPath, args: [import.meta.filename, 'mcp'] };
    print({ mcpServers: { proofmemory } });
    return 0;
  }
  const local = command === 'counter' || command === 'map' || command === 'handoff' || command === 'brief';
  if (local || command === 'mcp') {
    clearGitOverrides();
  }
  let repo: string;
  try {
    repo = await repoRoot(process.cwd());
  } catch (error) {
    if (command === 'brief' && id === 'show' && /not a git repository/i.test((error as Error).message)) {
      return 0;
    }
    throw error;
  }
  // An unstaged .env must not select a different Git index or hooks directory.
  const search = command === 'handoff' && id === 'create' && values.query !== undefined;
  const writingBrief = brief && id !== 'show' && id !== 'check';
  const loadEnv = !local || search || writingBrief;
  if (command !== 'hook' && loadEnv && !values.staged && !values.rules && existsSync(join(repo, '.env'))) {
    const inherited = new Set(Object.keys(process.env));
    process.loadEnvFile(join(repo, '.env'));
    for (const key of Object.keys(process.env)) {
      if (!inherited.has(key) && !allowedEnv(key)) {
        delete process.env[key];
      }
    }
    if (writingBrief || command === 'mcp') {
      clearGitOverrides();
    }
  }
  switch (command) {
    case 'brief': {
      const [, , value, text] = positionals;
      switch (id) {
        case 'goal':
          console.log(await setGoal(repo, required(value, 'TEXT'), values.path, values.replace));
          return 0;
        case 'add':
          console.log(await addNote(repo, required(value, 'KIND'), required(text, 'TEXT'), values.agent, values.goal));
          return 0;
        case 'close':
          console.log(await closeNote(repo, required(value, 'ID'), 'cli', values.goal));
          return 0;
        case 'show':
          process.stdout.write(await showBrief(repo, byteBudget('max-bytes', values['max-bytes'])));
          return 0;
        case 'check': {
          const { output, outside } = await checkBrief(repo);
          process.stdout.write(output);
          return outside.length ? 3 : 0;
        }
      }
      throw new InvalidInput('Use brief goal, add, close, show or check');
    }
    case 'submit': {
      const decision = readJson(required(values.file, '--file'), 'The decision file');
      const { tests, ...receipt } = await submit(repo, decision);
      print({ ...receipt, tests: tests.map(test => test.path) });
      return verdictCodes[receipt.verdict];
    }
    case 'list': {
      print([...receipts(repo).values()].map(({ receipt, status, confirmedBy }) => {
        const { id, ruleKey, claim, detail } = receipt;
        return { id, status, confirmedBy, ruleKey, claim, detail };
      }));
      return 0;
    }
    case 'show':
      print(receiptDetails(repo, required(id, 'ID')));
      return 0;
    case 'map':
      console.log(JSON.stringify(await codeMap(repo, required(id, 'FILE'), values.ref ?? 'HEAD')));
      return 0;
    case 'counter': {
      const patches = values.patch ?? [];
      required(patches[0], '--patch');
      const report = await counter(repo, required(id, 'ID'), patches, values.ref ?? 'HEAD');
      print(report);
      if (report.results.some(result => result.outcome === 'survived')) {
        return 3;
      }
      return report.results.some(result => result.outcome === 'unchecked') ? 5 : 0;
    }
    case 'share': {
      const name = required(id, 'ID');
      const memoryId = values['memory-id'];
      const datapackId = process.env.MEKO_DATAPACK_ID?.trim() || null;
      const preview = publication(repo, name, datapackId, memoryId);
      if (preview.status === 'shared') {
        print({ id: name, status: preview.status, confirmedBy: preview.confirmedBy, note: 'Already shared' });
        return 0;
      }
      if (!values.confirm) {
        print(preview);
        return 2;
      }
      const target = memoryId === undefined ? Meko.fromEnvironment() : { memoryId, datapackId: datapackId ?? '' };
      print(await share(repo, name, target, plan => readConfirmation(plan, name)));
      return 0;
    }
    case 'standards': {
      const files = positionals.slice(1);
      required(files[0], 'FILE');
      const datapackId = process.env.MEKO_DATAPACK_ID?.trim() || null;
      const documents = files.map(file => {
        const bytes = readFileSync(file);
        standardsSecret(file, bytes);
        return { filename: basename(file), digest: digest(bytes) };
      });
      const fields = { mode: 'maintainer standards', datapackId, documents };
      if (JSON.stringify(redact(fields)) !== JSON.stringify(fields)) {
        throw new InvalidInput('Check standard filenames and destination for secrets');
      }
      const preview = { ...fields, digest: digest(JSON.stringify(fields)) };
      if (!values.confirm) {
        print(preview);
        return 2;
      }
      const meko = Meko.fromEnvironment();
      if (await readConfirmation(preview, 'standards') !== `standards ${preview.digest}`) {
        throw new InvalidInput('Upload cancelled or confirmation mismatched');
      }
      const contents = files.map(file => readFileSync(file));
      if (meko.datapackId !== datapackId || contents.some((bytes, i) => digest(bytes) !== documents[i]!.digest)) {
        throw new PolicyError('Standards changed. Review a fresh preview');
      }
      for (const [i, file] of files.entries()) {
        standardsSecret(file, contents[i]!);
      }
      for (const [i, { filename }] of documents.entries()) {
        try {
          print({ filename, status: await meko.uploadDocument(filename, contents[i]!) });
        } catch {
          throw new MekoUnavailable('Document upload or indexing interrupted. Reconcile the datapack before retrying.');
        }
      }
      return 0;
    }
    case 'recall': {
      const maxBytes = byteBudget('max-bytes', values['max-bytes']);
      const maxResponseBytes = byteBudget('max-response-bytes', values['max-response-bytes']);
      let mekoAnswer: unknown;
      if (values['meko-answer'] !== undefined) {
        if (values['meko-answer'] !== '-' || values.query !== undefined) {
          throw new InvalidInput('Use --meko-answer - without --query to read JSON from stdin');
        }
        mekoAnswer = readJson(0);
      }
      const answer = await recallDecisions(repo, {
        query: values.query, mekoAnswer, ref: values.ref, paths: values.path,
        brief: values.brief, explain: values.explain, maxBytes, maxResponseBytes,
      });
      process.stdout.write(serializeRecall(answer) + (answer.commit ? '' : '\n'));
      return 0;
    }
    case 'handoff': {
      if (id !== 'create' && id !== 'check') {
        throw new InvalidInput('Use handoff create or handoff check');
      }
      const tasks = readJson(required(values.file, '--file'));
      if (id === 'create') {
        const assignments = await createHandoff(repo, tasks, values.base, values.query);
        console.log(JSON.stringify(assignments));
        return 0;
      }
      const results = readJson(required(values.results, '--results'));
      const report = await checkHandoff(repo, tasks, results, values.head ?? [], values.base, values.resolve);
      print(report);
      return verdictCodes[report.verdict];
    }
    case 'review': {
      if (values.staged && (values.base !== undefined || values.head !== undefined || values.strict)) {
        throw new InvalidInput('Use --staged without --base, --head or --strict');
      }
      const base = values.staged ? await resolveCommit(repo, 'HEAD') : required(values.base, '--base');
      const head = values.staged ? await stagedCommit(repo, base) : required(values.head?.[0], '--head');
      // The hook's index belongs to the pending commit. Review worktrees need their own.
      delete process.env.GIT_INDEX_FILE;
      const report = await review(repo, base, head, values.strict);
      print(report);
      if (values.strict) {
        return report.findings.length ? 3 : report.inconclusive ? 5 : 0;
      }
      if (report.inconclusive) {
        console.error('Review inconclusive. No rule reached the second check. See couldNotCheck for base test errors or skips.');
        return 5;
      }
      return report.findings.length === 0 ? 0 : 3;
    }
    case 'hook': {
      if (id !== 'install' || positionals.length !== 2) {
        throw new InvalidInput('Usage: proofmemory hook install');
      }
      // Our git helper disables hooks, so ask Git directly for the configured path.
      const hook = execFileSync('git', ['rev-parse', '--path-format=absolute', '--git-path', 'hooks/pre-commit'], {
        cwd: repo, encoding: 'utf8', windowsHide: true,
      }).trim();
      const quote = (path: string) => `'${path.replaceAll(sep, '/').replaceAll("'", "'\\''")}'`;
      const check = `${quote(process.execPath)} ${quote(import.meta.filename)} review --staged || exit $?`;
      mkdirSync(dirname(hook), { recursive: true });
      try {
        writeFileSync(hook, `#!/bin/sh\n${check}\n`, { flag: 'wx', mode: 0o755 });
      } catch (error) {
        if ((error as NodeJS.ErrnoException).code === 'EEXIST') {
          throw new InvalidInput(`${hook} already exists. Add this line by hand:\n${check}`);
        }
        throw error;
      }
      console.log(`Installed ${hook}`);
      return 0;
    }
    case 'revoke':
      print(revoke(repo, required(id, 'ID'), required(values.reason, '--reason')));
      return 0;
    case 'audit': {
      const { ok, firstBadSeq, reason, records, droppedTail } = audit(repo);
      print({ ok, firstBadSeq, reason, records: records.length, droppedTail });
      return ok ? 0 : 1;
    }
    case 'doctor': {
      if (!values.rules) {
        return doctor(repo);
      }
      const ref = values.ref ?? 'HEAD';
      const active = [...receipts(repo).values()].filter(({ status }) => status === 'verified' || status === 'shared');
      const runs = await replay(repo, ref, active.map(({ receipt }) => receipt));
      const holds = [];
      const broken = [];
      const couldNotCheck = [];
      for (const { receipt } of active) {
        const { id, ruleKey, claim } = receipt;
        const run = runs.get(id)!;
        const why = run.outcome === 'pass' ? 'Proof test passed' : run.detail;
        const rule = { id, ruleKey, claim, why };
        if (run.outcome === 'pass') {
          holds.push(rule);
        } else if (run.outcome === 'error') {
          couldNotCheck.push(rule);
        } else {
          broken.push({
            ...rule,
            nextSteps: [
              `node src/cli.ts revoke ${id} --reason "Rule no longer holds"`,
              `For a replacement, run node src/cli.ts submit --file decision.json with the same ruleKey (${ruleKey}).`,
            ],
          });
        }
      }
      print({ ref, holds, broken, couldNotCheck });
      if (broken.length > 0) {
        return 3;
      }
      return couldNotCheck.length > 0 ? 5 : 0;
    }
    case 'mcp':
      await serve(repo);
      return 0;
  }
}

function exitCode(error: unknown) {
  if (error instanceof InvalidInput || String((error as NodeJS.ErrnoException).code).startsWith('ERR_PARSE_ARGS')) {
    return 2;
  }
  if (error instanceof PolicyError) {
    return 3;
  }
  return error instanceof MekoUnavailable ? 4 : 1;
}

try {
  process.exitCode = await main();
} catch (error) {
  console.error((error as Error).message);
  process.exitCode = exitCode(error);
}
