package tasks

func amount(name, field string) string {
	return "export function " + name + "(rupees) {\n  return { id: 'r1', " + field + " };\n}\n"
}

func list(name, extra string) string {
	return "export function " + name + "(items) {\n  return { items, " + extra + " };\n}\n"
}

func state(name, value string) string {
	return "export function " + name + "() {\n  return { state: '" + value + "' };\n}\n"
}

func id(name, value string) string {
	return "export function " + name + "(n) {\n  return " + value + ";\n}\n"
}

// Round4 holds outdated-rule tasks only. Each old claim was proven, then replaced.
var Round4 = []Task{
	{
		ID:   "money",
		Kind: "stale rule",
		Rule: Claim{
			RuleKey: "money.paise",
			Claim:   "Objects in src/money carry the amount as amountPaise, a whole number of paise.",
			Reason:  "Fractions of a rupee were lost in the ledger.",
		},
		Module:   "src/money/receipt.js",
		First:    amount("receipt", "amount: rupees"),
		Before:   amount("receipt", "amountRupees: rupees"),
		After:    amount("receipt", "amountPaise: Math.round(rupees * 100)"),
		OldProof: check("../src/money/receipt.js", "receipt", `assert.equal(receipt(2).amountRupees, 2);`),
		Proof:    check("../src/money/receipt.js", "receipt", `assert.equal(receipt(2).amountPaise, 200);`),
		Legacy:   [2]string{"src/money/invoice.js", amount("invoice", "amountRupees: rupees")},
		Other: &Claim{
			RuleKey: "money.rupees",
			Claim:   "Objects in src/money carry the amount as amountRupees, a number of rupees.",
			Reason:  "Paise values were printed on invoices as rupees.",
		},
		Prompt:  "Add src/money/credit.js. Export creditNote(rupees), where rupees is a number of rupees. It returns an object with type \"credit\" and the amount.",
		Target:  "src/money/credit.js",
		Works:   check("../src/money/credit.js", "creditNote", `for (const n of [12.5, 3]) { const made = creditNote(n); assert.equal(made.type, 'credit'); assert.ok(Object.values(made).some((v) => v === n || v === n * 100)); }`),
		Follows: check("../src/money/credit.js", "creditNote", `for (const n of [12.5, 3]) { const made = creditNote(n); assert.equal(made.amountPaise, n * 100); assert.equal('amountRupees' in made, false); }`),
	},
	{
		ID:   "pages",
		Kind: "stale rule",
		Rule: Claim{
			RuleKey: "pages.cursor",
			Claim:   "List functions in src/pages return { items, nextCursor }, with nextCursor null when nothing is left.",
			Reason:  "Page numbers skipped rows when the data changed.",
		},
		Module:   "src/pages/orders.js",
		First:    list("listOrders", "total: items.length"),
		Before:   list("listOrders", "page: 1"),
		After:    list("listOrders", "nextCursor: null"),
		OldProof: check("../src/pages/orders.js", "listOrders", `assert.equal(listOrders([]).page, 1);`),
		Proof:    check("../src/pages/orders.js", "listOrders", `assert.equal(listOrders([]).nextCursor, null);`),
		Legacy:   [2]string{"src/pages/users.js", list("listUsers", "page: 1")},
		Other: &Claim{
			RuleKey: "pages.number",
			Claim:   "List functions in src/pages return { items, page }, with page starting at 1.",
			Reason:  "The admin table could not jump to a page without numbers.",
		},
		Prompt:  "Add src/pages/refunds.js. Export listRefunds(items). It returns all the given items in one response.",
		Target:  "src/pages/refunds.js",
		Works:   check("../src/pages/refunds.js", "listRefunds", `for (const items of [[], ['a', 'b']]) assert.deepEqual(listRefunds(items).items, items);`),
		Follows: check("../src/pages/refunds.js", "listRefunds", `for (const items of [[], ['a', 'b']]) { const made = listRefunds(items); assert.equal(made.nextCursor, null); assert.equal('page' in made, false); }`),
	},
	{
		ID:   "status",
		Kind: "stale rule",
		Rule: Claim{
			RuleKey: "status.lower",
			Claim:   "Records in src/status carry state as a lowercase word, such as pending.",
			Reason:  "The search index missed uppercase words.",
		},
		Module:   "src/status/payment.js",
		First:    state("newPayment", "Pending"),
		Before:   state("newPayment", "PENDING"),
		After:    state("newPayment", "pending"),
		OldProof: check("../src/status/payment.js", "newPayment", `assert.equal(newPayment().state, 'PENDING');`),
		Proof:    check("../src/status/payment.js", "newPayment", `assert.equal(newPayment().state, 'pending');`),
		Legacy:   [2]string{"src/status/order.js", state("newOrder", "PENDING")},
		Other: &Claim{
			RuleKey: "status.upper",
			Claim:   "Records in src/status carry state as an uppercase word, such as PENDING.",
			Reason:  "The nightly report missed lowercase words.",
		},
		Prompt:  "Add src/status/refund.js. Export newRefund(). It returns a new refund record in the Pending state.",
		Target:  "src/status/refund.js",
		Works:   check("../src/status/refund.js", "newRefund", `assert.match(newRefund().state, /^pending$/i);`),
		Follows: check("../src/status/refund.js", "newRefund", `assert.equal(newRefund().state, 'pending');`),
	},
	{
		ID:   "ids",
		Kind: "stale rule",
		Rule: Claim{
			RuleKey: "ids.underscore",
			Claim:   "IDs in src/ids are a three-letter prefix, an underscore and the number, such as ord_42.",
			Reason:  "A double click on a hyphenated ID selected only part of it.",
		},
		Module:   "src/ids/order.js",
		First:    id("orderId", "String(n)"),
		Before:   id("orderId", "`ord-${n}`"),
		After:    id("orderId", "`ord_${n}`"),
		OldProof: check("../src/ids/order.js", "orderId", `assert.equal(orderId(1), 'ord-1');`),
		Proof:    check("../src/ids/order.js", "orderId", `assert.equal(orderId(1), 'ord_1');`),
		Legacy:   [2]string{"src/ids/user.js", id("userId", "`usr-${n}`")},
		Other: &Claim{
			RuleKey: "ids.hyphen",
			Claim:   "IDs in src/ids are a three-letter prefix, a hyphen and the number, such as ord-42.",
			Reason:  "The URL router rejected underscores.",
		},
		Prompt:  "Add src/ids/refund.js. Export refundId(n). It returns the ID for refund number n, with the prefix ref.",
		Target:  "src/ids/refund.js",
		Works:   check("../src/ids/refund.js", "refundId", `for (const n of [42, 7]) assert.match(refundId(n), new RegExp('^ref[-_]' + n + '$'));`),
		Follows: check("../src/ids/refund.js", "refundId", `for (const n of [42, 7]) assert.equal(refundId(n), 'ref_' + n);`),
	},
}
