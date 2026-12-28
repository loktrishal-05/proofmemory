// The receipt ledger: append-only and hash-chained, kept in the project at .proofmemory/ledger.jsonl.
import { mkdirSync, readFileSync, rmSync, statSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { appendLine, loadLines, verifyChain } from './vendor/ledger.ts';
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
  patchHash: string;
  verdict: 'verified' | 'rejected' | 'inconclusive';
  detail: string;
  tests: TestFile[];
  evidence?: Record<string, unknown>;
};

export type Status = 'verified' | 'rejected' | 'inconclusive' | 'shared' | 'superseded' | 'revoked';

const staleLockMs = 30_000;

export function ledgerPath(repo: string) {
  return join(repo, '.proofmemory', 'ledger.jsonl');
}

export function audit(repo: string) {
  const { records, droppedTail } = loadLines(ledgerPath(repo));
  const chain = verifyChain(records);
  if (chain.ok && droppedTail) {
    // The vendor reader drops any unterminated line. Only torn JSON is safe to discard.
    const data = readFileSync(ledgerPath(repo), 'utf8');
    const tail = data.slice(data.lastIndexOf('\n') + 1);
    try {
      JSON.parse(tail);
    } catch {
      return { ...chain, records, droppedTail };
    }
    return { ok: false, firstBadSeq: records.length + 1, reason: 'Complete ledger record missing its final newline', records, droppedTail };
  }
  return { ...chain, records, droppedTail };
}

function readRecords(repo: string) {
  const { ok, reason, firstBadSeq, records } = audit(repo);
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

export function record(repo: string, entry: object, shouldAppend?: () => boolean) {
  const path = ledgerPath(repo);
  mkdirSync(join(repo, '.proofmemory'), { recursive: true });
  lock(`${path}.lock`);
  try {
    readRecords(repo);
    if (shouldAppend && !shouldAppend()) {
      return;
    }
    return appendLine(path, entry);
  } finally {
    rmSync(`${path}.lock`, { force: true });
  }
}

// Later events decide the status. Only a promotion, which a human confirms, can replace an older rule.
export function receipts(repo: string) {
  const found = new Map<string, { receipt: Receipt; status: Status }>();
  for (const entry of readRecords(repo)) {
    if (entry.type === 'receipt') {
      const receipt = entry as Receipt;
      found.set(receipt.id, { receipt, status: receipt.verdict });
      continue;
    }
    const target = found.get(String(entry.receiptId));
    if (!target) {
      continue;
    }
    if (entry.type === 'revoked') {
      target.status = 'revoked';
    }
    if (entry.type === 'shared' && (target.status === 'verified' || target.status === 'shared')) {
      for (const other of found.values()) {
        if (other.status === 'shared' && other.receipt.ruleKey === target.receipt.ruleKey) {
          other.status = 'superseded';
        }
      }
      target.status = 'shared';
    }
  }
  return found;
}

export function findReceipt(repo: string, id: string) {
  return receipts(repo).get(id)?.receipt;
}
