// Package contextfit packs verified recall rules and guidance within byte budgets.
package contextfit

import (
	"errors"
	"math"
	"slices"
	"strings"

	"github.com/loktrishal-05/proofmemory/internal/gate"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

type Options struct {
	Explain          *bool
	Brief            bool
	MaxResponseBytes *int
	MaxBytes         *int
	Limit            *int // nil defaults to 5.
}

type Rule struct {
	ID          any
	RuleKey     any
	Claim       any
	Paths       any
	Reason      any
	ProvenBy    any
	ConfirmedBy any
}

type Withheld struct {
	Claim  string
	Reason string
}

type Warning struct {
	ID      any
	RuleKey any
	Why     string
}

type Event struct {
	ID           string
	Status       string
	Successor    any
	HasCurrent   bool
	Current      any
	CurrentCheck any
}

type Diagnostics struct {
	Repo                  string
	Events                []Event // nil omits events from the answer.
	Ref                   string
	Commit                string // "" omits commit from the answer.
	Source                string // "meko" or "caller".
	LocalReceiptIDs       []string
	NotTrueHere           []Warning
	CouldNotCheck         []Warning
	MissingReceiptIds     []string
	NextSteps             []string
	IgnoredWithoutReceipt int
}

// SerializeRecall keeps compact JSON for pinned (brief, explained, or
// response-limited) answers and pretty-printed JSON for legacy callers.
func SerializeRecall(answer *jsjson.Object) string {
	space := 2
	if answer.String("commit") != "" {
		space = 0
	}
	return jsjson.Stringify(answer, space)
}

func strVal(v any) string {
	s, _ := v.(string)
	return s
}

func quotes(text, claim, reason string) bool {
	return (claim != "" && strings.Contains(text, claim)) || (reason != "" && strings.Contains(text, reason))
}

func warningsToJSON(items []Warning) []any {
	out := make([]any, len(items))
	for i, w := range items {
		out[i] = jsjson.New("id", w.ID, "ruleKey", w.RuleKey, "why", w.Why)
	}
	return out
}

func stringsToJSON(items []string) []any {
	out := make([]any, len(items))
	for i, s := range items {
		out[i] = s
	}
	return out
}

func eventToJSON(e Event) *jsjson.Object {
	o := jsjson.New("id", e.ID, "status", e.Status)
	if e.Successor != nil && e.Successor != jsjson.Undefined {
		o.Set("successor", e.Successor)
	}
	if e.HasCurrent {
		o.Set("current", e.Current)
	}
	if e.CurrentCheck != nil && e.CurrentCheck != jsjson.Undefined {
		o.Set("currentCheck", e.CurrentCheck)
	}
	return o
}

type guide struct {
	standard   int
	text       string
	approved   bool
	references []int // indices into candidates
}

type packItem struct {
	isStandard bool
	index      int // index into candidates, or standard index into standards
}

func PackRecall(
	diagnostics Diagnostics,
	eligible []Rule,
	standards []string,
	withheld []Withheld,
	opts Options,
) (*jsjson.Object, error) {
	limit := 5
	if opts.Limit != nil {
		limit = *opts.Limit
	}
	// The legacy content budget still charges reasons even when brief hides them.
	remaining := math.Inf(1)
	if opts.MaxBytes != nil {
		remaining = float64(*opts.MaxBytes)
	}
	reserve := func(count, byteCount int) string {
		if count >= limit {
			return "over the limit"
		}
		if float64(byteCount) > remaining {
			return "over the byte budget"
		}
		remaining -= float64(byteCount)
		return ""
	}

	hidden := slices.Clone(withheld)
	var candidates []Rule
	omitted := []any{}
	for _, rule := range eligible {
		for _, field := range []any{rule.Claim, rule.Reason} {
			if _, ok := field.(string); !ok && field != nil && field != jsjson.Undefined {
				return nil, errors.New("Expected text for recall claim and reason")
			}
		}
		cost := len(jsjson.UTF8(strVal(rule.Claim))) + len(jsjson.UTF8(strVal(rule.Reason)))
		if why := reserve(len(candidates), cost); why != "" {
			omitted = append(omitted, jsjson.New("id", rule.ID, "why", why))
			hidden = append(hidden, Withheld{Claim: strVal(rule.Claim), Reason: strVal(rule.Reason)})
		} else {
			candidates = append(candidates, rule)
		}
	}

	var guides []guide
	documents := approvedDocuments(diagnostics.Repo)
	for standard, text := range standards {
		quoted := false
		for _, rule := range hidden {
			if quotes(text, rule.Claim, rule.Reason) {
				quoted = true
				break
			}
		}
		var why string
		if quoted {
			why = "quotes a withheld rule"
		} else {
			why = reserve(len(guides), len(jsjson.UTF8(text)))
		}
		if why == "" {
			var references []int
			if opts.MaxResponseBytes != nil {
				for i, rule := range candidates {
					if quotes(text, strVal(rule.Claim), strVal(rule.Reason)) {
						references = append(references, i)
					}
				}
			}
			guides = append(guides, guide{standard: standard, text: text, references: references, approved: matchesStandard(documents, text)})
		} else if opts.MaxBytes != nil || opts.MaxResponseBytes != nil {
			omitted = append(omitted, jsjson.New("standard", float64(standard), "why", why))
		}
	}

	visible := func(rule Rule) *jsjson.Object {
		if opts.Brief {
			return jsjson.New(
				"id", rule.ID,
				"ruleKey", rule.RuleKey,
				"claim", rule.Claim,
				"paths", rule.Paths,
			)
		}
		return jsjson.New(
			"id", rule.ID,
			"ruleKey", rule.RuleKey,
			"claim", rule.Claim,
			"reason", rule.Reason,
			"paths", rule.Paths,
			"provenBy", rule.ProvenBy,
			"confirmedBy", rule.ConfirmedBy,
		)
	}

	notTrueJSON := warningsToJSON(diagnostics.NotTrueHere)
	couldNotJSON := warningsToJSON(diagnostics.CouldNotCheck)
	missingJSON := stringsToJSON(diagnostics.MissingReceiptIds)
	nextStepsJSON := stringsToJSON(diagnostics.NextSteps)
	localJSON := stringsToJSON(diagnostics.LocalReceiptIDs)

	excludedRule := make([]bool, len(candidates))
	excludedStd := make([]bool, len(standards))
	render := func() *jsjson.Object {
		rules := []any{}
		includedIDs := map[string]bool{}
		omissions := make([]any, len(omitted))
		copy(omissions, omitted)
		const over = "over the response byte budget"
		for i, rule := range candidates {
			if excludedRule[i] {
				omissions = append(omissions, jsjson.New("id", rule.ID, "why", over))
			} else {
				rules = append(rules, visible(rule))
				if id, ok := rule.ID.(string); ok {
					includedIDs[id] = true
				}
			}
		}
		approved := []any{}
		unverified := []any{}
		for _, g := range guides {
			blocked := false
			for _, refIdx := range g.references {
				if excludedRule[refIdx] {
					blocked = true
					break
				}
			}
			if blocked {
				omissions = append(omissions, jsjson.New("standard", float64(g.standard), "why", "quotes a withheld rule"))
			} else if excludedStd[g.standard] {
				omissions = append(omissions, jsjson.New("standard", float64(g.standard), "why", over))
			} else if g.approved {
				approved = append(approved, g.text)
			} else {
				unverified = append(unverified, g.text)
			}
		}
		answer := jsjson.New("ref", diagnostics.Ref)
		if diagnostics.Commit != "" {
			answer.Set("commit", diagnostics.Commit)
		}
		answer.Set("source", diagnostics.Source)
		answer.Set("rules", rules)
		answer.Set("notTrueHere", notTrueJSON)
		answer.Set("couldNotCheck", couldNotJSON)
		answer.Set("missingReceiptIds", missingJSON)
		answer.Set("nextSteps", nextStepsJSON)
		if len(localJSON) > 0 {
			answer.Set("localReceiptIds", localJSON)
		}
		if diagnostics.Events != nil {
			explained := make([]any, len(diagnostics.Events))
			for i, ev := range diagnostics.Events {
				if ev.Status == "passed" && !includedIDs[ev.ID] {
					ev.Status = "omitted"
				}
				explained[i] = eventToJSON(ev)
			}
			answer.Set("events", explained)
		}
		answer.Set("omitted", omissions)
		answer.Set("approvedStandards", approved)
		answer.Set("unverifiedGuidance", unverified)
		answer.Set("omittedStandards", float64(len(standards)-len(approved)-len(unverified)))
		answer.Set("ignoredWithoutReceipt", float64(diagnostics.IgnoredWithoutReceipt))
		return answer
	}

	if opts.MaxResponseBytes == nil {
		return render(), nil
	}

	// At most five rules and five excerpts reach the public renderer. Prefer
	// earlier items. A short excerpt can cost less than its omission warning.
	items := make([]packItem, 0, len(candidates)+len(guides))
	costs := make([]int, 0, len(candidates)+len(guides))
	for i, rule := range candidates {
		items = append(items, packItem{isStandard: false, index: i})
		costs = append(costs, len(jsjson.Stringify(visible(rule), 0)))
	}
	for _, g := range guides {
		items = append(items, packItem{isStandard: true, index: g.standard})
		costs = append(costs, len(jsjson.Stringify(standards[g.standard], 0)))
	}

	var fit func(index, available int) *jsjson.Object
	fit = func(index, available int) *jsjson.Object {
		// Prune impossible combinations before serializing the complete answer.
		if available < 0 {
			return nil
		}
		if index == len(items) {
			answer := render()
			if len(SerializeRecall(answer)) <= *opts.MaxResponseBytes {
				return answer
			}
			return nil
		}
		if included := fit(index+1, available-costs[index]); included != nil {
			return included
		}
		item := items[index]
		if item.isStandard {
			excludedStd[item.index] = true
		} else {
			excludedRule[item.index] = true
		}
		result := fit(index+1, available)
		if item.isStandard {
			excludedStd[item.index] = false
		} else {
			excludedRule[item.index] = false
		}
		return result
	}

	base := jsjson.New("ref", diagnostics.Ref)
	if diagnostics.Commit != "" {
		base.Set("commit", diagnostics.Commit)
	}
	if diagnostics.Events != nil {
		rawEvents := make([]any, len(diagnostics.Events))
		for i, ev := range diagnostics.Events {
			rawEvents[i] = eventToJSON(ev)
		}
		base.Set("events", rawEvents)
	}
	base.Set("source", diagnostics.Source)
	base.Set("notTrueHere", notTrueJSON)
	base.Set("couldNotCheck", couldNotJSON)
	base.Set("missingReceiptIds", missingJSON)
	base.Set("nextSteps", nextStepsJSON)
	if len(localJSON) > 0 {
		base.Set("localReceiptIds", localJSON)
	}
	base.Set("ignoredWithoutReceipt", float64(diagnostics.IgnoredWithoutReceipt))
	base.Set("omitted", omitted)

	answer := fit(0, *opts.MaxResponseBytes-len(jsjson.Stringify(base, 0)))
	if answer == nil {
		return nil, &gate.InvalidInput{Message: "maxResponseBytes is too small for mandatory recall warnings and omissions"}
	}
	return answer, nil
}
