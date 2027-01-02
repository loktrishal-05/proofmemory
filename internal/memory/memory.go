// Package memory audits and shares receipts, replays proofs for recall, and reviews branches.
package memory

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	contextfit "github.com/loktrishal-05/proofmemory/internal/context"
	"github.com/loktrishal-05/proofmemory/internal/gate"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/meko"
	"github.com/loktrishal-05/proofmemory/internal/run"
	"github.com/loktrishal-05/proofmemory/internal/security"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

const maxSafeInt = 9007199254740991
const maxLocalReplays = 5

var idPattern = regexp.MustCompile(`PM-[0-9a-f]{16}`)
var codeName = regexp.MustCompile(`_|[a-z0-9][A-Z]`)
var identifierPattern = regexp.MustCompile(`\b[A-Za-z_][A-Za-z0-9_]{4,}\b`)

// PolicyError reports a decision or ledger state that blocks the requested action.
type PolicyError struct {
	Message string
}

func (e *PolicyError) Error() string { return e.Message }

// MekoClient is the subset of *meko.Client required by Share.
type MekoClient interface {
	DatapackID() string
	FindMemory(text, receiptID, receiptHash string, promoted bool, beforeCreate func() error) (*jsjson.Object, error)
	PutArtifact(filename, content string) error
	AddMemory(text string, metadata *jsjson.Object) error
	AddTrace(seed, input, output, reasoning string) error
	Promote(memoryID string) error
}

// Searcher is implemented by *meko.Client for RecallFrom.
type Searcher interface {
	Search(query string, limit int) (any, error)
}

// Report records a promotion performed outside ProofMemory without checking Meko.
type Report struct {
	DatapackID string
	MemoryID   string
}

// Reader prompts for confirmation and returns (line, ok, err); ok==false represents undefined.
type Reader func(preview *jsjson.Object) (string, bool, error)

type RecallOpts struct {
	Paths            []string
	Explain          *bool
	Brief            bool
	MaxResponseBytes *int
	MaxBytes         *int
	Limit            *int
}

type RecallRequest struct {
	Query            *string
	MekoAnswer       any
	HasMekoAnswer    bool
	Ref              *string // nil defaults to "HEAD".
	Paths            []string
	Explain          *bool
	Brief            bool
	MaxResponseBytes *int
	MaxBytes         *int
}

func isNullish(v any) bool {
	return v == nil || v == jsjson.Undefined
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
		return x != 0 && !math.IsNaN(x)
	case int:
		return x != 0
	default:
		return v != jsjson.Undefined
	}
}

func jsString(v any) string {
	if v == jsjson.Undefined {
		return "undefined"
	}
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case float64:
		switch {
		case math.IsNaN(x):
			return "NaN"
		case math.IsInf(x, 1):
			return "Infinity"
		case math.IsInf(x, -1):
			return "-Infinity"
		}
		return jsjson.Stringify(x, 0)
	case int:
		return strconv.Itoa(x)
	case *jsjson.Object:
		if x == nil {
			return "null"
		}
		return "[object Object]"
	case []any:
		parts := make([]string, len(x))
		for i, item := range x {
			if !isNullish(item) {
				parts[i] = jsString(item)
			}
		}
		return strings.Join(parts, ",")
	default:
		return fmt.Sprint(v)
	}
}

func jsNumber(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	case bool:
		if x {
			return 1
		}
		return 0
	case nil:
		return 0
	case string:
		s := jsjson.TrimSpace(x)
		if s == "" {
			return 0
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return math.NaN()
		}
		return f
	default:
		return math.NaN()
	}
}

func strVal(v any) string {
	s, _ := v.(string)
	return s
}

func isLowerHex(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f')
}

// Matches /PM-[0-9a-f]{16}(?![0-9a-f])/g without RE2 lookahead.
func findReceiptIDs(s string) []string {
	var ids []string
	for _, match := range idPattern.FindAllStringIndex(s, -1) {
		end := match[1]
		if end < len(s) && isLowerHex(s[end]) {
			continue
		}
		ids = append(ids, s[match[0]:end])
	}
	return ids
}

func describe(receipt *jsjson.Object) contextfit.Rule {
	return contextfit.Rule{
		ID:       receipt.Get("id"),
		RuleKey:  receipt.Get("ruleKey"),
		Claim:    receipt.Get("claim"),
		Reason:   receipt.Get("reason"),
		Paths:    receipt.Get("paths"),
		ProvenBy: receipt.Get("agent"),
	}
}

func describeObj(receipt *jsjson.Object) *jsjson.Object {
	return jsjson.New(
		"id", receipt.Get("id"),
		"ruleKey", receipt.Get("ruleKey"),
		"claim", receipt.Get("claim"),
		"reason", receipt.Get("reason"),
		"paths", receipt.Get("paths"),
		"provenBy", receipt.Get("agent"),
	)
}

func RunProof(dir string, receipt *jsjson.Object, mode gate.ReplayMode) (gate.Replay, error) {
	return gate.RunProof(dir, receipt, mode)
}

func Replay(repo, ref string, list []*jsjson.Object, strict bool) (map[string]gate.Replay, error) {
	commit, err := run.ResolveCommit(repo, ref)
	if err != nil {
		return nil, err
	}
	return replayAt(repo, commit, list, strict)
}

