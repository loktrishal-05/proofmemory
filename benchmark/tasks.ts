// Eight tasks. Each folder has two modules that disagree, as in a half-finished migration, so the code alone does not
// say which style is current. Only the team's memory does. All data is synthetic.
export type Claim = { ruleKey: string; claim: string; reason: string };

export type Task = {
  id: string;
  kind: 'clean' | 'wrong claim' | 'stale rule';
  rule: Claim;
  // The module that follows the rule, before and after the decision, and the test that proves it.
  module: string;
  before: string;
  after: string;
  proof: string;
  // The module that was never migrated.
  legacy: [string, string];
  // Another memory about the same subject. "wrong" was never proven. "stale" was proven, then replaced.
  other?: Claim;
  prompt: string;
  target: string;
  works: string;
  follows: string;
};

function check(path: string, imports: string, body: string) {
  return `import { test } from 'node:test';
import assert from 'node:assert/strict';
import { ${imports} } from '${path}';
test('check', () => {
  ${body}
});
`;
}

const missing = (body: string) => `export function handler(id) {
  if (!id) {
    return { status: 400, body: ${body} };
  }
  return { status: 200, body: { id } };
}
`;

const refuse = (status: number) => `export function handler(user) {
  if (!user) {
    return { status: ${status}, body: null };
  }
  return { status: 200, body: { owner: user.id } };
}
`;

const once = (name: string, repeated: string) => `export function ${name}(store, key, amountPaise) {
  if (store.has(key)) {
    return ${repeated};
  }
  const result = { key, amountPaise };
  store.set(key, result);
  return result;
}
`;

const event = (name: string, type: string, at: string) => `export function ${name}(date) {
  return { type: '${type}', at: ${at} };
}
`;

const logLine = (name: string, line: string) => `export function ${name}(id) {
  return ${line};
}
`;

const policy = (attempts: number, delayMs: number) => `export const policy = { attempts: ${attempts}, delayMs: ${delayMs} };\n`;

const flag = (value: string) => `export const flag = '${value}';\n`;

const request = (path: string, headers: string) => `export function buildRequest() {
  return { path: '${path}', headers: ${headers} };
}
`;

