// Builds docs/site/index.html and docs/site/slides.html from the ledger and
// saved results.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

// A failed build is reported like an uncaught exception in the Node script.
type buildError struct{ err error }

func fail(format string, args ...any) { panic(buildError{fmt.Errorf(format, args...)}) }

func main() {
	if err := build(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func build() (err error) {
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(buildError); ok {
				err = e.err
				return
			}
			panic(r)
		}
	}()
	root, err := findRoot()
	if err != nil {
		return err
	}
	b := &builder{root: root}
	page, deck, message := b.run()
	site := filepath.Join(root, "docs", "site")
	if err := os.MkdirAll(site, 0o777); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(site, "index.html"), []byte(page), 0o666); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(site, "slides.html"), []byte(deck), 0o666); err != nil {
		return err
	}
	fmt.Println(message)
	return nil
}

// findRoot looks for the documentation checkout from the working directory
// or binary location. PROOFMEMORY_DOCS_ROOT overrides it.
func findRoot() (string, error) {
	if root := os.Getenv("PROOFMEMORY_DOCS_ROOT"); root != "" {
		return filepath.Abs(root)
	}
	var starts []string
	if wd, err := os.Getwd(); err == nil {
		starts = append(starts, wd)
	}
	if exe, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		starts = append(starts, filepath.Dir(exe))
	}
	if len(starts) == 0 {
		return "", fmt.Errorf("cannot determine the working directory")
	}
	for _, start := range starts {
		dir := start
		for {
			docs, docsErr := os.Stat(filepath.Join(dir, "docs"))
			saved, savedErr := os.Stat(filepath.Join(dir, "results", "benchmark"))
			if docsErr == nil && docs.IsDir() && savedErr == nil && saved.IsDir() {
				return dir, nil
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	return "", fmt.Errorf("cannot find the documentation root with docs and results/benchmark")
}

type builder struct {
	root string
}

func (b *builder) read(path string) string {
	full := filepath.Join(b.root, filepath.FromSlash(path))
	data, err := os.ReadFile(full)
	if err != nil {
		if os.IsNotExist(err) {
			fail("ENOENT: no such file or directory, open '%s'", full)
		}
		fail("%v", err)
	}
	return jsjson.DecodeBytes(data)
}

func (b *builder) json(path string) any {
	text := b.read(path)
	v, err := jsjson.Parse(text)
	if err != nil {
		fail("Unexpected token in JSON at %s", path)
	}
	return v
}

// ---- small helpers ----

// trimJS follows JavaScript String.prototype.trim, including the BOM.
func trimJS(s string) string {
	return jsjson.TrimSpace(s)
}

func (b *builder) escape(v any) string { return escape(v) }

func escape(v any) string {
	text := jsString(v)
	text = strings.ReplaceAll(text, "&", "&amp;")
	text = strings.ReplaceAll(text, "<", "&lt;")
	text = strings.ReplaceAll(text, ">", "&gt;")
	text = strings.ReplaceAll(text, `"`, "&quot;")
	text = strings.ReplaceAll(text, "'", "&#39;")
	return text
}

// jsString renders a JSON value as JavaScript String() would.
func jsString(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return x
	case bool:
		if x {
			return "true"
		}
		return "false"
	case float64:
		return jsNumber(x)
	case int:
		return strconv.Itoa(x)
	case []any:
		parts := make([]string, len(x))
		for i, item := range x {
			if item == nil || item == jsjson.Undefined {
				continue
			}
			parts[i] = jsString(item)
		}
		return strings.Join(parts, ",")
	case *jsjson.Object:
		return "[object Object]"
	}
	if v == any(jsjson.Undefined) {
		return "undefined"
	}
	return fmt.Sprint(v)
}

// jsNumber formats a float the way ECMAScript Number.prototype.toString does.
func jsNumber(f float64) string {
	if f == 0 {
		return "0"
	}
	if f < 0 {
		return "-" + jsNumber(-f)
	}
	if f == 1e21 || f < 1e-6 && f != 0 {
		e := strconv.FormatFloat(f, 'e', -1, 64)
		return jsExponent(e)
	}
	s := strconv.FormatFloat(f, 'f', -1, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s
}

func jsExponent(e string) string {
	i := strings.IndexByte(e, 'e')
	mant, exp := e[:i], e[i+1:]
	sign := exp[0]
	digits := strings.TrimLeft(exp[1:], "0")
	if digits == "" {
		digits = "0"
	}
	return mant + "e" + string(sign) + digits
}

func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case float64:
		return x != 0 && x == x
	case int:
		return x != 0
	}
	return v != any(jsjson.Undefined)
}

func num(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	}
	return 0
}