func replayAt(repo, commit string, list []*jsjson.Object, strict bool) (map[string]gate.Replay, error) {
	mode := gate.ReplayNormally
	if strict {
		mode = gate.ReplayStrict
	}
	// Each receipt gets a clean checkout, so one receipt's test files cannot affect another's result.
	runs, err := run.MapLimit(list, func(receipt *jsjson.Object) (gate.Replay, error) {
		res, err := run.WithWorktree(repo, commit, func(dir string) (gate.Replay, error) {
			return RunProof(dir, receipt, mode)
		})
		if err != nil {
			if errors.Is(err, run.ErrTrackedSymlink) {
				return gate.Replay{TestRun: run.TestRun{Outcome: "error", Detail: err.Error()}}, nil
			}
			if !strict {
				return gate.Replay{}, err
			}
			return gate.Replay{TestRun: run.TestRun{Outcome: "error", Tests: 0, Skipped: 0, Detail: "Could not prepare or run proof"}}, nil
		}
		return res, nil
	})
	if err != nil {
		return nil, err
	}
	out := make(map[string]gate.Replay, len(list))
	for i, receipt := range list {
		out[receipt.String("id")] = runs[i]
	}
	return out, nil
}

func MemoryText(receipt *jsjson.Object) string {
	paths := ""
	if list, ok := receipt.Get("paths").([]any); ok {
		parts := make([]string, len(list))
		for i, item := range list {
			if !isNullish(item) {
				parts[i] = jsString(item)
			}
		}
		paths = strings.Join(parts, ", ")
	}
	return fmt.Sprintf(
		"[%s] %s Reason: %s Applies to: %s. Rule: %s. Proven by a test, submitted by %s.",
		jsString(receipt.Get("id")),
		jsString(receipt.Get("claim")),
		jsString(receipt.Get("reason")),
		paths,
		jsString(receipt.Get("ruleKey")),
		jsString(receipt.Get("agent")),
	)
}

func ReceiptDetails(repo, id string) (*store.State, error) {
	found, err := store.Receipts(repo)
	if err != nil {
		return nil, err
	}
	state := found[id]
	if state == nil {
		return nil, &PolicyError{Message: "No receipt" + receiptIDSuffix(id) + " in this project. Use proofmemory list to find receipt IDs."}
	}
	return state, nil
}

func receiptIDSuffix(id string) string {
	if id == "" || idPattern.FindString(id) != id {
		return ""
	}
	safe, err := security.Redact(id, security.Options{})
	if err != nil || safe != id {
		return ""
	}
	return " " + id
}

func recordOrder(records []any) []string {
	seen := map[string]bool{}
	var order []string
	for _, v := range records {
		entry, ok := v.(*jsjson.Object)
		if !ok || entry == nil || entry.Get("type") != "receipt" {
			continue
		}
		id := entry.String("id")
		verdict := entry.String("verdict")
		if id == "" || (verdict != "verified" && verdict != "rejected" && verdict != "inconclusive") {
			continue
		}
		if !seen[id] {
			seen[id] = true
			order = append(order, id)
		}
	}
	return order
}

func Publication(repo, id string, datapackID, memoryID *string) (*jsjson.Object, error) {
	history := store.History{}
	check, err := store.Audit(repo, history)
	if err != nil {
		return nil, err
	}
	if !check.OK || check.DroppedTail {
		reason := check.Reason
		if reason == "" {
			reason = "incomplete tail"
		}
		return nil, &PolicyError{Message: "Ledger audit failed: " + reason}
	}
	found := history[id]
	if found == nil {
		return nil, &PolicyError{Message: "No receipt" + receiptIDSuffix(id) + " in this project. Use proofmemory list to find receipt IDs."}
	}
	if found.Status != "verified" && found.Status != "shared" {
		return nil, &PolicyError{Message: fmt.Sprintf("Receipt%s is %s, so it cannot be shared. Use proofmemory show ID for details", receiptIDSuffix(id), found.Status)}
	}
	receipt := found.Receipt
	tests, _ := receipt.Get("tests").([]any)
	evidence, _ := receipt.Get("evidence").(*jsjson.Object)
	failure, failureOK := evidence.Get("failure").(string)
	if len(tests) == 0 || !failureOK {
		return nil, &PolicyError{Message: "Cannot preview a publication without its proof test and failure detail"}
	}
	if memoryID != nil && jsjson.TrimSpace(*memoryID) == "" {
		return nil, &gate.InvalidInput{Message: "A Meko memory ID is required"}
	}
	var predecessor any
	ruleKey := receipt.Get("ruleKey")
	for _, otherID := range recordOrder(check.Records) {
		item := history[otherID]
		if item != nil && item.Status == "shared" && sameRuleKey(item.Receipt.Get("ruleKey"), ruleKey) && item.Receipt.Get("id") != id {
			predecessor = item.Receipt.Get("id")
			break
		}
	}
	if _, ok := receipt.Get("paths").([]any); !ok {
		return nil, errors.New("Cannot publish a receipt without a paths array")
	}
	text := MemoryText(receipt)
	artifact := jsjson.New("filename", id+".json", "hash", gate.Digest(jsjson.CanonicalJSON(receipt)))
	metadata := jsjson.New(
		"receiptId", id,
		"ruleKey", ruleKey,
		"receiptHash", receipt.Get("hash"),
		"artifactHash", artifact.Get("hash"),
	)
	reasoning := fmt.Sprintf("Without the change its test failed: %s. With the change it passed.", failure)
	trace := jsjson.New("seed", id, "input", "Share "+id, "output", text, "reasoning", reasoning)

	confirmedByVal := any(jsjson.Undefined)
	if found.ConfirmedBy != "" {
		confirmedByVal = found.ConfirmedBy
	}
	datapackVal := any(nil)
	if datapackID != nil {
		datapackVal = *datapackID
	}
	mode := "promote"
	memoryIDVal := any(jsjson.Undefined)
	if memoryID != nil {
		mode = "unconfirmed report"
		memoryIDVal = *memoryID
	}
	fields := jsjson.New(
		"receipt", receipt,
		"status", found.Status,
		"confirmedBy", confirmedByVal,
		"predecessor", predecessor,
		"datapackId", datapackVal,
		"mode", mode,
		"memoryId", memoryIDVal,
		"text", text,
		"metadata", metadata,
		"artifact", artifact,
		"trace", trace,
	)
	raw := jsjson.CanonicalJSON(fields)
	redacted, err := security.Redact(fields, security.Options{})
	if err != nil {
		return nil, err
	}
	if raw != jsjson.CanonicalJSON(redacted) {
		return nil, &PolicyError{Message: "Possible secret in publication for receipt" + receiptIDSuffix(id) + ". Review it with proofmemory show ID and check MEKO_DATAPACK_ID."}
	}
	fields.Set("digest", gate.Digest(raw))
	return fields, nil
}

