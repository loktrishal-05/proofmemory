// The receipt ledger: append-only and hash-chained, kept in the project at .proofmemory/ledger.jsonl.
import { hash } from 'node:crypto';
import { mkdirSync, readFileSync, rmSync, statSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { appendLine, canonicalJson, InvalidLedgerJson, loadLines, verifyChain } from './vendor/ledger.ts';
import type { LedgerRecord } from './vendor/ledger.ts';

export type TestFile = { path: string; content: string };

export type Receipt = LedgerRecord & {
  type: 'receipt';
  id: string;
  ruleKey: string;
  claim: string;
  reason: string;
  paths: string[];
  baseSha: string;
  agent: string;
  flaky?: boolean;
  policy: number;
  patchHash: string;
  verdict: 'verified' | 'rejected' | 'inconclusive';
  detail: string;
  tests: TestFile[];
  evidence?: Record<string, unknown>;
};

export type Status = 'verified' | 'rejected' | 'inconclusive' | 'shared' | 'superseded' | 'revoked';

const staleLockMs = 30_000;

export function proofRuns(flaky = false) {
  return flaky ? 20 : 3;
}

export function ledgerPath(repo: string) {
  return join(repo, '.proofmemory', 'ledger.jsonl');
}

type Identity = Pick<Receipt, 'ruleKey' | 'claim' | 'reason' | 'paths' | 'baseSha' | 'flaky' | 'patchHash' | 'policy'>;

export function receiptId({ ruleKey, claim, reason, paths, baseSha, flaky, patchHash, policy }: Identity) {
  const content = canonicalJson({ ruleKey, claim, reason, paths, baseSha, flaky, patchHash, policy });
  return `PM-${hash('sha256', content).slice(0, 16)}`;
}

function checkChain(repo: string) {
  let lines;
  try {
    lines = loadLines(ledgerPath(repo));
  } catch (error) {
    if (!(error instanceof InvalidLedgerJson)) {
      throw error;
    }
    const { records, firstBadSeq } = error;
    const reason = verifyChain(records).reason ?? error.message;
    return { ok: false, records, firstBadSeq, reason, droppedTail: false };
  }
  const { records, droppedTail } = lines;
  const chain = verifyChain(records);
  if (chain.ok && droppedTail) {
    // The vendor reader drops any unterminated line. Only torn JSON is safe to discard.
    const data = readFileSync(ledgerPath(repo), 'utf8');
    const tail = data.slice(data.lastIndexOf('\n') + 1);
    try {
      JSON.parse(tail);
    } catch (error) {
      // Only recover an object cut off at EOF. Preserve earlier syntax errors or unknown diagnostics.
      const { message } = error as SyntaxError;
      const position = / at position (\d+)(?: \(line \d+ column \d+\))?$/.exec(message);
      const atEnd = message === 'Unexpected end of JSON input' || Number(position?.[1]) === tail.length;
      if (tail.startsWith('{') && atEnd) {
        return { ...chain, records, droppedTail };
      }
      return { ok: false, firstBadSeq: records.length + 1, reason: 'Invalid ledger JSON', records, droppedTail };
    }
    return { ok: false, firstBadSeq: records.length + 1, reason: 'Complete ledger record missing its final newline', records, droppedTail };
  }
  return { ...chain, records, droppedTail };
}

export function checkReceipt(receipt: Receipt) {
  const { ruleKey, claim, reason, paths, baseSha, patchHash, policy, evidence } = receipt;
  if ([ruleKey, claim, reason, paths, baseSha, patchHash, policy].every(field => field !== undefined)
      && receipt.id !== receiptId(receipt)) {
    return 'Receipt ID does not match its content';
  }
  if (receipt.verdict !== 'verified') {
    return;
  }
  const before = evidence?.withoutChange;
  const after = evidence?.withChange;
  if (receipt.flaky !== undefined && typeof receipt.flaky !== 'boolean') {
    return 'Invalid flaky flag';
  }
  if (!Array.isArray(before) || before.length !== proofRuns(receipt.flaky)
      || !before.every((run, i) => run?.seed === i + 1)
      || !before.some(run => run?.outcome === 'fail')
      || !before.every(run => run?.outcome === 'fail' || (receipt.flaky === true && run?.outcome === 'pass'))) {
    return 'Verified receipt lacks valid failure evidence without the change';
  }
  if (!Array.isArray(after) || after.length !== before.length
      || !after.every((run, i) => run?.outcome === 'pass' && run.seed === before[i].seed)) {
    return 'Verified receipt lacks passing evidence with the change for every seed';
  }
}

export function audit(repo: string, found: History = new Map()) {
  const chain = checkChain(repo);
  if (!chain.ok) {
    return chain;
  }
  for (const entry of chain.records) {
    const reason = applyEntry(found, entry) ?? (entry.type === 'receipt' && checkReceipt(entry as Receipt));
    if (reason) {
      return { ...chain, ok: false, firstBadSeq: entry.seq, reason };
    }
  }
  return chain;
}

function readRecords(repo: string) {
  const { ok, reason, firstBadSeq, records } = checkChain(repo);
  if (!ok) {
    throw new Error(`The ledger was changed at line ${firstBadSeq}: ${reason}. Run "proofmemory audit"`);
  }
  return records;
}

// Writes are short, so a lock older than 30 seconds belongs to a process that died.
function lock(path: string) {
  const deadline = Date.now() + staleLockMs + 5000;
  while (true) {
    try {
      writeFileSync(path, String(process.pid), { flag: 'wx' });
      return;
    } catch (error) {
      const code = (error as NodeJS.ErrnoException).code ?? '';
      if (!['EEXIST', 'EPERM', 'EBUSY'].includes(code) || Date.now() > deadline) {
        throw error;
      }
    }
    const age = Date.now() - (statSync(path, { throwIfNoEntry: false })?.mtimeMs ?? Date.now());
    if (age > staleLockMs) {
      rmSync(path, { force: true });
    }
    Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 25);
  }
}

