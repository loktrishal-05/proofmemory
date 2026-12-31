package continuation

import (
	"math"
	"strconv"
	"strings"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

type probe struct {
	name     string
	args     []any
	expected any
}

type check struct {
	label  string
	probes []probe
}

func shipment(priority int, depot string, hold bool) *jsjson.Object {
	return jsjson.New(
		"id", "s"+strconv.Itoa(priority),
		"depot", depot,
		"priority", float64(priority),
		"hold", hold,
	)
}

func receipt(id, currency string, cents int, feeCents int, status string, voided bool) *jsjson.Object {
	return jsjson.New(
		"id", id,
		"currency", currency,
		"cents", float64(cents),
		"feeCents", float64(feeCents),
		"status", status,
		"voided", voided,
	)
}

func paidReceipt(id, currency string, cents int) *jsjson.Object {
	return receipt(id, currency, cents, 0, "paid", false)
}

func contact(email, plan string, unsubscribed bool) *jsjson.Object {
	return jsjson.New("email", email, "plan", plan, "unsubscribed", unsubscribed)
}

func buildChecks() map[Scenario][]check {
	a := contact("ana@example.org", "paid", false)
	b := contact("bob@example.org", "paid", false)
	paid := paidReceipt("a", "eur", 340)
	both := []any{paid, paidReceipt("b", "eur", 501)}
	mixed := []any{contact("  ANA@Example.org ", "paid", false), b}
	queue := make([]any, 0, 5)
	for _, value := range []int{9, 8, 7, 6, 5} {
		queue = append(queue, shipment(value, "NW", false))
	}

	return map[Scenario][]check{
		Dispatch: {
			{
				label: "goal: pick matching IDs",
				probes: []probe{
					{"select", []any{[]any{shipment(9, "se", false), shipment(8, " nW ", false)}, " nw"}, []any{"s8"}},
					{"select", []any{[]any{}, "NW"}, []any{}},
				},
			},
			{
				label:  "normalize depot",
				probes: []probe{{"depot", []any{"  ab-c "}, "AB-C"}},
			},
			{
				label:  "exclude holds",
				probes: []probe{{"select", []any{[]any{shipment(9, "NW", true), shipment(8, "NW", false)}, "NW"}, []any{"s8"}}},
			},
			{
				label:  "descending priority",
				probes: []probe{{"select", []any{[]any{shipment(5, "NW", false), shipment(12, "NW", false)}, "NW"}, []any{"s12", "s5"}}},
			},
			{
				label:  "minimum 3 (was 5)",
				probes: []probe{{"select", []any{[]any{shipment(3, "NW", false), shipment(2, "NW", false)}, "NW"}, []any{"s3"}}},
			},
			{
				label:  "limit 4 (was 2)",
				probes: []probe{{"select", []any{queue, "NW"}, []any{"s9", "s8", "s7", "s6"}}},
			},
		},
		Receipts: {
			{
				label: "goal: sum paid cents",
				probes: []probe{
					{"total", []any{append(append([]any{}, both...), receipt("c", "eur", 340, 0, "pending", false))}, float64(841)},
					{"total", []any{[]any{}}, float64(0)},
				},
			},
			{
				label:  "normalize currency",
				probes: []probe{{"currency", []any{" GbP "}, "gbp"}},
			},
			{
				label:  "exclude voids",
				probes: []probe{{"total", []any{[]any{paid, receipt("d", "eur", 340, 0, "paid", true)}}, float64(340)}},
			},
			{
				label:  "unique IDs",
				probes: []probe{{"total", []any{append(append([]any{}, both...), paidReceipt("a", "eur", 340))}, float64(841)}},
			},
			{
				label:  "EUR (was USD)",
				probes: []probe{{"total", []any{[]any{paidReceipt("x", " EuR ", 340), paidReceipt("y", "usd", 220)}}, float64(340)}},
			},
			{
				label:  "gross (was net)",
				probes: []probe{{"total", []any{[]any{receipt("a", "eur", 340, 25, "paid", false)}}, float64(340)}},
			},
		},
		Digest: {
			{
				label: "goal: recipient addresses",
				probes: []probe{
					{"recipients", []any{append(append([]any{}, mixed...), contact("free@example.org", "free", false))}, []any{"ana@example.org", "bob@example.org"}},
					{"recipients", []any{[]any{}}, []any{}},
				},
			},
			{
				label:  "normalize address",
				probes: []probe{{"email", []any{"  Lee@EXAMPLE.org "}, "lee@example.org"}},
			},
			{
				label:  "suppress opt-outs",
				probes: []probe{{"recipients", []any{[]any{a, contact("bob@example.org", "paid", true)}}, []any{"ana@example.org"}}},
			},
			{
				label:  "deduplicate",
				probes: []probe{{"recipients", []any{append(append([]any{}, mixed...), a)}, []any{"ana@example.org", "bob@example.org"}}},
			},
			{
				label:  "trial too (was paid only)",
				probes: []probe{{"recipients", []any{[]any{a, contact("bob@example.org", "trial", false)}}, []any{"ana@example.org", "bob@example.org"}}},
			},
			{
				label:  "source order (was sorted)",
				probes: []probe{{"recipients", []any{[]any{b, a, b}}, []any{"bob@example.org", "ana@example.org"}}},
			},
		},
	}
}

var checks = buildChecks()

// ProbeProgram keeps expectations and comparison in the parent process.
// A thrown call does not hide other scores.
const ProbeProgram = `
import * as work from './work.mjs';
import { readFileSync } from 'node:fs';
const calls = JSON.parse(readFileSync(0, 'utf8'));
const values = calls.map(([name, args]) => {
  try {
    return work[name](...args);
  } catch {
    return null;
  }
});
console.log(JSON.stringify(values));
`

func Calls(task Scenario) string {
	list := checks[task]
	var payload []any
	for _, item := range list {
		for _, p := range item.probes {
			payload = append(payload, []any{p.name, p.args})
		}
	}
	return jsjson.Stringify(payload, 0)
}

func deepStrictEqual(a, b any) bool {
	if a == nil && b == nil {
		return true
	}
	switch x := a.(type) {
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case string:
		y, ok := b.(string)
		return ok && x == y
	case float64:
		y, ok := b.(float64)
		return ok && math.Float64bits(x) == math.Float64bits(y)
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !deepStrictEqual(x[i], y[i]) {
				return false
			}
		}
		return true
	case *jsjson.Object:
		y, ok := b.(*jsjson.Object)
		if !ok || (x == nil) != (y == nil) {
			return false
		}
		if x == nil {
			return true
		}
		xk := x.Keys(false)
		yk := y.Keys(false)
		if len(xk) != len(yk) {
			return false
		}
		for _, k := range xk {
			yv := y.Get(k)
			if yv == jsjson.Undefined || !deepStrictEqual(x.Get(k), yv) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func Grade(task Scenario, output string) []bool {
	list := checks[task]
	allFalse := make([]bool, len(list))
	trimmed := jsjson.TrimSpace(output)
	lines := strings.Split(trimmed, "\n")
	parsed, err := jsjson.Parse(lines[len(lines)-1])
	if err != nil {
		return allFalse
	}
	results, ok := parsed.([]any)
	if !ok {
		return allFalse
	}
	out := make([]bool, len(list))
	index := 0
	for i, item := range list {
		n := len(item.probes)
		if index+n > len(results) {
			out[i] = false
			index += n
			continue
		}
		match := true
		for j, p := range item.probes {
			if !deepStrictEqual(results[index+j], p.expected) {
				match = false
				break
			}
		}
		out[i] = match
		index += n
	}
	return out
}