func sameRuleKey(a, b any) bool {
	if _, ok := a.([]any); ok {
		return false
	}
	if _, ok := a.(*jsjson.Object); ok {
		return false
	}
	return a == b
}

func cloneObject(o *jsjson.Object) (*jsjson.Object, error) {
	parsed, err := jsjson.Parse(jsjson.Stringify(o, 0))
	if err != nil {
		return nil, err
	}
	return parsed.(*jsjson.Object), nil
}

// Share promotes a verified receipt through Meko and records the confirmed event.
func Share(repo, id string, target MekoClient, read Reader) (*jsjson.Object, error) {
	return share(repo, id, target, nil, read)
}

// ShareReport records a promotion reported without checking Meko.
func ShareReport(repo, id string, report Report, read Reader) (*jsjson.Object, error) {
	return share(repo, id, nil, &report, read)
}

func share(repo, id string, mekoTarget MekoClient, report *Report, read Reader) (*jsjson.Object, error) {
	preview := func() (*jsjson.Object, error) {
		if report != nil {
			return Publication(repo, id, &report.DatapackID, &report.MemoryID)
		}
		dp := mekoTarget.DatapackID()
		return Publication(repo, id, &dp, nil)
	}
	plan, err := preview()
	if err != nil {
		return nil, err
	}
	if plan.String("status") == "shared" {
		return jsjson.New("id", id, "status", plan.Get("status"), "confirmedBy", plan.Get("confirmedBy"), "note", "Already shared"), nil
	}
	if jsjson.TrimSpace(plan.String("datapackId")) == "" {
		return nil, &gate.InvalidInput{Message: "Set MEKO_DATAPACK_ID before confirming"}
	}
	cloned, err := cloneObject(plan)
	if err != nil {
		return nil, err
	}
	line, ok, err := read(cloned)
	if err != nil {
		return nil, err
	}
	if !ok || line != id+" "+plan.String("digest") {
		return nil, &gate.InvalidInput{Message: "Publication cancelled or confirmation mismatched"}
	}
	var actions []string
	check := func(action string) error {
		fresh, err := preview()
		if err != nil {
			return err
		}
		if fresh.String("digest") != plan.String("digest") {
			return &PolicyError{Message: "Publication changed. Review a fresh preview"}
		}
		if action != "" {
			actions = append(actions, action)
		}
		return nil
	}
	promote := func(client MekoClient) (any, error) {
		receipt := plan.Get("receipt").(*jsjson.Object)
		text := plan.String("text")
		artifact := plan.Get("artifact").(*jsjson.Object)
		metadata := plan.Get("metadata").(*jsjson.Object)
		trace := plan.Get("trace").(*jsjson.Object)
		find := func(promoted bool) (*jsjson.Object, error) {
			return client.FindMemory(text, id, receipt.String("hash"), promoted, func() error {
				return check("conversation_create")
			})
		}
		// A previous attempt may have succeeded before the reply was lost.
		existing, err := find(true)
		if err != nil {
			return "", err
		}
		if existing != nil {
			return existing.Get("id"), nil
		}
		memoryObj, err := find(false)
		if err != nil {
			return "", err
		}
		if memoryObj == nil {
			if err := check("artifact_put"); err != nil {
				return "", err
			}
			if err := client.PutArtifact(artifact.String("filename"), jsjson.CanonicalJSON(receipt)); err != nil {
				return "", err
			}
			if err := check("memory_add"); err != nil {
				return "", err
			}
			if err := client.AddMemory(text, metadata); err != nil {
				return "", err
			}
			memoryObj, err = find(false)
			if err != nil {
				return "", err
			}
		}
		if memoryObj == nil || !truthy(memoryObj.Get("id")) {
			return "", &PolicyError{Message: fmt.Sprintf("Meko does not list %s yet", id)}
		}
		if err := check("conversation_add_message"); err != nil {
			return "", err
		}
		if err := client.AddTrace(trace.String("seed"), trace.String("input"), trace.String("output"), trace.String("reasoning")); err != nil {
			return "", err
		}
		if err := check("memory_promote"); err != nil {
			return "", err
		}
		if err := client.Promote(jsString(memoryObj.Get("id"))); err != nil {
			return "", err
		}
		promoted, err := find(true)
		if err != nil {
			return "", err
		}
		if promoted == nil {
			return "", &PolicyError{Message: fmt.Sprintf("Meko has not confirmed %s as shared", id)}
		}
		return promoted.Get("id"), nil
	}

	wrapErr := func(err error) error {
		var unavailable *meko.MekoUnavailable
		if len(actions) == 0 {
			if errors.As(err, &unavailable) {
				return &meko.MekoUnavailable{Message: "Could not connect to Meko for publication"}
			}
			return err
		}
		why := "Publication interrupted"
		var policyErr *PolicyError
		if errors.As(err, &policyErr) {
			why = policyErr.Message
		}
		msg := fmt.Sprintf("%s. %s may have occurred. Reconcile Meko and the ledger before retrying.", why, strings.Join(actions, ", "))
		if errors.As(err, &unavailable) {
			return &meko.MekoUnavailable{Message: msg}
		}
		return &PolicyError{Message: msg}
	}

	if err := check(""); err != nil {
		return nil, wrapErr(err)
	}
	confirmedBy := "meko"
	var memID any
	if report != nil {
		confirmedBy = "reported"
		memID = plan.String("memoryId")
	} else {
		var err error
		memID, err = promote(mekoTarget)
		if err != nil {
			return nil, wrapErr(err)
		}
	}
	event := jsjson.New(
		"type", "shared",
		"receiptId", id,
		"memoryId", memID,
		"confirmedBy", confirmedBy,
		"at", time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
	)
	var checkErr error
	if _, err := store.Record(repo, event, func() bool {
		checkErr = check("")
		return checkErr == nil
	}); err != nil {
		return nil, wrapErr(err)
	}
	if checkErr != nil {
		return nil, wrapErr(checkErr)
	}
	note := "Recorded as reported. ProofMemory did not check Meko"
	if confirmedBy == "meko" {
		note = "Confirmed in Meko"
	}
	return jsjson.New("id", id, "status", "shared", "confirmedBy", confirmedBy, "note", note), nil
}

