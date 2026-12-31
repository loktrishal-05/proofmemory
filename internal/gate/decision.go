// Package gate submits and replays ProofMemory decisions.
package gate

import (
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/ledger"
	"github.com/loktrishal-05/proofmemory/internal/security"
)

const policy = 1
const MaxPatchLength = 200_000

type Decision struct {
	RuleKey string
	Claim   string
	Reason  string
	Paths   []string
	BaseSHA string
	Patch   string
	Agent   string
	Flaky   *bool
}

type InvalidInput struct{ Message string }
type Rejected struct{ Message string }
type Inconclusive struct{ Message string }

func (e *InvalidInput) Error() string { return e.Message }
func (e *Rejected) Error() string     { return e.Message }
func (e *Inconclusive) Error() string { return e.Message }

var (
	ruleKey       = regexp.MustCompile("^[a-z0-9]+(?:[.-][a-z0-9]+)*$")
	baseSHA       = regexp.MustCompile("^[0-9a-f]{40}$")
	testPath      = regexp.MustCompile("(?:^|/)[^/]+\\.(?:test|spec)\\.[cm]?[jt]s$")
	protectedPath = regexp.MustCompile("(?:^|/)(?:\\.[pP][rR][oO][oO][fF][mM][eE][mM][oO][rR][yY]|\\.[gG][iI][tT][^/]*|[nN][oO][dD][eE]_[mM][oO][dD][uU][lL][eE][sS])(?:/|$)")
)

const decisionSchemaJSON = `{
  "type": "object",
  "additionalProperties": false,
  "required": ["ruleKey", "claim", "reason", "paths", "baseSha", "patch", "agent"],
  "properties": {
    "ruleKey": {"type": "string", "description": "Stable name for the rule, such as api.error-envelope."},
    "claim": {"type": "string", "description": "The rule in one or two sentences."},
    "reason": {"type": "string", "description": "Why the team follows it."},
    "paths": {"type": "array", "items": {"type": "string"}, "description": "Files or folders the change may touch, besides tests."},
    "baseSha": {"type": "string", "description": "Commit the patch applies to."},
    "patch": {"type": "string", "description": "Output of git diff --binary with the change and a node:test test that fails without it."},
    "agent": {"type": "string", "description": "Who proposes it, such as claude_code or codex."},
    "flaky": {"type": "boolean", "description": "True if the test is about a flaky failure. Runs 20 seeds from FLAKE_SEED."}
  }
}`

func DecisionSchema() *jsjson.Object {
	schema, err := jsjson.Parse(decisionSchemaJSON)
	if err != nil {
		panic(err)
	}
	return schema.(*jsjson.Object)
}

func Digest(s string) string {
	return ledger.SHA256(jsjson.UTF8(s))
}

func RequireText(value any, name string, limit int) error {
	text, ok := value.(string)
	if !ok || jsjson.TrimSpace(text) == "" || strings.ContainsRune(text, 0) || jsjson.Length(text) > limit {
		return &InvalidInput{fmt.Sprintf("%s must be text of 1 to %d characters", name, limit)}
	}
	return nil
}

func NormalPath(name string) (string, error) {
	clean := path.Clean(name)
	if strings.ContainsAny(name, "\\:") || strings.HasPrefix(name, "/") {
		return "", &InvalidInput{"Unsafe path: " + name}
	}
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", &InvalidInput{"Unsafe path: " + name}
	}
	return clean, nil
}

func MatchesPath(paths []string, name string) bool {
	for _, allowed := range paths {
		if allowed == "." || name == allowed || strings.HasPrefix(name, allowed+"/") {
			return true
		}
	}
	return false
}

func ParseDecision(input any) (Decision, error) {
	value, ok := input.(*jsjson.Object)
	if !ok || value == nil {
		return Decision{}, &InvalidInput{"The decision must be a JSON object"}
	}
	properties := DecisionSchema().Get("properties").(*jsjson.Object)
	for _, key := range value.Keys(false) {
		if properties.Get(key) == jsjson.Undefined {
			return Decision{}, &InvalidInput{"Unknown field: " + key}
		}
	}
	fields := []struct {
		name  string
		limit int
	}{
		{"ruleKey", 80}, {"claim", 500}, {"reason", 1000}, {"agent", 80}, {"patch", MaxPatchLength},
	}
	for _, field := range fields {
		if err := RequireText(value.Get(field.name), field.name, field.limit); err != nil {
			return Decision{}, err
		}
	}
	decision := Decision{
		RuleKey: value.String("ruleKey"), Claim: value.String("claim"), Reason: value.String("reason"),
		BaseSHA: value.String("baseSha"), Patch: value.String("patch"), Agent: value.String("agent"),
	}
	if !ruleKey.MatchString(decision.RuleKey) {
		return Decision{}, &InvalidInput{"ruleKey must use lowercase letters, digits, dots and dashes"}
	}
	if !baseSHA.MatchString(decision.BaseSHA) {
		return Decision{}, &InvalidInput{"baseSha must be a full 40-character commit"}
	}
	if value.Get("flaky") != jsjson.Undefined {
		flaky, ok := value.Get("flaky").(bool)
		if !ok {
			return Decision{}, &InvalidInput{"flaky must be true or false"}
		}
		decision.Flaky = &flaky
	}
	paths, _ := value.Get("paths").([]any)
	if len(paths) == 0 || len(paths) > 50 {
		return Decision{}, &InvalidInput{"paths must list 1 to 50 files or folders"}
	}
	for _, entry := range paths {
		name, ok := entry.(string)
		if !ok || name == "" {
			return Decision{}, &InvalidInput{"paths must list 1 to 50 files or folders"}
		}
	}
	decision.Paths = make([]string, len(paths))
	for i, entry := range paths {
		clean, err := NormalPath(entry.(string))
		if err != nil {
			return Decision{}, err
		}
		decision.Paths[i] = clean
	}
	normalized := decision.fields()
	normalized.Set("agent", decision.Agent)
	normalized.Set("patch", decision.Patch)
	redacted, err := security.Redact(normalized, security.Options{Legacy: true})
	if err != nil {
		return Decision{}, err
	}
	if jsjson.CanonicalJSON(redacted) != jsjson.CanonicalJSON(normalized) {
		return Decision{}, &InvalidInput{"The decision seems to contain a secret or a home folder path. Remove it and try again"}
	}
	return decision, nil
}

func (d Decision) fields() *jsjson.Object {
	paths := make([]any, len(d.Paths))
	for i, path := range d.Paths {
		paths[i] = path
	}
	o := jsjson.New("ruleKey", d.RuleKey, "claim", d.Claim, "reason", d.Reason, "paths", paths, "baseSha", d.BaseSHA)
	if d.Flaky != nil {
		o.Set("flaky", *d.Flaky)
	}
	return o
}

func IsTest(name string) bool { return testPath.MatchString(name) }

func IsProtected(name string) bool { return protectedPath.MatchString(name) }
