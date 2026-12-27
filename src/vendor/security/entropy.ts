// Copied from FlakeLedger (github.com/loktrishal-05/flakeledger), src/security/entropy.ts
// Commit 8b18ea0e1cf1e5013eef312578b6496c168b67a9. Apache-2.0, Copyright 2026 Loktrishal k.
// Changes in ProofMemory: this header only.
export function entropy(value: string) {
  const counts = new Map<string, number>();
  for (const char of value) counts.set(char, (counts.get(char) ?? 0) + 1);
  let bits = 0;
  for (const count of counts.values()) {
    const p = count / value.length;
    bits -= p * Math.log2(p);
  }
  return bits;
}