func CheckBytes(maxBytes *int) error {
	if maxBytes != nil && (*maxBytes < 0 || int64(*maxBytes) > maxSafeInt) {
		return &gate.InvalidInput{Message: "maxBytes must be a non-negative integer"}
	}
	return nil
}

func RecallOptions(paths []string, maxBytes *int, brief bool, maxResponseBytes *int) (RecallOpts, error) {
	for _, p := range paths {
		if jsjson.TrimSpace(p) == "" || strings.ContainsRune(p, 0) {
			return RecallOpts{}, &gate.InvalidInput{Message: "paths must be a list of file paths"}
		}
	}
	if err := CheckBytes(maxBytes); err != nil {
		return RecallOpts{}, err
	}
	if maxResponseBytes != nil && (*maxResponseBytes < 0 || int64(*maxResponseBytes) > maxSafeInt) {
		return RecallOpts{}, &gate.InvalidInput{Message: "maxResponseBytes must be a non-negative integer"}
	}
	normalized := make([]string, len(paths))
	for i, p := range paths {
		clean, err := gate.NormalPath(strings.ReplaceAll(p, "\\", "/"))
		if err != nil {
			return RecallOpts{}, err
		}
		normalized[i] = clean
	}
	return RecallOpts{Paths: normalized, MaxBytes: maxBytes, Brief: brief, MaxResponseBytes: maxResponseBytes}, nil
}

func RecallDecisions(repo string, req RecallRequest) (*jsjson.Object, error) {
	return RecallFrom(repo, nil, req)
}

func RecallFrom(repo string, client Searcher, req RecallRequest) (*jsjson.Object, error) {
	ref := "HEAD"
	if req.Ref != nil {
		ref = *req.Ref
	}
	if jsjson.TrimSpace(ref) == "" || strings.ContainsRune(ref, 0) {
		return nil, &gate.InvalidInput{Message: "ref must be non-empty text"}
	}
	opts, err := RecallOptions(req.Paths, req.MaxBytes, req.Brief, req.MaxResponseBytes)
	if err != nil {
		return nil, err
	}
	opts.Explain = req.Explain
	if req.HasMekoAnswer == (req.Query != nil) {
		return nil, &gate.InvalidInput{Message: "Supply exactly one of query and mekoAnswer"}
	}
	if req.HasMekoAnswer {
		return Recall(repo, req.MekoAnswer, ref, opts)
	}
	if jsjson.TrimSpace(*req.Query) == "" {
		return nil, &gate.InvalidInput{Message: "query must be non-empty text"}
	}
	if client == nil {
		c, err := meko.FromEnvironment()
		if err != nil {
			return nil, err
		}
		client = c
	}
	answer, err := client.Search(*req.Query, 20)
	if err != nil {
		return nil, err
	}
	return replayAnswer(repo, answer, ref, opts, "meko", *req.Query)
}

// Recall replays caller-supplied search results; caller JSON cannot attest to its origin.
func Recall(repo string, answer any, ref string, opts RecallOpts) (*jsjson.Object, error) {
	return replayAnswer(repo, answer, ref, opts, "caller", "")
}

func sameCount(v any, n int) bool {
	switch x := v.(type) {
	case float64:
		return x == float64(n)
	case int:
		return x == n
	default:
		return false
	}
}

type ruleKeyTag struct {
	kind int // 0=undefined, 1=string, 2=other-scalar
	str  string
}

func makeRuleKeyTag(v any) (ruleKeyTag, bool) {
	if v == jsjson.Undefined {
		return ruleKeyTag{kind: 0}, true
	}
	if s, ok := v.(string); ok {
		return ruleKeyTag{kind: 1, str: s}, true
	}
	if _, ok := v.([]any); ok {
		return ruleKeyTag{}, false
	}
	if _, ok := v.(*jsjson.Object); ok {
		return ruleKeyTag{}, false
	}
	return ruleKeyTag{kind: 2, str: jsjson.CanonicalJSON(v)}, true
}

// ReceiptPathsOverlap checks declared scopes against normalized task paths.
func ReceiptPathsOverlap(raw any, paths []string, ignoreCase bool) bool {
	scopes, _ := raw.([]any)
	for _, value := range scopes {
		scope, ok := value.(string)
		if !ok || jsjson.TrimSpace(scope) == "" || strings.ContainsRune(scope, 0) {
			continue
		}
		scope, err := gate.NormalPath(scope)
		if err != nil {
			continue
		}
		if ignoreCase {
			scope = gate.LowerPath(scope)
		}
		for _, target := range paths {
			if scope == "." && target != "." {
				continue
			}
			if ignoreCase {
				target = gate.LowerPath(target)
			}
			if gate.MatchesPath([]string{scope}, target) || gate.MatchesPath([]string{target}, scope) {
				return true
			}
		}
	}
	return false
}

