import { InvalidInput } from './gate.ts';
import type { Receipt } from './store.ts';

export type ContextOptions = {
  explain?: boolean;
  brief?: boolean;
  maxResponseBytes?: number;
  maxBytes?: number;
  limit?: number;
};

type BriefRule = Pick<Receipt, 'id' | 'ruleKey' | 'claim' | 'paths'>;
type Rule = BriefRule & {
  reason: string;
  provenBy: string;
  confirmedBy?: 'reported' | 'meko';
};

type Warning = { id: string; ruleKey: string; why: string };
type Diagnostics = {
  events?: { id: string; status: string; successor?: string; current?: string | null; currentCheck?: string }[];
  ref: string;
  commit?: string;
  source: 'meko' | 'caller';
  localReceiptIds?: string[];
  notTrueHere: Warning[];
  couldNotCheck: Warning[];
  missingReceiptIds: string[];
  nextSteps: string[];
  ignoredWithoutReceipt: number;
};

type Omission = { id: string; why: string } | { standard: number; why: string };

// Only brief, explained and response-limited calls include the pinned commit. Keep
// the original pretty-printed JSON for existing callers.
export function serializeRecall(answer: { commit?: string }) {
  return JSON.stringify(answer, null, answer.commit ? 0 : 2);
}

export function packRecall(
  diagnostics: Diagnostics,
  eligible: Rule[],
  standards: string[],
  withheld: Pick<Rule, 'claim' | 'reason'>[],
  { brief, maxResponseBytes, maxBytes, limit = 5 }: ContextOptions,
) {
  // The legacy content budget still charges reasons even when brief hides them.
  let remaining = maxBytes ?? Infinity;
  function reserve(count: number, bytes: number) {
    if (count >= limit) {
      return 'over the limit';
    }
    if (bytes > remaining) {
      return 'over the byte budget';
    }
    remaining -= bytes;
  }

  const hidden = [...withheld];
  const candidates: Rule[] = [];
  const omitted: Omission[] = [];
  for (const rule of eligible) {
    const bytes = Buffer.byteLength(rule.claim ?? '') + Buffer.byteLength(rule.reason ?? '');
    const why = reserve(candidates.length, bytes);
    if (why) {
      omitted.push({ id: rule.id, why });
      hidden.push(rule);
    } else {
      candidates.push(rule);
    }
  }

  function quotes(text: string, { claim, reason }: Pick<Rule, 'claim' | 'reason'>) {
    return (claim && text.includes(claim)) || (reason && text.includes(reason));
  }

  const guides: { standard: number; text: string; references: Rule[] }[] = [];
  for (const [standard, text] of standards.entries()) {
    const quoted = hidden.some(rule => quotes(text, rule));
    const why = quoted ? 'quotes a withheld rule' : reserve(guides.length, Buffer.byteLength(text));
    if (!why) {
      const references = maxResponseBytes === undefined ? [] : candidates.filter(rule => quotes(text, rule));
      guides.push({ standard, text, references });
    } else if (maxBytes !== undefined || maxResponseBytes !== undefined) {
      omitted.push({ standard, why });
    }
  }

  function visible(rule: Rule): BriefRule & Partial<Rule> {
    const { id, ruleKey, claim, paths } = rule;
    return brief ? { id, ruleKey, claim, paths } : rule;
  }

  const excluded = new Set<Rule | number>();
  function render() {
    const rules = [];
    const omissions = [...omitted];
    const over = 'over the response byte budget';
    for (const rule of candidates) {
      if (excluded.has(rule)) {
        omissions.push({ id: rule.id, why: over });
      } else {
        rules.push(visible(rule));
      }
    }
    const excerpts = [];
    for (const { standard, text, references } of guides) {
      if (references.some(rule => excluded.has(rule))) {
        omissions.push({ standard, why: 'quotes a withheld rule' });
      } else if (excluded.has(standard)) {
        omissions.push({ standard, why: over });
      } else {
        excerpts.push(text);
      }
    }
    const { ref, commit, source, ignoredWithoutReceipt, events, ...warnings } = diagnostics;
    const explained = events?.map(event => event.status === 'passed' && !rules.some(rule => rule.id === event.id)
      ? { ...event, status: 'omitted' } : event);
    return {
      ref,
      ...(commit && { commit }),
      source,
      rules,
      ...warnings,
      ...(explained && { events: explained }),
      omitted: omissions,
      approvedStandards: source === 'meko' ? excerpts : [],
      unverifiedGuidance: source === 'caller' ? excerpts : [],
      omittedStandards: standards.length - excerpts.length,
      ignoredWithoutReceipt,
    };
  }

  if (maxResponseBytes === undefined) {
    return render();
  }
  // At most five rules and five excerpts reach the public renderer. Prefer
  // earlier items. A short excerpt can cost less than its omission warning.
  const items = [...candidates, ...guides.map(guide => guide.standard)];
  const costs = items.map(item => Buffer.byteLength(JSON.stringify(
    typeof item === 'number' ? standards[item] : visible(item),
  )));
  function fit(index: number, available: number): ReturnType<typeof render> | undefined {
    // Prune impossible combinations before serializing the complete answer.
    if (available < 0) {
      return;
    }
    if (index === items.length) {
      const answer = render();
      return Buffer.byteLength(serializeRecall(answer)) <= maxResponseBytes! ? answer : undefined;
    }
    const included = fit(index + 1, available - costs[index]!);
    if (included) {
      return included;
    }
    const item = items[index]!;
    excluded.add(item);
    const result = fit(index + 1, available);
    excluded.delete(item);
    return result;
  }
  const answer = fit(0, maxResponseBytes - Buffer.byteLength(JSON.stringify({ ...diagnostics, omitted })));
  if (!answer) {
    throw new InvalidInput('maxResponseBytes is too small for mandatory recall warnings and omissions');
  }
  return answer;
}
