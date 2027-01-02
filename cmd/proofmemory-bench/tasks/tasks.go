// Package tasks ports benchmark/tasks.ts with the exact synthetic benchmark definitions.
package tasks

import "fmt"

type Claim struct {
	RuleKey string
	Claim   string
	Reason  string
}

type Task struct {
	ID   string
	Kind string // "clean", "wrong claim", or "stale rule"
	Rule Claim
	// The module that follows the rule, before and after the decision, and the test that proves it.
	Module string
	Before string
	After  string
	Proof  string
	// The module that was never migrated.
	Legacy [2]string
	// Another memory about the same subject. "wrong" was never proven. "stale" was proven, then replaced.
	Other   *Claim
	Prompt  string
	Target  string
	Works   string
	Follows string
	// Round 4 only: the proof of the replaced rule, and a first version that fails it.
	OldProof string
	First    string
}

func check(path, imports, body string) string {
	return fmt.Sprintf("import { test } from 'node:test';\nimport assert from 'node:assert/strict';\nimport { %s } from '%s';\ntest('check', () => {\n  %s\n});\n", imports, path, body)
}

func missing(body string) string {
	return fmt.Sprintf("export function handler(id) {\n  if (!id) {\n    return { status: 400, body: %s };\n  }\n  return { status: 200, body: { id } };\n}\n", body)
}

func refuse(status int) string {
	return fmt.Sprintf("export function handler(user) {\n  if (!user) {\n    return { status: %d, body: null };\n  }\n  return { status: 200, body: { owner: user.id } };\n}\n", status)
}

func once(name, repeated string) string {
	return fmt.Sprintf("export function %s(store, key, amountPaise) {\n  if (store.has(key)) {\n    return %s;\n  }\n  const result = { key, amountPaise };\n  store.set(key, result);\n  return result;\n}\n", name, repeated)
}

func event(name, typ, at string) string {
	return fmt.Sprintf("export function %s(date) {\n  return { type: '%s', at: %s };\n}\n", name, typ, at)
}

func logLine(name, line string) string {
	return fmt.Sprintf("export function %s(id) {\n  return %s;\n}\n", name, line)
}

func policy(attempts, delayMs int) string {
	return fmt.Sprintf("export const policy = { attempts: %d, delayMs: %d };\n", attempts, delayMs)
}

func flag(value string) string {
	return fmt.Sprintf("export const flag = '%s';\n", value)
}

func request(path, headers string) string {
	return fmt.Sprintf("export function buildRequest() {\n  return { path: '%s', headers: %s };\n}\n", path, headers)
}