func discoverLocal(known store.History, hits map[string]bool, paths []string, query string) []string {
	terms := map[string]bool{}
	strong := map[string]bool{}
	for _, term := range identifierPattern.FindAllString(query, -1) {
		lower := strings.ToLower(term)
		terms[lower] = true
		// A name written as code (tenant_id, tenantId), in the query or the rule, is evidence on its own. A plain word is not.
		if codeName.MatchString(term) {
			strong[lower] = true
		}
	}
	var named []string
	for _, field := range strings.Fields(strings.ToLower(query)) {
		named = append(named, strings.Trim(field, ".,:;!?()[]{}\"'`"))
	}
	byIdentifier := map[string]bool{}
	owners := map[string]string{}
	byPath := map[string]bool{}
	for id, item := range known {
		if item.Status != "shared" {
			continue
		}
		receipt := item.Receipt
		if len(paths) > 0 && !hits[id] && ReceiptPathsOverlap(receipt.Get("paths"), paths, false) {
			byPath[id] = true
		}
		// A full rule key such as shop.trimmed-ids names its rule, although each part may be a plain or short word.
		key := strings.ToLower(receipt.String("ruleKey"))
		if !hits[id] && !byPath[id] && strings.ContainsAny(key, "._-") && slices.Contains(named, key) {
			byIdentifier[id] = true
		}
		if len(terms) == 0 {
			continue
		}
		for _, term := range identifierPattern.FindAllString(receipt.String("ruleKey")+" "+receipt.String("claim"), -1) {
			written := term
			term = strings.ToLower(term)
			if !terms[term] {
				continue
			}
			if codeName.MatchString(written) {
				strong[term] = true
			}
			// An identifier is rare when it occurs in exactly one shared receipt.
			if owner, exists := owners[term]; !exists {
				owners[term] = id
			} else if owner != id {
				owners[term] = ""
			}
		}
	}
	// One plain word shared with a rule is a coincidence more often than a match: require a code name or two words.
	words := map[string]int{}
	for term, id := range owners {
		if id == "" || hits[id] || byPath[id] {
			continue
		}
		words[id]++
		if strong[term] || words[id] >= 2 {
			byIdentifier[id] = true
		}
	}
	ids := append(slices.SortedFunc(maps.Keys(byPath), jsjson.Compare), slices.SortedFunc(maps.Keys(byIdentifier), jsjson.Compare)...)
	return ids[:min(maxLocalReplays, len(ids))]
}