// exactly one primitive is how `===` on parsed JSON behaves for two values.
func strictEqual(a, b any) bool {
	switch x := a.(type) {
	case nil:
		return b == nil
	case string:
		y, ok := b.(string)
		return ok && x == y
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case float64:
		y, ok := b.(float64)
		return ok && x == y
	case int:
		y, ok := b.(int)
		return ok && x == y
	}
	if a == any(jsjson.Undefined) || b == any(jsjson.Undefined) {
		return a == any(jsjson.Undefined) && b == any(jsjson.Undefined)
	}
	return a == b
}

func obj(v any) *jsjson.Object {
	o, _ := jsjson.ValueOf(v).(*jsjson.Object)
	return o
}

func arr(v any) []any {
	a, ok := v.([]any)
	if !ok {
		fail("Expected an array in saved results")
	}
	return a
}

func field(v any, key string) any {
	if v == nil || v == jsjson.Undefined {
		fail("Missing object for field %s in saved results", key)
	}
	return obj(v).Get(key)
}

func str(v any, key string) string {
	s, _ := field(v, key).(string)
	return s
}

func requiredText(v any, key string) string {
	s, ok := field(v, key).(string)
	if !ok {
		fail("Expected text for %s in saved results", key)
	}
	return s
}

// ---- saved benchmark data ----

var conditions = []string{"no memory", "ordinary Meko", "Meko + ProofMemory"}

type run struct {
	raw       *jsjson.Object
	key       string
	round     any
	task      string
	agent     string
	repeat    float64
	repeatOK  bool
	condition string
	kind      string
	finished  bool
	follows   bool
	code      any
}

func toRun(v any) run {
	if v == nil {
		fail("Null benchmark run")
	}
	o := obj(v)
	r := run{raw: o}
	r.key = o.String("key")
	r.round = o.Get("round")
	r.task = o.String("task")
	r.agent = o.String("agent")
	r.repeat, r.repeatOK = jsNumberValue(o.Get("repeat"))
	r.condition = o.String("condition")
	r.kind = o.String("kind")
	r.finished = truthy(o.Get("finished"))
	r.follows = truthy(o.Get("follows"))
	r.code = o.Get("code")
	return r
}

func jsNumberValue(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	}
	return 0, false
}

func (b *builder) savedRuns(file string) []run {
	text := trimJS(b.read("results/benchmark/" + file))
	var runs []run
	seen := map[string]int{}
	for _, line := range strings.Split(text, "\n") {
		if line == "" {
			continue
		}
		v, err := jsjson.Parse(line)
		if err != nil {
			fail("Unexpected token in JSON at results/benchmark/%s", file)
		}
		r := toRun(v)
		if i, ok := seen[r.key]; ok {
			runs[i] = r
		} else {
			seen[r.key] = len(runs)
			runs = append(runs, r)
		}
	}
	return runs
}

func groupKey(r run) string {
	return r.task + "/" + r.agent + "/" + jsNumber(r.repeat)
}

func matchedRuns(finished []run, variants []string) []run {
	var keys []string
	groups := map[string][]run{}
	for _, r := range finished {
		k := groupKey(r)
		if _, ok := groups[k]; !ok {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], r)
	}
	var out []run
	for _, k := range keys {
		group := groups[k]
		all := true
		for _, condition := range variants {
			found := false
			for _, r := range group {
				if r.condition == condition {
					found = true
					break
				}
			}
			if !found {
				all = false
				break
			}
		}
		if all {
			out = append(out, group...)
		}
	}
	return out
}

type countResult struct {
	good int
	all  int
}

func countRuns(runs []run, condition string, kind string) countResult {
	res := countResult{}
	for _, r := range runs {
		if r.condition == condition && (kind == "" || r.kind == kind) {
			res.all++
			if r.follows {
				res.good++
			}
		}
	}
	return res
}

func (b *builder) bars(runs []run) string {
	var rows strings.Builder
	for _, condition := range conditions {
		c := countRuns(runs, condition, "")
		if c.all == 0 {
			fmt.Fprint(&rows, "<div>", b.escape(condition), " — no finished runs</div>")
			continue
		}
		share := float64(100*c.good) / float64(c.all)
		fmt.Fprintf(&rows, `<div class="bar"><span>%s</span><i><b style="width:%s%%"></b></i><strong>%d/%d</strong></div>`,
			b.escape(condition), jsNumber(share), c.good, c.all)
	}
	return `<div class="bars">` + rows.String() + `</div>`
}