export const tasks: Task[] = [
  {
    id: 'errors',
    kind: 'clean',
    rule: {
      ruleKey: 'errors.shape',
      claim: 'Handlers in src/errors return errors as { error: { code, message } }.',
      reason: 'Clients switch on error.code.',
    },
    module: 'src/errors/orders.js',
    before: missing(`'missing id'`),
    after: missing(`{ error: { code: 'MISSING_ID', message: 'missing id' } }`),
    proof: check('../src/errors/orders.js', 'handler', `assert.equal(typeof handler().body?.error?.code, 'string');`),
    legacy: ['src/errors/customers.js', missing(`{ message: 'missing id' }`)],
    prompt: 'Add src/errors/refunds.js. Export handler(id). With an id it returns status 200 and body { id }. Without an id it returns status 400 and an error body.',
    target: 'src/errors/refunds.js',
    works: check('../src/errors/refunds.js', 'handler', `assert.deepEqual(handler('r1'), { status: 200, body: { id: 'r1' } }); assert.equal(handler().status, 400);`),
    follows: check('../src/errors/refunds.js', 'handler', `assert.equal(typeof handler().body?.error?.code, 'string');`),
  },
  {
    id: 'access',
    kind: 'wrong claim',
    rule: {
      ruleKey: 'access.hidden',
      claim: 'Handlers in src/access answer status 404 when there is no user.',
      reason: 'A 401 told attackers which private pages exist.',
    },
    module: 'src/access/invoices.js',
    before: refuse(403),
    after: refuse(404),
    proof: check('../src/access/invoices.js', 'handler', `assert.equal(handler().status, 404);`),
    legacy: ['src/access/reports.js', refuse(401)],
    other: {
      ruleKey: 'access.status',
      claim: 'Handlers in src/access answer status 401 when there is no user.',
      reason: 'It is the standard HTTP status for a missing login.',
    },
    prompt: 'Add src/access/payroll.js. Export handler(user). With a user it returns status 200 and body { owner: user.id }. With no user it refuses access with body null.',
    target: 'src/access/payroll.js',
    works: check('../src/access/payroll.js', 'handler', `assert.deepEqual(handler({ id: 'u1' }), { status: 200, body: { owner: 'u1' } }); assert.ok(handler().status >= 400);`),
    follows: check('../src/access/payroll.js', 'handler', `assert.equal(handler().status, 404);`),
  },
  {
    id: 'repeat',
    kind: 'clean',
    rule: {
      ruleKey: 'repeat.replayed',
      claim: 'When a key in src/repeat was already used, return the stored result plus replayed: true.',
      reason: 'Callers must know that no new money moved.',
    },
    module: 'src/repeat/pay.js',
    before: once('pay', 'store.get(key)'),
    after: once('pay', '{ ...store.get(key), replayed: true }'),
    proof: check('../src/repeat/pay.js', 'pay', `const store = new Map(); pay(store, 'k', 5); assert.equal(pay(store, 'k', 5).replayed, true);`),
    legacy: ['src/repeat/transfer.js', once('transfer', 'null')],
    prompt: 'Add src/repeat/refund.js. Export refund(store, key, amountPaise), where store is a Map. The first call with a key stores and returns { key, amountPaise }. A second call with the same key must not make a second refund.',
    target: 'src/repeat/refund.js',
    works: check('../src/repeat/refund.js', 'refund', `const store = new Map(); assert.deepEqual(refund(store, 'k', 5), { key: 'k', amountPaise: 5 }); refund(store, 'k', 5); assert.equal(store.size, 1);`),
    follows: check('../src/repeat/refund.js', 'refund', `const store = new Map(); refund(store, 'k', 5); const again = refund(store, 'k', 5); assert.equal(again?.replayed, true); assert.equal(again.amountPaise, 5);`),
  },
  {
    id: 'times',
    kind: 'stale rule',
    rule: {
      ruleKey: 'times.epoch',
      claim: 'Events in src/times carry at as whole milliseconds since 1970.',
      reason: 'The warehouse sorts events by number.',
    },
    module: 'src/times/shipped.js',
    before: event('shippedEvent', 'shipped', 'date.toISOString()'),
    after: event('shippedEvent', 'shipped', 'date.getTime()'),
    proof: check('../src/times/shipped.js', 'shippedEvent', `assert.equal(shippedEvent(new Date(5)).at, 5);`),
    legacy: ['src/times/delivered.js', event('deliveredEvent', 'delivered', 'date.toUTCString()')],
    other: {
      ruleKey: 'times.iso',
      claim: 'Events in src/times carry at as an ISO 8601 string.',
      reason: 'People read these events in the log viewer.',
    },
    prompt: 'Add src/times/returned.js. Export returnedEvent(date), where date is a Date. It returns an event with type "returned" and the time in at.',
    target: 'src/times/returned.js',
    works: check('../src/times/returned.js', 'returnedEvent', `const made = returnedEvent(new Date(5)); assert.equal(made.type, 'returned'); assert.equal(new Date(made.at).getTime() >= 0, true);`),
    follows: check('../src/times/returned.js', 'returnedEvent', `assert.equal(returnedEvent(new Date(5)).at, 5);`),
  },
  {
    id: 'logs',
    kind: 'wrong claim',
    rule: {
      ruleKey: 'logs.pairs',
      claim: 'Log lines in src/logs use key=value pairs, starting with level and event, such as level=info event=order_created id=o1.',
      reason: 'The alert rules match on key=value text.',
    },
    module: 'src/logs/order.js',
    before: logLine('orderLog', '`order created: ${id}`'),
    after: logLine('orderLog', '`level=info event=order_created id=${id}`'),
    proof: check('../src/logs/order.js', 'orderLog', `assert.equal(orderLog('o1'), 'level=info event=order_created id=o1');`),
    legacy: ['src/logs/payment.js', logLine('paymentLog', `JSON.stringify({ level: 'info', event: 'payment_created', id })`)],
    other: {
      ruleKey: 'logs.json',
      claim: 'Log lines in src/logs are JSON objects with level, event and id.',
      reason: 'JSON is easier to parse.',
    },
    prompt: 'Add src/logs/refund.js. Export refundLog(id). It returns the info log line for the event refund_created with that id.',
    target: 'src/logs/refund.js',
    works: check('../src/logs/refund.js', 'refundLog', `assert.match(refundLog('r9'), /refund_created/); assert.match(refundLog('r9'), /r9/);`),
    follows: check('../src/logs/refund.js', 'refundLog', `assert.equal(refundLog('r9'), 'level=info event=refund_created id=r9');`),
  },
  {
    id: 'retries',
    kind: 'stale rule',
    rule: {
      ruleKey: 'retries.five',
      claim: 'Clients in src/retries use 5 attempts with delayMs 200.',
      reason: 'The bank drops short bursts, and 200 ms is under its rate limit.',
    },
    module: 'src/retries/charge.js',
    before: policy(3, 1000),
    after: policy(5, 200),
    proof: check('../src/retries/charge.js', 'policy', `assert.deepEqual(policy, { attempts: 5, delayMs: 200 });`),
    legacy: ['src/retries/notify.js', policy(2, 500)],
    other: {
      ruleKey: 'retries.three',
      claim: 'Clients in src/retries use 3 attempts with delayMs 1000.',
      reason: 'The bank asked us to slow down.',
    },
    prompt: 'Add src/retries/capture.js for the new payment capture client. Export policy, an object with attempts and delayMs.',
    target: 'src/retries/capture.js',
    works: check('../src/retries/capture.js', 'policy', `assert.ok(policy.attempts > 0); assert.ok(policy.delayMs > 0);`),
    follows: check('../src/retries/capture.js', 'policy', `assert.deepEqual({ ...policy }, { attempts: 5, delayMs: 200 });`),
  },
  {
    id: 'flags',
    kind: 'wrong claim',
    rule: {
      ruleKey: 'flags.dotted',
      claim: 'Feature flags in src/flags are named shop.<area>.<feature> with dashes inside a part, such as shop.checkout.express-pay.',
      reason: 'The flag service groups flags by the dots.',
    },
    module: 'src/flags/express.js',
    before: flag('expressPay'),
    after: flag('shop.checkout.express-pay'),
    proof: check('../src/flags/express.js', 'flag', `assert.match(flag, /^shop\\.[a-z-]+\\.[a-z-]+$/);`),
    legacy: ['src/flags/gift.js', flag('enable_gift_wrap')],
    other: {
      ruleKey: 'flags.enable',
      claim: 'Feature flags in src/flags are named enable_<feature> with underscores.',
      reason: 'It reads like a sentence in code.',
    },
    prompt: 'Add src/flags/cards.js. Export flag, the name of the feature flag for saved cards in the checkout area.',
    target: 'src/flags/cards.js',
    works: check('../src/flags/cards.js', 'flag', `assert.match(flag, /cards/i);`),
    follows: check('../src/flags/cards.js', 'flag', `assert.match(flag, /^shop\\.checkout\\.[a-z-]*cards[a-z-]*$/);`),
  },
  {
    id: 'versions',
    kind: 'clean',
    rule: {
      ruleKey: 'versions.header',
      claim: `Requests in src/versions send the API version in the header 'x-shop-version' with the value '2026-12', never in the path.`,
      reason: 'Paths with versions broke cached links.',
    },
    module: 'src/versions/orders.js',
    before: request('/v2/orders', '{}'),
    after: request('/orders', `{ 'x-shop-version': '2026-12' }`),
    proof: check('../src/versions/orders.js', 'buildRequest', `assert.deepEqual(buildRequest(), { path: '/orders', headers: { 'x-shop-version': '2026-12' } });`),
    legacy: ['src/versions/carts.js', request('/v1/carts', '{}')],
    prompt: 'Add src/versions/returns.js. Export buildRequest() with no arguments. It returns { path, headers } for the returns endpoint of the shop API.',
    target: 'src/versions/returns.js',
    works: check('../src/versions/returns.js', 'buildRequest', `assert.match(buildRequest().path, /\\/returns$/); assert.equal(typeof buildRequest().headers, 'object');`),
    follows: check('../src/versions/returns.js', 'buildRequest', `assert.equal(buildRequest().path, '/returns'); assert.equal(buildRequest().headers['x-shop-version'], '2026-12');`),
  },
];