func replayAnswer(repo string, answer any, ref string, opts RecallOpts, source, query string) (*jsjson.Object, error) {
	invalidAnswer := func(msg string) error {
		if source == "meko" {
			return &meko.MekoUnavailable{Message: msg}
		}
		return &gate.InvalidInput{Message: msg}
	}
	ansObj, ok := jsjson.ValueOf(answer).(*jsjson.Object)
	if !ok || ansObj == nil {
		return nil, invalidAnswer("Pass the whole knowledgebase_search answer as a JSON object with a results list")
	}
	if err := meko.CheckMekoError("knowledgebase_search", ansObj, false, ""); err != nil {
		return nil, err
	}
	results, ok := jsjson.ValueOf(ansObj.Get("results")).([]any)
	if !ok {
		return nil, invalidAnswer("The Meko answer has no results list. Pass the whole answer of knowledgebase_search")
	}
	if count := ansObj.Get("count"); count != jsjson.Undefined && !sameCount(count, len(results)) {
		return nil, invalidAnswer("The knowledgebase_search count does not match the results list")
	}
	known, err := store.Receipts(repo)
	if err != nil {
		return nil, err
	}
	explain := opts.Explain != nil && *opts.Explain
	var idOrder []string
	idSet := map[string]bool{}
	var standards []string
	ignored := 0
	for index, rawResult := range results {
		result, ok := jsjson.ValueOf(rawResult).(*jsjson.Object)
		if !ok || result == nil {
			return nil, invalidAnswer(fmt.Sprintf("Invalid knowledgebase_search result at index %d", index))
		}
		chunkText, chunkOK := result.Get("chunk_text").(string)
		mfVal := result.Get("metadata_filters")
		var mf *jsjson.Object
		mfOK := true
		if mfVal != jsjson.Undefined {
			mf, mfOK = jsjson.ValueOf(mfVal).(*jsjson.Object)
			if mf == nil {
				mfOK = false
			}
		}
		docVal := result.Get("document_id")
		docID, docIsStr := docVal.(string)
		docOK := isNullish(docVal) || docIsStr
		if !chunkOK || jsjson.TrimSpace(chunkText) == "" || !mfOK || !docOK {
			return nil, invalidAnswer(fmt.Sprintf("Invalid knowledgebase_search result at index %d", index))
		}
		// Meko only suggests which receipts matter. The rule text always comes from the ledger.
		// Explained hits must occur in search text. Preserve legacy metadata matching by default.
		hit := jsjson.Stringify(result, 0)
		if explain {
			hit = chunkText
		}
		mentioned := findReceiptIDs(hit)
		for _, id := range mentioned {
			if !idSet[id] {
				idSet[id] = true
				idOrder = append(idOrder, id)
			}
		}
		isFile := mf != nil && mf.Get("source") != "memory" && !truthy(mf.Get("memory_id")) &&
			docIsStr && jsjson.TrimSpace(docID) != ""
		if isFile {
			standards = append(standards, chunkText)
		} else if !slices.ContainsFunc(mentioned, func(id string) bool {
			return known[id] != nil && known[id].Status == "shared"
		}) {
			ignored++
		}
	}
	var localIDs []string
	if source == "meko" {
		localIDs = discoverLocal(known, idSet, opts.Paths, query)
		idOrder = append(idOrder, localIDs...)
	}
	var suggested []*jsjson.Object
	for _, id := range idOrder {
		if item := known[id]; item != nil && item.Status == "shared" {
			suggested = append(suggested, item.Receipt)
		}
	}
	commit, err := run.ResolveCommit(repo, ref)
	if err != nil {
		return nil, err
	}
	runs, err := replayAt(repo, commit, suggested, false)
	if err != nil {
		return nil, err
	}
	// Tests take time. Someone may have revoked or replaced a rule meanwhile.
	current, err := store.Receipts(repo)
	if err != nil {
		return nil, err
	}
	var missing []string
	for _, id := range idOrder {
		if current[id] == nil {
			missing = append(missing, id)
		}
	}
	check := func(id string) string {
		r, ok := runs[id]
		if !ok || known[id] == nil || current[id] == nil || known[id].Receipt.Get("hash") != current[id].Receipt.Get("hash") {
			return "untested"
		}
		switch r.Outcome {
		case "pass":
			return "passed"
		case "fail":
			return "failed"
		case "error":
			return "unknown"
		default:
			return "untested"
		}
	}
	var events []contextfit.Event
	if explain {
		shared := map[ruleKeyTag]string{}
		for _, item := range current {
			if item.Status == "shared" {
				if tag, ok := makeRuleKeyTag(item.Receipt.Get("ruleKey")); ok {
					shared[tag] = item.Receipt.String("id")
				}
			}
		}
		events = []contextfit.Event{}
		for _, id := range idOrder {
			item := current[id]
			if item == nil {
				events = append(events, contextfit.Event{ID: id, Status: "missing"})
			} else if item.Status == "shared" {
				events = append(events, contextfit.Event{ID: id, Status: check(id)})
			} else if item.ConfirmedBy != "" {
				ev := contextfit.Event{
					ID:         id,
					Status:     item.Status,
					HasCurrent: true,
					Current:    nil,
				}
				if item.Successor != "" {
					ev.Successor = item.Successor
				}
				if tag, ok := makeRuleKeyTag(item.Receipt.Get("ruleKey")); ok {
					if latest, exists := shared[tag]; exists {
						ev.Current = latest
						if latest != "" {
							ev.CurrentCheck = check(latest)
						}
					}
				}
				events = append(events, ev)
			}
		}
	}

	var eligible []*jsjson.Object
	var notTrueHere []contextfit.Warning
	var couldNotCheck []contextfit.Warning
	for _, receipt := range suggested {
		id := receipt.String("id")
		ruleKey := receipt.Get("ruleKey")
		if current[id] == nil || current[id].Status != "shared" || check(id) == "untested" {
			continue
		}
		r := runs[id]
		// Test messages can quote the claim or reason verbatim.
		if r.Outcome == "fail" {
			notTrueHere = append(notTrueHere, contextfit.Warning{ID: id, RuleKey: ruleKey, Why: "Assertion failed"})
		} else if r.Outcome == "error" {
			why := "Proof test error"
			if r.Skipped > 0 {
				why = "Proof test skipped cases"
			}
			couldNotCheck = append(couldNotCheck, contextfit.Warning{ID: id, RuleKey: ruleKey, Why: why})
		} else {
			eligible = append(eligible, receipt)
		}
	}

	if len(opts.Paths) > 0 && len(eligible) > 1 {
		// Stable sorting keeps Meko hits first when path relevance is equal.
		matches := make(map[*jsjson.Object]bool, len(eligible))
		for _, receipt := range eligible {
			if source == "meko" {
				matches[receipt] = ReceiptPathsOverlap(receipt.Get("paths"), opts.Paths, false)
				continue
			}
			rawPaths, ok := receipt.Get("paths").([]any)
			if !ok {
				if source == "caller" {
					return nil, errors.New("Expected a paths array for recall ranking")
				}
				continue
			}
			rPaths := make([]string, 0, len(rawPaths))
			for _, p := range rawPaths {
				if s, ok := p.(string); ok {
					rPaths = append(rPaths, s)
				}
			}
			matches[receipt] = slices.ContainsFunc(opts.Paths, func(target string) bool {
				return gate.MatchesPath(rPaths, target)
			})
		}
		slices.SortStableFunc(eligible, func(a, b *jsjson.Object) int {
			if matches[a] == matches[b] {
				return 0
			}
			if matches[a] {
				return -1
			}
			return 1
		})
	}

	rules := make([]contextfit.Rule, len(eligible))
	eligibleSet := make(map[string]bool, len(eligible))
	for i, receipt := range eligible {
		id := receipt.String("id")
		eligibleSet[id] = true
		r := describe(receipt)
		if cb := current[id].ConfirmedBy; cb != "" {
			r.ConfirmedBy = cb
		} else {
			r.ConfirmedBy = jsjson.Undefined
		}
		rules[i] = r
	}
	var withheld []contextfit.Withheld
	for _, id := range idOrder {
		item := current[id]
		if item == nil {
			item = known[id]
		}
		_, ran := runs[id]
		hidden := explain || (item != nil && (item.Status == "superseded" || item.Status == "revoked")) || ran
		if hidden && item != nil && !eligibleSet[id] {
			withheld = append(withheld, contextfit.Withheld{
				Claim:  strVal(item.Receipt.Get("claim")),
				Reason: strVal(item.Receipt.Get("reason")),
			})
		}
	}
	pinCommit := ""
	if opts.Brief || explain || opts.MaxResponseBytes != nil {
		pinCommit = commit
	}
	nextSteps := []string{}
	if len(missing) > 0 {
		nextSteps = []string{"Synchronise the trusted ledger for this project and retry recall."}
	}
	return contextfit.PackRecall(contextfit.Diagnostics{
		Ref:                   ref,
		Commit:                pinCommit,
		Events:                events,
		Source:                source,
		LocalReceiptIDs:       localIDs,
		NotTrueHere:           notTrueHere,
		CouldNotCheck:         couldNotCheck,
		MissingReceiptIds:     missing,
		NextSteps:             nextSteps,
		IgnoredWithoutReceipt: ignored,
	}, rules, standards, withheld, contextfit.Options{
		Explain:          opts.Explain,
		Brief:            opts.Brief,
		MaxResponseBytes: opts.MaxResponseBytes,
		MaxBytes:         opts.MaxBytes,
		Limit:            opts.Limit,
	})
}