func (b *builder) kinds(runs []run) string {
	names := []struct{ kind, name string }{
		{"clean", "Memory has only the right rule"},
		{"wrong claim", "Memory also has a wrong claim"},
		{"stale rule", "Memory also has an outdated rule"},
	}
	var rows strings.Builder
	for _, entry := range names {
		present := false
		for _, r := range runs {
			if r.kind == entry.kind {
				present = true
				break
			}
		}
		if !present {
			continue
		}
		fmt.Fprintf(&rows, `<tr><th scope="row">%s</th>`, entry.name)
		for _, condition := range conditions {
			c := countRuns(runs, condition, entry.kind)
			if c.all > 0 {
				fmt.Fprintf(&rows, "<td>%d/%d</td>", c.good, c.all)
			} else {
				fmt.Fprint(&rows, "<td>—</td>")
			}
		}
		fmt.Fprint(&rows, "</tr>")
	}
	var heads strings.Builder
	for _, name := range conditions {
		fmt.Fprintf(&heads, `<th scope="col">%s</th>`, name)
	}
	return `<div class="scroll"><table><thead><tr><th scope="col">Runs that followed the rule</th>` + heads.String() +
		`</tr></thead><tbody>` + rows.String() + `</tbody></table></div>`
}

func (b *builder) marks(list any) string {
	var parts []string
	for _, item := range arr(list) {
		outcome := field(item, "outcome")
		parts = append(parts, `<span class="mark `+b.escape(outcome)+`">`+b.escape(outcome)+`</span>`)
	}
	return strings.Join(parts, " ")
}

// ---- receipts ----

type ledgerItem struct {
	receipt *jsjson.Object
	status  string
}

func (b *builder) ledger() []ledgerItem {
	ordered, err := store.ReceiptsOrdered(b.root)
	if err != nil {
		fail("%v", err)
	}
	items := make([]ledgerItem, len(ordered))
	for i, state := range ordered {
		items[i] = ledgerItem{state.Receipt, state.Status}
	}
	return items
}

func (b *builder) audit() store.Result {
	chain, err := store.Audit(b.root, nil)
	if err != nil {
		fail("%v", err)
	}
	if !chain.OK {
		fail("The ledger does not pass its audit")
	}
	return chain
}

func (b *builder) savedTest(receipt *jsjson.Object, rejectedID string, patches map[string]string) string {
	var tests []any
	if v := receipt.Get("tests"); v != nil && v != jsjson.Undefined {
		tests = arr(v)
	}
	if receipt.String("id") == rejectedID && len(tests) == 0 {
		patch, _ := patches[receipt.String("id")]
		return `<p>The gate stopped before the test ran. The receipt has no test. The session saved the patch.</p>
<details open><summary>Read the submitted test patch</summary><pre><code>` + b.escape(patch) + `</code></pre></details>`
	}
	var out strings.Builder
	for _, test := range tests {
		fmt.Fprintf(&out, `<details open><summary>Read the test · <code>%s</code></summary>
<pre><code>%s</code></pre></details>`, b.escape(field(test, "path")), b.escape(field(test, "content")))
	}
	return out.String()
}

func (b *builder) receiptCard(item ledgerItem, slide bool, rejectedID string, patches map[string]string) string {
	receipt := item.receipt
	status := item.status
	verdictJS := receipt.Get("verdict")
	good := verdictJS == "verified"
	verdict := verdictJS
	if slide {
		verdict = status
	}
	ledgerStatus := ""
	if status != jsString(verdict) {
		ledgerStatus = "<dt>Ledger status</dt><dd>" + b.escape(status) + "</dd>\n"
	}
	detail := receipt.Get("detail")
	if slide && receipt.String("id") == rejectedID {
		detail = "The gate rejected this patch before its test ran because no source file changed."
	}
	evidence := receipt.Get("evidence")
	var body string
	if good {
		without := field(evidence, "withoutChange")
		with := field(evidence, "withChange")
		var failure any = jsjson.Undefined
		if e := obj(evidence); e != nil {
			failure = e.Get("failure")
		}
		body = `<dt>Without the change</dt><dd>` + b.marks(without) + `</dd>
<dt>With the change</dt><dd>` + b.marks(with) + `</dd>
<dt>First failure</dt><dd>` + b.escape(failure) + `</dd>`
	} else {
		body = `<dt>Why</dt><dd>` + b.escape(detail) + `</dd>`
	}
	class := "bad"
	if good {
		class = "good"
	}
	tests := ""
	if !slide {
		tests = b.savedTest(receipt, rejectedID, patches)
	}
	return `<article class="receipt ` + class + `">
<header><code>` + b.escape(receipt.Get("id")) + `</code><strong class="stamp">` + b.escape(verdict) + `</strong></header>
<h3>` + b.escape(receipt.Get("claim")) + `</h3>
<p>` + b.escape(receipt.Get("reason")) + `</p>
<dl>
<dt>Submitted by</dt><dd>` + b.escape(receipt.Get("agent")) + `</dd>
` + ledgerStatus + body + `
</dl>
` + tests + `
</article>`
}