export function withFileLock<T>(path: string, write: () => T) {
  mkdirSync(dirname(path), { recursive: true });
  lock(`${path}.lock`);
  try {
    return write();
  } finally {
    rmSync(`${path}.lock`, { force: true });
  }
}

export function record(repo: string, entry: object, shouldAppend?: () => boolean) {
  const path = ledgerPath(repo);
  return withFileLock(path, () => {
    readRecords(repo);
    if (shouldAppend && !shouldAppend()) {
      return;
    }
    return appendLine(path, entry);
  });
}

type History = Map<string, { receipt: Receipt; status: Status; confirmedBy?: 'reported' | 'meko'; successor?: string }>;

// Invalid transitions leave the current status intact. Audit also reports the first one.
function applyEntry(found: History, entry: LedgerRecord) {
  if (entry.type === 'receipt') {
    const receipt = entry as Receipt;
    if (typeof receipt.id !== 'string' || !receipt.id || !['verified', 'rejected', 'inconclusive'].includes(receipt.verdict)) {
      return 'Invalid receipt ID or verdict';
    }
    const prior = found.get(receipt.id);
    if (prior && prior.status !== 'inconclusive') {
      return `Duplicate receipt after ${prior.status}`;
    }
    found.set(receipt.id, { receipt, status: receipt.verdict });
    return;
  }
  if (entry.type === 'note' && entry.receiptId === undefined) {
    return;
  }
  const target = typeof entry.receiptId === 'string' && found.get(entry.receiptId);
  if (!target) {
    return 'Event refers to an unknown receipt';
  }
  if (entry.type === 'revoked') {
    if (target.status === 'revoked') {
      return 'Receipt already revoked';
    }
    target.status = 'revoked';
    return;
  }
  if (entry.type !== 'shared') {
    return 'Unknown receipt event';
  }
  if (target.status !== 'verified') {
    return `Cannot share a ${target.status} receipt`;
  }
  for (const other of found.values()) {
    if (other.status === 'shared' && other.receipt.ruleKey === target.receipt.ruleKey) {
      other.status = 'superseded';
      other.successor = target.receipt.id;
    }
  }
  target.status = 'shared';
  // Only a valid transition can attest to promotion. Legacy "person" records are reports.
  target.confirmedBy = entry.confirmedBy === 'meko' ? 'meko' : 'reported';
}

export function receipts(repo: string) {
  const found: History = new Map();
  for (const entry of readRecords(repo)) {
    applyEntry(found, entry);
  }
  return found;
}

export function findReceipt(repo: string, id: string) {
  return receipts(repo).get(id)?.receipt;
}