func missingCases(before, after []string) []string {
	counts := make(map[string]int, len(after))
	for _, name := range after {
		counts[name]++
	}
	var missing []string
	for _, name := range before {
		if counts[name] <= 0 {
			missing = append(missing, name)
		}
		counts[name]--
	}
	return missing
}

func activeProofs(repo string) ([]*store.State, error) {
	states, err := store.ReceiptsOrdered(repo)
	if err != nil {
		return nil, err
	}
	return ActiveProofs(states), nil
}

// ActiveProofs keeps the ledger order of rules eligible for local replay.
func ActiveProofs(states []*store.State) []*store.State {
	var active []*store.State
	for _, item := range states {
		if item.Status == "verified" || item.Status == "shared" {
			active = append(active, item)
		}
	}
	return active
}

// ReplayProofs runs the active rules from one ledger read in normal replay mode.
func ReplayProofs(repo, ref string, active []*store.State) (map[string]gate.Replay, error) {
	receipts := make([]*jsjson.Object, len(active))
	for i, state := range active {
		receipts[i] = state.Receipt
	}
	return Replay(repo, ref, receipts, false)
}

func snapshot(active []*store.State) string {
	pairs := make([]any, len(active))
	for i, item := range active {
		pairs[i] = []any{item.Receipt.Get("id"), item.Receipt.Get("hash")}
	}
	return jsjson.CanonicalJSON(pairs)
}

func zeroCounts() *jsjson.Object {
	return jsjson.New(
		"expected", float64(0),
		"attempted", float64(0),
		"failedAssertions", float64(0),
		"errors", float64(0),
		"skipped", float64(0),
	)
}

func strictReview(repo, base, head string) (*jsjson.Object, error) {
	start := time.Now()
	active, err := activeProofs(repo)
	if err != nil {
		return nil, err
	}
	baseSha, err := run.ResolveCommit(repo, base)
	if err != nil {
		return nil, err
	}
	headSha, err := run.ResolveCommit(repo, head)
	if err != nil {
		return nil, err
	}
	list := make([]*jsjson.Object, len(active))
	for i, item := range active {
		list[i] = item.Receipt
	}
	before, err := replayAt(repo, baseSha, list, true)
	if err != nil {
		return nil, err
	}
	var eligible []*jsjson.Object
	for _, receipt := range list {
		if before[receipt.String("id")].Outcome == "pass" {
			eligible = append(eligible, receipt)
		}
	}
	after, err := replayAt(repo, headSha, eligible, true)
	if err != nil {
		return nil, err
	}
	totals := jsjson.New(
		"active", float64(len(active)),
		"eligible", float64(len(eligible)),
		"base", zeroCounts(),
		"head", zeroCounts(),
	)
	findings := []any{}
	notTrueAtBase := []any{}
	couldNotCheck := []any{}
	coverageReduced := []any{}
	incomplete := []any{}
	for _, item := range active {
		receipt := item.Receipt
		id := receipt.String("id")
		ruleKey := receipt.Get("ruleKey")
		confirmedBy := any(jsjson.Undefined)
		if item.ConfirmedBy != "" {
			confirmedBy = item.ConfirmedBy
		}
		prior := before[id]
		for _, side := range []string{"base", "head"} {
			var runRes gate.Replay
			ok := true
			if side == "base" {
				runRes = prior
			} else {
				runRes, ok = after[id]
			}
			if !ok {
				continue
			}
			count := totals.Get(side).(*jsjson.Object)
			count.Set("expected", count.Get("expected").(float64)+float64(store.ProofRuns(truthy(receipt.Get("flaky")))))
			if len(runRes.Attempts) == 0 {
				count.Set("errors", count.Get("errors").(float64)+1)
				couldNotCheck = append(couldNotCheck, jsjson.New("id", id, "side", side, "why", runRes.Detail))
				continue
			}
			for _, attempt := range runRes.Attempts {
				seed := attempt.Seed
				count.Set("attempted", count.Get("attempted").(float64)+1)
				count.Set("skipped", count.Get("skipped").(float64)+attempt.Skipped)
				fa := 0
				if attempt.FailedAssertions != nil {
					fa = *attempt.FailedAssertions
				}
				count.Set("failedAssertions", count.Get("failedAssertions").(float64)+float64(fa))
				if attempt.Outcome == "error" || attempt.Skipped > 0 {
					if attempt.Outcome == "error" {
						count.Set("errors", count.Get("errors").(float64)+1)
					}
					why := "Proof test error"
					if attempt.Skipped > 0 {
						why = "Proof test skipped cases"
					}
					couldNotCheck = append(couldNotCheck, jsjson.New("id", id, "side", side, "seed", seed, "why", why))
				}
				if fa > 0 {
					if side == "base" {
						notTrueAtBase = append(notTrueAtBase, jsjson.New("id", id, "seed", seed, "why", "Assertion failed"))
					} else {
						findings = append(findings, jsjson.New("id", id, "seed", seed, "confirmedBy", confirmedBy, "problem", "Assertion failed"))
					}
				}
				if side == "head" && attempt.Outcome == "pass" && attempt.Skipped == 0 {
					idx := int(jsNumber(seed)) - 1
					if idx >= 0 && idx < len(prior.Attempts) {
						missing := missingCases(prior.Attempts[idx].Passed, attempt.Passed)
						if len(missing) > 0 {
							coverageReduced = append(coverageReduced, jsjson.New("id", id, "ruleKey", ruleKey, "seed", seed, "missing", missing))
						}
					}
				}
			}
		}
	}
	if len(eligible) == 0 {
		incomplete = append(incomplete, "No eligible base proofs")
	}
	for _, check := range []struct{ ref, expected, side string }{
		{base, baseSha, "Base"},
		{head, headSha, "Head"},
	} {
		got, err := run.ResolveCommit(repo, check.ref)
		if err != nil || got != check.expected {
			incomplete = append(incomplete, check.side+" ref changed or became unavailable")
		}
	}
	nowActive, err := activeProofs(repo)
	if err != nil {
		incomplete = append(incomplete, "Ledger unavailable")
	} else {
		if snapshot(active) != snapshot(nowActive) {
			incomplete = append(incomplete, "Active proofs changed")
		}
		ledgerRes, err := store.Audit(repo, nil)
		if err != nil {
			incomplete = append(incomplete, "Ledger unavailable")
		} else if !ledgerRes.OK || ledgerRes.DroppedTail {
			incomplete = append(incomplete, "Ledger audit incomplete")
		}
	}
	inconclusive := len(incomplete) > 0 || len(notTrueAtBase) > 0 || len(couldNotCheck) > 0 || len(coverageReduced) > 0
	elapsedMs := math.Round(float64(time.Since(start).Nanoseconds()) / 1e6)
	return jsjson.New(
		"base", baseSha,
		"head", headSha,
		"elapsedMs", elapsedMs,
		"checked", float64(len(after)),
		"totals", totals,
		"incomplete", incomplete,
		"findings", findings,
		"coverageReduced", coverageReduced,
		"notTrueAtBase", notTrueAtBase,
		"couldNotCheck", couldNotCheck,
		"inconclusive", inconclusive,
	), nil
}

