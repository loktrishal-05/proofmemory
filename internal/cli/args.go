package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/safepath"
	"github.com/loktrishal-05/proofmemory/internal/security"
)

type parseError struct {
	message string
}

func (e *parseError) Error() string { return e.message }

type optionKind int

const (
	optString optionKind = iota + 1
	optBool
)

// A repository's .env may set Meko settings and secret-named values, which are then
// redacted. Nothing else, so it cannot steer Git, Node, proxies or certificates.
func allowedEnv(key, value string) bool {
	if strings.HasPrefix(key, "MEKO_") {
		return true
	}
	upper := strings.ToUpper(key)
	if strings.HasPrefix(upper, "GIT_") || strings.HasPrefix(upper, "NODE_") || upper == "PROOFMEMORY_PUB" {
		return false
	}
	return len(security.EnvironmentSecrets([]string{key + "=" + value})) > 0
}

var cliOptions = map[string]optionKind{
	"key":                optString,
	"pub":                optString,
	"signatures":         optBool,
	"file":               optString,
	"out":                optString,
	"repo":               optString,
	"patch":              optString,
	"query":              optString,
	"meko-answer":        optString,
	"path":               optString,
	"max-bytes":          optString,
	"brief":              optBool,
	"replace":            optBool,
	"agent":              optString,
	"goal":               optString,
	"explain":            optBool,
	"max-response-bytes": optString,
	"since":              optString,
	"ref":                optString,
	"rules":              optBool,
	"base":               optString,
	"head":               optString,
	"results":            optString,
	"resolve":            optString,
	"staged":             optBool,
	"strict":             optBool,
	"reason":             optString,
	"memory-id":          optString,
	"confirm":            optBool,
	"help":               optBool,
}

type optionToken struct {
	name     string
	value    string
	hasValue bool
}

type parsedArgs struct {
	key              string
	pub              string
	signatures       bool
	file             string
	out              string
	repos            []string
	patches          []string
	query            string
	hasQuery         bool
	mekoAnswer       string
	hasMekoAnswer    bool
	paths            []string
	maxBytes         string
	hasMaxBytes      bool
	brief            bool
	replace          bool
	agent            string
	hasAgent         bool
	goalID           string
	explain          bool
	maxResponseBytes string
	hasMaxRespBytes  bool
	since            *string
	ref              string
	hasRef           bool
	rules            bool
	base             string
	hasBase          bool
	heads            []string
	results          string
	resolves         []string
	staged           bool
	strict           bool
	reason           string
	memoryID         string
	hasMemoryID      bool
	confirm          bool
	help             bool
	positionals      []string
	tokens           []optionToken
}

func (p *parsedArgs) setString(name, value string) {
	switch name {
	case "key":
		p.key = value
	case "pub":
		p.pub = value
	case "file":
		p.file = value
	case "out":
		p.out = value
	case "repo":
		p.repos = append(p.repos, value)
	case "patch":
		p.patches = append(p.patches, value)
	case "query":
		p.query = value
		p.hasQuery = true
	case "meko-answer":
		p.mekoAnswer = value
		p.hasMekoAnswer = true
	case "path":
		p.paths = append(p.paths, value)
	case "max-bytes":
		p.maxBytes = value
		p.hasMaxBytes = true
	case "agent":
		p.agent = value
		p.hasAgent = true
	case "goal":
		p.goalID = value
	case "max-response-bytes":
		p.maxResponseBytes = value
		p.hasMaxRespBytes = true
	case "since":
		p.since = &value
	case "ref":
		p.ref = value
		p.hasRef = true
	case "base":
		p.base = value
		p.hasBase = true
	case "head":
		p.heads = append(p.heads, value)
	case "results":
		p.results = value
	case "resolve":
		p.resolves = append(p.resolves, value)
	case "reason":
		p.reason = value
	case "memory-id":
		p.memoryID = value
		p.hasMemoryID = true
	}
}

func (p *parsedArgs) setBool(name string) {
	switch name {
	case "signatures":
		p.signatures = true
	case "brief":
		p.brief = true
	case "replace":
		p.replace = true
	case "explain":
		p.explain = true
	case "rules":
		p.rules = true
	case "staged":
		p.staged = true
	case "strict":
		p.strict = true
	case "confirm":
		p.confirm = true
	case "help":
		p.help = true
	}
}

