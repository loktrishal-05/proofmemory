// Regenerate from the unmodified reference with node test/parity/generate.mjs.
import { appendFileSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { appendLine, canonicalJson, diagnostic, effectKey, redactedJson, runKey } from '../../src/vendor/ledger.ts';
import { entropy } from '../../src/vendor/security/entropy.ts';
import { redact, environmentSecrets } from '../../src/vendor/security/redact.ts';
import { audit, checkReceipt, ledgerPath, receiptId, receipts, record } from '../../src/store.ts';

// Use only synthetic inputs, including for appendLine's ambient secrets.
process.env = { TEMP: tmpdir() };
const vectors = [];
function add(kind, fields) {
  vectors.push(JSON.stringify({ kind, ...fields }));
}

const hostile = '💡\ud800!\udfff <>&\u2028\u2029\u0000\t\\/"';
const mixed = JSON.parse('{"z":0,"01":1,"10":2,"2":3,"4294967295":4,"4294967294":5,"0":6,"-0":7,"__proto__":8,"constructor":9,"z":10}');
const keys = ['😊', '\ue000', '\ud800', '𐀀', '\ud800z', '\udfff', '\ud800\udfff', 'a', 'á', 'á', '', '7', '42', '09', '5', 'A', '中', 'ß', '\u0000', '\u2029'];
const nested = Object.fromEntries(keys.map((key, i) => [key, [i, { z: key, a: i }]]));
const sharedHigh = { '\ud800\ue000': 1, '𐀀': 2, '\ud800': 3, '\ud800z': 4 };
const controls = Array.from({ length: 32 }, (_, i) => String.fromCharCode(i)).join('');
for (const value of [hostile, controls, mixed, nested, [null, true, {}, [], false], { z: mixed, x: [nested, hostile] }]) {
  add('json', { input: JSON.stringify(value), canonical: canonicalJson(value), pretty: JSON.stringify(value, null, 2) });
}
add('json', { input: '{"b":1,"x":2,"b":3}', canonical: '{"b":3,"x":2}', pretty: JSON.stringify({ b: 3, x: 2 }, null, 2) });
add('json', { input: JSON.stringify(sharedHigh), canonical: canonicalJson(sharedHigh), pretty: JSON.stringify(sharedHigh, null, 2) });
const missing = { z: undefined, a: [undefined, { x: undefined }], b: null };
add('undefined', { canonical: canonicalJson(missing), pretty: JSON.stringify(missing, null, 12) });

let state = 0x20ca11ab;
function random() {
  state = (Math.imul(state, 1664525) + 1013904223) >>> 0;
  return state;
}
const bytes = Buffer.alloc(8);
for (const n of [-0, 0, NaN, Infinity, -Infinity, Number.MIN_VALUE, Number.MAX_VALUE,
  1e-6, 1e-7, 1e20, 1e21, -1e-6, -1e-7, 1000000000000000128, Number.MAX_SAFE_INTEGER,
  ...Array.from({ length: 2048 }, () => {
    bytes.writeUInt32BE(random(), 0);
    bytes.writeUInt32BE(random(), 4);
    return bytes.readDoubleBE();
  })]) {
  bytes.writeDoubleBE(n);
  add('number', { bits: bytes.toString('hex'), expected: JSON.stringify(n) });
}
for (const exponent of [-324, -308, -23, -8, -7, -6, -5, 0, 15, 16, 19, 20, 21, 22, 23, 308]) {
  bytes.writeDoubleBE(10 ** exponent);
  const center = bytes.readBigUInt64BE();
  for (let nearby = center === 0n ? center : center - 1n; nearby <= center + 1n; nearby++) {
    bytes.writeBigUInt64BE(nearby);
    add('number', { bits: bytes.toString('hex'), expected: JSON.stringify(bytes.readDoubleBE()) });
  }
}

for (const seed of [1, '1', 0.5, hostile]) {
  for (const order of [null, 0, 17]) {
    add('keys', { input: JSON.stringify([seed, order]), run: runKey('a', 'test', seed, order), effect: effectKey('x', hostile, 'y') });
  }
}
for (const value of ['', hostile, 'aaabb☺', 'abc🐱🐱🐭', 'abcdefghijklmnopqrstuvwx']) {
  add('entropy', { input: JSON.stringify(value), value: entropy(value) });
}
const env = { DB_URL: 'u@v', OTHER_URL: 'x', MY_PASS: 'a', 'x-api-key': 'b', OTHER: 'c', AUTH: 'd', SOME_KEY: 'e', PASSWORD: '', GIT_TOKEN: 'f' };
add('env', { env: Object.entries(env).map(([k, v]) => k + '=' + v), expected: JSON.stringify(environmentSecrets(env)) });

const fake = 'unit+test!@/π "☃"';
const secrets = [fake, 'sample', 'sample-long', 'env', ''];
for (const secret of ['\ud800', 'prefix\udf00suffix']) {
  try {
    redact('synthetic', { secrets: [secret] });
    throw new Error('Expected encodeURIComponent to reject an unpaired surrogate');
  } catch (error) {
    if (!(error instanceof URIError)) throw error;
    add('redactError', { input: JSON.stringify(secret), expected: error.message });
  }
}
const cases = [
  hostile, mixed, 'sample-long sample [REDACTED:env] env', fake, encodeURIComponent(fake),
  Buffer.from(fake).toString('base64'), Buffer.from(fake).toString('base64url'), JSON.stringify(fake),
  'AKIAx ASIA12345678901 ASIA123456789012_- ASIA12345678901-a',
  'hf_123456789012345 hf_123456789012345- hf_1234567890123456',
  'sk-1234567890123456 ask-1234567890123456 sk-123456789012345',
  'eyJa.b.c eyJone.two eyJone.two.three-four',
  'ghp_x gho_x ghu_x ghs_x ghr_x github_pat_x glpat-x npm_x AIzax xoxa-x xoxz-x sk_live_x rk_live_x squ_x sqp_x gsk_x',
  'Basic abc basic abc basic abc1 Basic\txyz Bearer abc+/= bearer abc.def',
  'aAuthorization: untouched\rCookie: synthetic\nSET-COOKIE: x\r\nAuthorization: Bearer xyz',
  'a\u2028Cookie: dummy\u2029more', 'cookie:\nfoo',
  'Cookie: /home/a\u2028Authorization: xyz\nAuthorization: y',
  'ssh://some:thing@host https://a:b:c@z https://a:@z http://a: b@z',
  '-----BEGIN RSA PRIVATE KEY-----\nabc\n-----END RSA PRIVATE KEY-----!', '-----BEGIN PRIVATE KEY-----cut',
  '/home/alice/x ./home/alice/x ../Users/john/file /USERS/alice/x',
  'C:\\Users\\test\\repo c://USERs//unit/x /home/a b/c',
  './home/aC:\\Users\\test\\repo /Users/a../home/block /home/ok',
  './home/aC:/Users/test/repo ../Users/c:/users/test',
  'outer=token=abc inner=secret:x', 'outer=token==abc outer=secret: xyz', 'a=b=c=token=abc',
  'type token = string; token: string token: Token user.token=abc token = foo(bar) token = process.env.TEST',
  'password = typeof x token = foo ? bar : baz token = abc; token = undefined) token = ()',
  'password: plain token: omit auth: `x` token: stringy "token": "string" --token string',
  'token = >x token==x auth="two words" secret=\'foo bar\' --api-key "words here"',
  'token="unclosed token=foo', 'token:foo,secret:bar', 'x.token=abc a-token=abc', 'token=one\u00a0two token=three\u0085four',
  'paſſword=word toKen=other', 'x'.repeat(95) + '-token=xxx', 'a'.repeat(90) + '-token=xxx',
  { password: 'test', cookie: 0, secret: false, credentials: {}, auth: null, token: '', apiKey: ['x'], Authorization: 'Bearer \x24{NAME}' },
  { password: '[REDACTED:foo]', token: '[REDACTED]', arr: [{ nested_secret: 123 }], 'ghp_x': 'a', 'ghp_y': 'b' },
  { note: 'ABCDEFGHIJKLMNOPQRSTUVWX', branch: 'ABCDEFGHIJKLMNOPQRSTUVWX', sha: 'ABCDEFGHIJKLMNOPQRSTUVWX', id: 'ABCDEFGHIJKLMNOPQRSTUVWX', foo: 'a'.repeat(24) },
  ...['token', 'secret', 'api_key', 'AUTH', 'credential', 'other'].flatMap(k =>
    ['=', ':', ': ', ' = ', '=\t'].map(op => k + op + 'dummy other=word ' + k + op + '"quoted value"')),
];
for (const input of cases) {
  for (const mode of ['default', 'legacy', 'providersOnly']) {
    const options = { secrets, legacy: mode === 'legacy', providersOnly: mode === 'providersOnly' };
    add('redact', { input: JSON.stringify(input), mode, secrets, expected: JSON.stringify(redact(input, options)) });
  }
}
const assignmentParts = ['token=one', 'v=token:two', 'token="words here"', "auth='two words'", 'token = foo(bar)',
  'token: string', 'a.token=one', '--api-key abc', 'secret: [REDACTED]', 'v=other:', 'type', ' "token" = '];
const separators = ['', ' ', ';', '.', '-', '\r', '\n', '\u2028', '\u2029', '\ufeff', '\u0085', '\ud800', '\ud83d\udc31'];
for (let i = 0; i < 360; i++) {
  const pick = values => values[(random() >>> 16) % values.length];
  const input = Array.from({ length: 5 }, () => pick(assignmentParts) + pick(separators)).join('');
  add('redact', { input: JSON.stringify(input), mode: 'default', secrets, expected: JSON.stringify(redact(input, { secrets })) });
}
const spaced = { ...mixed, text: fake, secret: undefined, list: [undefined, hostile], note: 'password=xyz' };
add('redactedJson', { input: JSON.stringify(spaced), secrets, expected: redactedJson(spaced, 2, secrets) });
for (const input of ['password=xyz\rignored', 'a'.repeat(299) + '\ud83d\udc31\nignored', hostile]) {
  add('diagnostic', { input: JSON.stringify(input), expected: JSON.stringify(diagnostic(new Error(input))) });
}
for (const input of [null, [1e-7, null, ['nested', 1e21]], { inert: true }, false]) {
  add('diagnostic', { input: JSON.stringify(input), expected: JSON.stringify(diagnostic(input)) });
}

const receipt = { type: 'receipt', ruleKey: 'r', claim: hostile, reason: 'because', paths: ['z', 'b', 'a'], baseSha: 'abcd', patchHash: 'ef', policy: 1, verdict: 'verified' };
// Audit recomputes the ID even for historical records with non-string fields.
const unusual = { ...receipt, claim: sharedHigh, verdict: 'rejected' };
unusual.id = receiptId(unusual);
add('receipt', { input: JSON.stringify(unusual), id: unusual.id, reason: checkReceipt(unusual) ?? '' });
function runs(n, outcome) {
  return Array.from({ length: n }, (_, i) => ({ seed: i + 1, outcome }));
}
for (const flaky of [undefined, false, true, 'true', null]) {
  const n = flaky === true ? 20 : 3;
  const base = { ...receipt, flaky };
  const id = receiptId(base);
  const before = runs(n, 'fail');
  const after = runs(n, 'pass');
  for (const [withoutChange, withChange] of [[before, after], [runs(n, 'pass'), after], [before.slice(1), after], [before, before], [[before[0], ...after.slice(1)], after], [before, after.toReversed()]]) {
    const item = { ...base, id, evidence: { withoutChange, withChange } };
    add('receipt', { input: JSON.stringify(item), id, reason: checkReceipt(item) ?? '' });
  }
}

const temp = mkdtempSync(join(tmpdir(), 'pm-parity-'));
try {
  const path = ledgerPath(temp);
  mkdirSync(dirname(path));
  for (const input of [{ type: 'note', value: hostile, nested }, { type: 'note', seq: 0, prevHash: 'old', hash: 'old', ...mixed },
    { type: 'note', password: 'test', text: fake }, [hostile, mixed, { secret: fake }], { type: 'note', sharedHigh }]) {
    const line = appendLine(path, input, undefined, secrets);
    add('line', { input: JSON.stringify(input), secrets, expected: canonicalJson(line) + '\n' });
  }
  const tails = ['{', '{"a":', '{"a":t', '{"a":"no', '{"a":1e-', '{"a":"\\u00', '{"a":[1,', '{"a":2,', '{"a":truX', '{"a":}', '{"a":01', '{"a":"\\x', ' {', '[', 'invalid', 'false', '{}', '{}\n', '\n'];
  for (const source of ['{"a":[true,false,null,-1.2e+2],"b":"\\u1234\\ud800\\\\\\t"}',
    '{"nested":{"a":"日本語","b":"\\ud83d\\udc31"},"number":0.1}', '{"invalid":truX,"old":012,"escape":"\\x"}']) {
    for (let i = 1; i <= source.length; i++) tails.push(source.slice(0, i));
  }
  for (const tail of tails) {
    writeFileSync(path, '');
    appendFileSync(path, tail);
    const result = audit(temp);
    add('tail', { input: tail, ok: result.ok, reason: result.reason ?? '', dropped: result.droppedTail });
  }

  const proof = { withoutChange: runs(3, 'fail'), withChange: runs(3, 'pass') };
  const entries = [
    { type: 'receipt', id: 'one', ruleKey: 'rule', verdict: 'inconclusive' },
    { type: 'receipt', id: 'one', ruleKey: 'rule', verdict: 'verified', evidence: proof },
    { type: 'shared', receiptId: 'one', confirmedBy: 'person' },
    { type: 'receipt', id: 'two', ruleKey: 'rule', verdict: 'verified', evidence: proof },
    { type: 'shared', receiptId: 'two', confirmedBy: 'meko' },
    { type: 'receipt', id: 'three', verdict: 'rejected' },
  ];
  const revoke = { type: 'revoked', receiptId: 'two' };
  function states(found) {
    return canonicalJson(Object.fromEntries(Array.from(found, ([id, { status, confirmedBy, successor }]) =>
      [id, { status, confirmedBy, successor }])));
  }
  for (const extra of [
    [], [revoke], [revoke, revoke], [{ type: 'made-up', receiptId: 'one' }, revoke],
    [{ type: 'shared', receiptId: 'unknown' }], [{ type: 'shared', receiptId: 'three' }],
    [{ type: 'note', receiptId: null }], [entries[1]], [{ type: 'receipt', verdict: 'rejected' }],
  ]) {
    writeFileSync(path, '');
    const events = [...entries, ...extra];
    for (const entry of events) record(temp, entry);
    const found = new Map();
    const result = audit(temp, found);
    add('history', {
      input: JSON.stringify(events), ok: result.ok, reason: result.reason ?? '', badSeq: result.firstBadSeq ?? 0,
      canonical: states(found), expected: states(receipts(temp)),
    });
  }
} finally {
  rmSync(temp, { recursive: true });
}
const data = vectors.join('\n') + '\n';
if (process.argv[2] === '--stdout') {
  process.stdout.write(data);
} else {
  writeFileSync(new URL('vectors.jsonl', import.meta.url), data);
  console.log('Wrote', vectors.length, 'vectors');
}