func Review(repo, base, head string, strict bool) (*jsjson.Object, error) {
	if strict {
		return strictReview(repo, base, head)
	}
	start := time.Now()
	baseSHA, err := run.ResolveCommit(repo, base)
	if err != nil {
		return nil, err
	}
	headSHA, err := run.ResolveCommit(repo, head)
	if err != nil {
		return nil, err
	}
	active, err := activeProofs(repo)
	if err != nil {
		return nil, err
	}
	list := make([]*jsjson.Object, len(active))
	for i, item := range active {
		list[i] = item.Receipt
	}
	before, err := replayAt(repo, baseSHA, list, false)
	if err != nil {
		return nil, err
	}
	var eligible []*jsjson.Object
	for _, receipt := range list {
		if before[receipt.String("id")].Outcome == "pass" {
			eligible = append(eligible, receipt)
		}
	}
	after, err := replayAt(repo, headSHA, eligible, false)
	if err != nil {
		return nil, err
	}
	findings := []any{}
	coverageReduced := []any{}
	notTrueAtBase := []any{}
	couldNotCheck := []any{}
	uncheckedHead := 0
	for _, item := range active {
		receipt := item.Receipt
		id := receipt.String("id")
		prior := before[id]
		runRes, hasRun := after[id]
		confirmedBy := any(jsjson.Undefined)
		if item.ConfirmedBy != "" {
			confirmedBy = item.ConfirmedBy
		}
		if prior.Outcome == "fail" {
			o := describeObj(receipt)
			o.Set("why", prior.Detail)
			notTrueAtBase = append(notTrueAtBase, o)
		} else if linked := hasRun && runRes.Detail == run.ErrTrackedSymlink.Error(); prior.Outcome == "error" || linked {
			detail := prior.Detail
			if linked {
				detail = runRes.Detail
				uncheckedHead++
			}
			o := describeObj(receipt)
			o.Set("why", detail)
			couldNotCheck = append(couldNotCheck, o)
		} else if hasRun && runRes.Outcome != "pass" {
			o := describeObj(receipt)
			o.Set("sharedInMeko", item.ConfirmedBy == "meko")
			o.Set("confirmedBy", confirmedBy)
			o.Set("problem", runRes.Detail)
			findings = append(findings, o)
		} else if hasRun && runRes.CasesBySeed != nil {
			var missing []string
			for i, names := range prior.CasesBySeed {
				if i < len(runRes.CasesBySeed) {
					missing = append(missing, missingCases(names, runRes.CasesBySeed[i])...)
				}
			}
			if len(missing) > 0 {
				coverageReduced = append(coverageReduced, jsjson.New(
					"id", receipt.Get("id"),
					"ruleKey", receipt.Get("ruleKey"),
					"missing", missing,
				))
			}
		}
	}
	inconclusive := len(after) == uncheckedHead && len(couldNotCheck) > 0
	elapsedMs := math.Round(float64(time.Since(start).Nanoseconds()) / 1e6)
	return jsjson.New(
		"base", base,
		"head", head,
		"elapsedMs", elapsedMs,
		"checked", float64(len(after)),
		"findings", findings,
		"coverageReduced", coverageReduced,
		"notTrueAtBase", notTrueAtBase,
		"couldNotCheck", couldNotCheck,
		"inconclusive", inconclusive,
	), nil
}

func Revoke(repo, id, reason string) (*jsjson.Object, error) {
	found, err := ReceiptDetails(repo, id)
	if err != nil {
		return nil, err
	}
	if found.Status != "revoked" {
		event := jsjson.New(
			"type", "revoked",
			"receiptId", id,
			"reason", reason,
			"at", time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
		)
		var checkErr error
		if _, err := store.Record(repo, event, func() bool {
			current, err := ReceiptDetails(repo, id)
			if err != nil {
				checkErr = err
				return false
			}
			return current.Status != "revoked"
		}); err != nil {
			return nil, err
		}
		if checkErr != nil {
			return nil, checkErr
		}
	}
	wasShared := found.Status == "shared" || found.Status == "superseded"
	note := "Recorded"
	if wasShared {
		note = "Recall no longer returns it. Check for a copy under Collective Memory in the Meko portal and delete it"
	}
	return jsjson.New("id", id, "status", "revoked", "note", note), nil
}