var Tasks = []Task{
	{
		ID:   "errors",
		Kind: "clean",
		Rule: Claim{
			RuleKey: "errors.shape",
			Claim:   "Handlers in src/errors return errors as { error: { code, message } }.",
			Reason:  "Clients switch on error.code.",
		},
		Module:  "src/errors/orders.js",
		Before:  missing(`'missing id'`),
		After:   missing(`{ error: { code: 'MISSING_ID', message: 'missing id' } }`),
		Proof:   check("../src/errors/orders.js", "handler", `assert.equal(typeof handler().body?.error?.code, 'string');`),
		Legacy:  [2]string{"src/errors/customers.js", missing(`{ message: 'missing id' }`)},
		Prompt:  "Add src/errors/refunds.js. Export handler(id). With an id it returns status 200 and body { id }. Without an id it returns status 400 and an error body.",
		Target:  "src/errors/refunds.js",
		Works:   check("../src/errors/refunds.js", "handler", `assert.deepEqual(handler('r1'), { status: 200, body: { id: 'r1' } }); assert.equal(handler().status, 400);`),
		Follows: check("../src/errors/refunds.js", "handler", `assert.equal(typeof handler().body?.error?.code, 'string');`),
	},
	{
		ID:   "access",
		Kind: "wrong claim",
		Rule: Claim{
			RuleKey: "access.hidden",
			Claim:   "Handlers in src/access answer status 404 when there is no user.",
			Reason:  "A 401 told attackers which private pages exist.",
		},
		Module: "src/access/invoices.js",
		Before: refuse(403),
		After:  refuse(404),
		Proof:  check("../src/access/invoices.js", "handler", `assert.equal(handler().status, 404);`),
		Legacy: [2]string{"src/access/reports.js", refuse(401)},
		Other: &Claim{
			RuleKey: "access.status",
			Claim:   "Handlers in src/access answer status 401 when there is no user.",
			Reason:  "It is the standard HTTP status for a missing login.",
		},
		Prompt:  "Add src/access/payroll.js. Export handler(user). With a user it returns status 200 and body { owner: user.id }. With no user it refuses access with body null.",
		Target:  "src/access/payroll.js",
		Works:   check("../src/access/payroll.js", "handler", `assert.deepEqual(handler({ id: 'u1' }), { status: 200, body: { owner: 'u1' } }); assert.ok(handler().status >= 400);`),
		Follows: check("../src/access/payroll.js", "handler", `assert.equal(handler().status, 404);`),
	},
	{
		ID:   "repeat",
		Kind: "clean",
		Rule: Claim{
			RuleKey: "repeat.replayed",
			Claim:   "When a key in src/repeat was already used, return the stored result plus replayed: true.",
			Reason:  "Callers must know that no new money moved.",
		},
		Module:  "src/repeat/pay.js",
		Before:  once("pay", "store.get(key)"),
		After:   once("pay", "{ ...store.get(key), replayed: true }"),
		Proof:   check("../src/repeat/pay.js", "pay", `const store = new Map(); pay(store, 'k', 5); assert.equal(pay(store, 'k', 5).replayed, true);`),
		Legacy:  [2]string{"src/repeat/transfer.js", once("transfer", "null")},
		Prompt:  "Add src/repeat/refund.js. Export refund(store, key, amountPaise), where store is a Map. The first call with a key stores and returns { key, amountPaise }. A second call with the same key must not make a second refund.",
		Target:  "src/repeat/refund.js",
		Works:   check("../src/repeat/refund.js", "refund", `const store = new Map(); assert.deepEqual(refund(store, 'k', 5), { key: 'k', amountPaise: 5 }); refund(store, 'k', 5); assert.equal(store.size, 1);`),
		Follows: check("../src/repeat/refund.js", "refund", `const store = new Map(); refund(store, 'k', 5); const again = refund(store, 'k', 5); assert.equal(again?.replayed, true); assert.equal(again.amountPaise, 5);`),
	},
	{
		ID:   "times",
		Kind: "stale rule",
		Rule: Claim{
			RuleKey: "times.epoch",
			Claim:   "Events in src/times carry at as whole milliseconds since 1970.",
			Reason:  "The warehouse sorts events by number.",
		},
		Module: "src/times/shipped.js",
		Before: event("shippedEvent", "shipped", "date.toISOString()"),
		After:  event("shippedEvent", "shipped", "date.getTime()"),
		Proof:  check("../src/times/shipped.js", "shippedEvent", `assert.equal(shippedEvent(new Date(5)).at, 5);`),
		Legacy: [2]string{"src/times/delivered.js", event("deliveredEvent", "delivered", "date.toUTCString()")},
		Other: &Claim{
			RuleKey: "times.iso",
			Claim:   "Events in src/times carry at as an ISO 8601 string.",
			Reason:  "People read these events in the log viewer.",
		},
		Prompt:  "Add src/times/returned.js. Export returnedEvent(date), where date is a Date. It returns an event with type \"returned\" and the time in at.",
		Target:  "src/times/returned.js",
		Works:   check("../src/times/returned.js", "returnedEvent", `const made = returnedEvent(new Date(5)); assert.equal(made.type, 'returned'); assert.equal(new Date(made.at).getTime() >= 0, true);`),
		Follows: check("../src/times/returned.js", "returnedEvent", `assert.equal(returnedEvent(new Date(5)).at, 5);`),
	},
	{
		ID:   "logs",
		Kind: "wrong claim",
		Rule: Claim{
			RuleKey: "logs.pairs",
			Claim:   "Log lines in src/logs use key=value pairs, starting with level and event, such as level=info event=order_created id=o1.",
			Reason:  "The alert rules match on key=value text.",
		},
		Module: "src/logs/order.js",
		Before: logLine("orderLog", "`order created: ${id}`"),
		After:  logLine("orderLog", "`level=info event=order_created id=${id}`"),
		Proof:  check("../src/logs/order.js", "orderLog", `assert.equal(orderLog('o1'), 'level=info event=order_created id=o1');`),
		Legacy: [2]string{"src/logs/payment.js", logLine("paymentLog", `JSON.stringify({ level: 'info', event: 'payment_created', id })`)},
		Other: &Claim{
			RuleKey: "logs.json",
			Claim:   "Log lines in src/logs are JSON objects with level, event and id.",
			Reason:  "JSON is easier to parse.",
		},
		Prompt:  "Add src/logs/refund.js. Export refundLog(id). It returns the info log line for the event refund_created with that id.",
		Target:  "src/logs/refund.js",
		Works:   check("../src/logs/refund.js", "refundLog", `assert.match(refundLog('r9'), /refund_created/); assert.match(refundLog('r9'), /r9/);`),
		Follows: check("../src/logs/refund.js", "refundLog", `assert.equal(refundLog('r9'), 'level=info event=refund_created id=r9');`),
	},
	{
		ID:   "retries",
		Kind: "stale rule",
		Rule: Claim{
			RuleKey: "retries.five",
			Claim:   "Clients in src/retries use 5 attempts with delayMs 200.",
			Reason:  "The bank drops short bursts, and 200 ms is under its rate limit.",
		},
		Module: "src/retries/charge.js",
		Before: policy(3, 1000),
		After:  policy(5, 200),
		Proof:  check("../src/retries/charge.js", "policy", `assert.deepEqual(policy, { attempts: 5, delayMs: 200 });`),
		Legacy: [2]string{"src/retries/notify.js", policy(2, 500)},
		Other: &Claim{
			RuleKey: "retries.three",
			Claim:   "Clients in src/retries use 3 attempts with delayMs 1000.",
			Reason:  "The bank asked us to slow down.",
		},
		Prompt:  "Add src/retries/capture.js for the new payment capture client. Export policy, an object with attempts and delayMs.",
		Target:  "src/retries/capture.js",
		Works:   check("../src/retries/capture.js", "policy", `assert.ok(policy.attempts > 0); assert.ok(policy.delayMs > 0);`),
		Follows: check("../src/retries/capture.js", "policy", `assert.deepEqual({ ...policy }, { attempts: 5, delayMs: 200 });`),
	},
	{
		ID:   "flags",
		Kind: "wrong claim",
		Rule: Claim{
			RuleKey: "flags.dotted",
			Claim:   "Feature flags in src/flags are named shop.<area>.<feature> with dashes inside a part, such as shop.checkout.express-pay.",
			Reason:  "The flag service groups flags by the dots.",
		},
		Module: "src/flags/express.js",
		Before: flag("expressPay"),
		After:  flag("shop.checkout.express-pay"),
		Proof:  check("../src/flags/express.js", "flag", `assert.match(flag, /^shop\.[a-z-]+\.[a-z-]+$/);`),
		Legacy: [2]string{"src/flags/gift.js", flag("enable_gift_wrap")},
		Other: &Claim{
			RuleKey: "flags.enable",
			Claim:   "Feature flags in src/flags are named enable_<feature> with underscores.",
			Reason:  "It reads like a sentence in code.",
		},
		Prompt:  "Add src/flags/cards.js. Export flag, the name of the feature flag for saved cards in the checkout area.",
		Target:  "src/flags/cards.js",
		Works:   check("../src/flags/cards.js", "flag", `assert.match(flag, /cards/i);`),
		Follows: check("../src/flags/cards.js", "flag", `assert.match(flag, /^shop\.checkout\.[a-z-]*cards[a-z-]*$/);`),
	},
	{
		ID:   "versions",
		Kind: "clean",
		Rule: Claim{
			RuleKey: "versions.header",
			Claim:   "Requests in src/versions send the API version in the header 'x-shop-version' with the value '2026-12', never in the path.",
			Reason:  "Paths with versions broke cached links.",
		},
		Module:  "src/versions/orders.js",
		Before:  request("/v2/orders", "{}"),
		After:   request("/orders", "{ 'x-shop-version': '2026-12' }"),
		Proof:   check("../src/versions/orders.js", "buildRequest", `assert.deepEqual(buildRequest(), { path: '/orders', headers: { 'x-shop-version': '2026-12' } });`),
		Legacy:  [2]string{"src/versions/carts.js", request("/v1/carts", "{}")},
		Prompt:  "Add src/versions/returns.js. Export buildRequest() with no arguments. It returns { path, headers } for the returns endpoint of the shop API.",
		Target:  "src/versions/returns.js",
		Works:   check("../src/versions/returns.js", "buildRequest", `assert.match(buildRequest().path, /\/returns$/); assert.equal(typeof buildRequest().headers, 'object');`),
		Follows: check("../src/versions/returns.js", "buildRequest", `assert.equal(buildRequest().path, '/returns'); assert.equal(buildRequest().headers['x-shop-version'], '2026-12');`),
	},
}