// parseArgs replicates Node.js util.parseArgs({ allowPositionals: true, tokens: true, options }).
func parseArgs(args []string) (parsedArgs, error) {
	var parsed parsedArgs
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			parsed.positionals = append(parsed.positionals, args[i+1:]...)
			break
		}
		if arg == "-" || !strings.HasPrefix(arg, "-") {
			parsed.positionals = append(parsed.positionals, arg)
			continue
		}
		if !strings.HasPrefix(arg, "--") {
			r, _ := utf8.DecodeRuneInString(arg[1:])
			return parsed, &parseError{message: fmt.Sprintf("Unknown option '-%c'", r)}
		}
		name, inlineValue, hasInline := strings.Cut(arg[2:], "=")
		kind, known := cliOptions[name]
		if !known {
			if name == "yes" {
				return parsed, &parseError{message: "--yes is retired. Run without it to preview, then re-run with --confirm at an interactive terminal."}
			}
			return parsed, &parseError{message: fmt.Sprintf("Unknown option '--%s'. To specify a positional argument starting with a '-', place it at the end of the command after '--', as in '-- \"--%s\"'", name, name)}
		}
		if hasInline {
			if kind == optBool {
				return parsed, &parseError{message: fmt.Sprintf("Option '--%s' does not take an argument", name)}
			}
			parsed.setString(name, inlineValue)
			parsed.tokens = append(parsed.tokens, optionToken{name: name, value: inlineValue, hasValue: true})
			continue
		}
		if kind == optBool {
			parsed.setBool(name)
			parsed.tokens = append(parsed.tokens, optionToken{name: name})
			continue
		}
		if i+1 >= len(args) {
			return parsed, &parseError{message: fmt.Sprintf("Option '--%s <value>' argument missing", name)}
		}
		next := args[i+1]
		if (len(next) > 1 || name == "since") && strings.HasPrefix(next, "-") {
			return parsed, &parseError{message: fmt.Sprintf(
				"Option '--%s <value>' argument is ambiguous.\n"+
					"Did you forget to specify the option argument for '--%s'?\n"+
					"To specify an option argument starting with a dash use '--%s=-XYZ'.",
				name, name, name,
			)}
		}
		i++
		parsed.setString(name, next)
		parsed.tokens = append(parsed.tokens, optionToken{name: name, value: next, hasValue: true})
	}
	return parsed, nil
}

// readEnvFile approximates Node.js util.parseEnv for an optional .env file.
func readEnvFile(path string) (map[string]string, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) || (err == nil && info.IsDir()) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// Opening a pipe with no writer would block forever.
	if err == nil && info.Mode()&os.ModeNamedPipe != 0 {
		return nil, errors.New(".env must be a regular file")
	}
	f, err := safepath.Open(path, os.O_RDONLY)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > 1<<20 {
		return nil, errors.New(".env exceeds 1 MiB")
	}
	content := strings.TrimPrefix(jsjson.DecodeBytes(raw), "\ufeff")
	// Node strips physical carriage returns, including inside multiline values.
	// Double quotes expand backslash-n only. Redaction depends on the exact bytes.
	content = strings.ReplaceAll(content, "\r", "")
	values := make(map[string]string)
	pos := 0
	for pos < len(content) {
		// Skip leading whitespace and newlines.
		for pos < len(content) && (content[pos] == ' ' || content[pos] == '\t' || content[pos] == '\r' || content[pos] == '\n') {
			pos++
		}
		if pos >= len(content) {
			break
		}
		// Skip comment lines.
		if content[pos] == '#' {
			for pos < len(content) && content[pos] != '\n' {
				pos++
			}
			continue
		}
		// Optional "export " prefix.
		if strings.HasPrefix(content[pos:], "export") {
			rest := content[pos+len("export"):]
			if rest != "" && (rest[0] == ' ' || rest[0] == '\t') {
				pos += len("export")
				for pos < len(content) && (content[pos] == ' ' || content[pos] == '\t') {
					pos++
				}
			}
		}
		lineStart := pos
		eq := -1
		for pos < len(content) && content[pos] != '\n' && content[pos] != '\r' {
			if eq < 0 && content[pos] == '=' {
				eq = pos
			}
			pos++
		}
		if eq < 0 {
			continue
		}
		key := strings.TrimSpace(content[lineStart:eq])
		if key == "" {
			continue
		}
		valStart := eq + 1
		for valStart < pos && (content[valStart] == ' ' || content[valStart] == '\t') {
			valStart++
		}
		var value string
		if valStart < len(content) && (content[valStart] == '"' || content[valStart] == '\'' || content[valStart] == '`') {
			quote := content[valStart]
			cursor := valStart + 1
			var b strings.Builder
			closed := false
			for cursor < len(content) {
				ch := content[cursor]
				if ch == quote {
					cursor++
					closed = true
					break
				}
				if quote == '"' && ch == '\\' && cursor+1 < len(content) {
					next := content[cursor+1]
					if next == 'n' {
						b.WriteByte('\n')
						cursor += 2
						continue
					}
				}
				b.WriteByte(ch)
				cursor++
			}
			if closed {
				value = b.String()
				pos = cursor
				for pos < len(content) && content[pos] != '\n' {
					pos++
				}
			} else {
				value = strings.TrimRightFunc(content[valStart:pos], unicode.IsSpace)
			}
		} else {
			rawVal := content[valStart:pos]
			if hash := strings.IndexByte(rawVal, '#'); hash >= 0 {
				rawVal = rawVal[:hash]
			}
			value = strings.TrimRight(rawVal, " \t\r")
		}
		values[key] = value
	}
	return values, nil
}

func loadEnvFile(path string) error {
	values, err := readEnvFile(path)
	if err != nil {
		return err
	}
	// The last assignment in the file wins, but inherited variables take priority.
	for key, value := range values {
		if _, exists := os.LookupEnv(key); !exists && allowedEnv(key, value) {
			if err := os.Setenv(key, value); err != nil {
				return err
			}
		}
	}
	return nil
}

func repoEnvSecrets(repo string) ([]string, error) {
	values, err := readEnvFile(filepath.Join(repo, ".env"))
	if err != nil {
		return nil, err
	}
	env := make([]string, 0, len(values))
	for key, value := range values {
		env = append(env, key+"="+value)
	}
	return security.EnvironmentSecrets(env), nil
}
