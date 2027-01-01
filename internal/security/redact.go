// Port of src/vendor/security/{redact,entropy}.ts from FlakeLedger.
// Copyright 2026 Loktrishal k. Apache-2.0.
package security

import (
	"encoding/base64"
	"errors"
	"math"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

type Options struct {
	Env           []string // KEY=value entries, nil means the process environment.
	Secrets       []string // A non-nil slice overrides Env.
	ProvidersOnly bool
	Legacy        bool
	KeepHomePaths bool
}

var ErrMalformedURI = errors.New("URI malformed")

func Entropy(s string) float64 {
	counts := map[rune]int{}
	var order []rune
	length := float64(jsjson.Length(s))
	for len(s) > 0 {
		r, n := jsjson.DecodeRune(s)
		if counts[r] == 0 {
			order = append(order, r)
		}
		counts[r]++
		s = s[n:]
	}
	bits := 0.0
	for _, r := range order {
		p := float64(counts[r]) / length
		bits -= p * math.Log2(p)
	}
	return bits
}

// ECMAScript \s includes BOM and excludes NEXT LINE.
const whitespace = `\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}`

var (
	sensitive      = regexp.MustCompile(`(?:^|[_-])(?:password|passwd|secret|api[_-]?key|token|authorization|auth|credentials?|cookie|(?:database|mongodb|redis|postgres|mysql)_(?:url|uri)|aws_secret_access_key)$`)
	passKey        = regexp.MustCompile(`(?:^|_)(?:pass|key)$`)
	marker         = regexp.MustCompile(`\[REDACTED(?::[\w-]+)?\]`)
	bearerVariable = regexp.MustCompile(`^Bearer \$\{[A-Za-z_]\w*\}$`)
	exempt         = regexp.MustCompile(`^branch$|^(?:runtimerun|runtimetrace|checkpoint|subagentsession|session|trace|span|run|step|message|task|call|effect|receipt)?id$|sha|commit|integrity|hash|digest|checksum`)
	encoded        = regexp.MustCompile(`^[\w+/=-]+$`)
	// Consume the required lookahead as part of the same greedy token.
	provider  = regexp.MustCompile(`(?:gh[pousr]_|github_pat_|glpat-|AKIA|squ_|sqp_|AIza|xox[a-z]-|[sr]k_live_|gsk_|npm_)[\w-]+|hf_[\w-]{16,}|ASIA[a-zA-Z0-9]{12}[\w-]*|\bsk-[\w-]{16,}|\beyJ[\w-]+\.[\w-]+\.[\w-]+`)
	header    = regexp.MustCompile(`(?:^|[\r\n\x{2028}\x{2029}])(?:set-cookie|cookie|authorization):[^\r\n]+`)
	pem       = regexp.MustCompile(`-----BEGIN [A-Z ]{0,32}PRIVATE KEY-----(?s:.*?)(?:-----END [A-Z ]{0,32}PRIVATE KEY-----|$)`)
	auth      = regexp.MustCompile(`\b(?:bearer|basic)[ \t]+[\w.+/=-]+`)
	basic     = regexp.MustCompile(`^basic [a-zA-Z]+$`)
	urlUser   = regexp.MustCompile(`://[^/:@` + whitespace + `]+:[^/@` + whitespace + `]*@`)
	homePath  = regexp.MustCompile(`[a-z]:[\\/]+users[\\/]+[^\\/\r\n"']+|/(?:home|users)/[^\\/\r\n"']+`)
	localHome = homePattern(userHome())
)

// JS /i without /u does not fold long s or Kelvin sign into ASCII.
func lower(s string) string {
	var buf []byte
	for i := 0; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			if buf == nil {
				buf = []byte(s)
			}
			buf[i] = s[i] + 32
		}
	}
	if buf == nil {
		return s
	}
	return string(buf)
}

func userHome() string {
	home, err := os.UserHomeDir()
	if err == nil {
		return home
	}
	// On Unix, libuv falls back to the current user's passwd record.
	// Use the local file so the Go port never links a system resolver.
	uid := os.Getuid()
	if uid < 0 {
		drive, path := os.Getenv("HOMEDRIVE"), os.Getenv("HOMEPATH")
		if drive != "" && path != "" {
			return drive + path
		}
		return ""
	}
	passwd, err := os.ReadFile("/etc/passwd")
	if err != nil {
		return ""
	}
	id := strconv.Itoa(uid)
	for line := range strings.SplitSeq(string(passwd), "\n") {
		fields := strings.Split(line, ":")
		if len(fields) == 7 && fields[2] == id {
			return fields[5]
		}
	}
	return ""
}

func homePattern(home string) *regexp.Regexp {
	// A home of "/" or a bare drive would redact every path separator.
	home = strings.TrimRight(strings.ReplaceAll(home, `\`, "/"), "/")
	if home == "" || strings.HasSuffix(home, ":") {
		return nil
	}
	parts := strings.Split(home, "/")
	for i, part := range parts {
		var b strings.Builder
		for _, r := range part {
			b.WriteString(homeLetter(r))
		}
		parts[i] = b.String()
	}
	return regexp.MustCompile(strings.Join(parts, `[/\\]+`))
}

func homeLetter(r rune) string {
	// Non-Unicode JS regexes case-fold each UTF-16 unit through uppercase.
	// Go's simple folds include other equivalences, so test each member.
	upper := jsUpper(r)
	letters := []string{regexp.QuoteMeta(string(r))}
	for other := unicode.SimpleFold(r); other != r; other = unicode.SimpleFold(other) {
		if jsUpper(other) == upper {
			letters = append(letters, regexp.QuoteMeta(string(other)))
		}
	}
	if len(letters) == 1 {
		return letters[0]
	}
	return "(?:" + strings.Join(letters, "|") + ")"
}

func jsUpper(r rune) rune {
	// These Greek lowercase letters expand to multiple UTF-16 units.
	if r > 0xffff || r >= 0x1f80 && r <= 0x1faf || r == 0x1fb3 || r == 0x1fc3 || r == 0x1ff3 {
		return r
	}
	upper := unicode.ToUpper(r)
	if r >= 128 && upper < 128 {
		return r
	}
	return upper
}

func EnvironmentSecrets(env []string) []string {
	ambient := env == nil
	if ambient {
		env = os.Environ()
	}
	var out []string
	for _, item := range env {
		key, value, _ := strings.Cut(item, "=")
		key = lower(key)
		if value != "" && (sensitive.MatchString(key) || passKey.MatchString(key) || (strings.HasSuffix(key, "_url") && strings.Contains(value, "@"))) {
			if ambient {
				value = jsjson.DecodeBytes([]byte(value))
			}
			out = append(out, value)
		}
	}
	return out
}

func uriComponent(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-_.!~*'()", c) >= 0 {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&15])
		}
	}
	return b.String()
}

func variants(secrets []string) ([]string, error) {
	var all []string
	for _, s := range secrets {
		if s == "" {
			continue
		}
		if !utf8.ValidString(s) {
			return nil, ErrMalformedURI
		}
		quoted := jsjson.Stringify(s, 0)
		all = append(all, s, uriComponent(s), base64.StdEncoding.EncodeToString([]byte(s)), base64.RawURLEncoding.EncodeToString([]byte(s)), quoted[1:len(quoted)-1])
	}
	slices.SortStableFunc(all, func(a, b string) int { return jsjson.Length(b) - jsjson.Length(a) })
	return all, nil
}

func context(key, value string) string {
	if value == "" || marker.FindString(value) == value {
		return ""
	}
	key = lower(key)
	if key == "authorization" && bearerVariable.MatchString(value) {
		return ""
	}
	if sensitive.MatchString(key) {
		return "credential"
	}
	if key != "" && len(value) >= 24 && !exempt.MatchString(key) && encoded.MatchString(value) && Entropy(value) >= 4.2 {
		return "entropy"
	}
	return ""
}

type cleaner struct {
	Options
	variants []string
}

func (c cleaner) mask(kind string) string {
	if c.Legacy {
		return "[REDACTED]"
	}
	return "[REDACTED:" + kind + "]"
}

func replaceSecret(text, secret, mask string) string {
	if !strings.Contains(text, secret) {
		return text
	}
	var b strings.Builder
	offset := 0
	for _, m := range marker.FindAllStringIndex(text, -1) {
		b.WriteString(strings.ReplaceAll(text[offset:m[0]], secret, mask))
		b.WriteString(text[m[0]:m[1]])
		offset = m[1]
	}
	b.WriteString(strings.ReplaceAll(text[offset:], secret, mask))
	return b.String()
}

// Search the ASCII-folded string but preserve original spelling and offsets.
func replaceFold(text string, re *regexp.Regexp, replace func(string) string) string {
	folded := lower(text)
	var b strings.Builder
	offset := 0
	for _, m := range re.FindAllStringIndex(folded, -1) {
		b.WriteString(text[offset:m[0]])
		b.WriteString(replace(text[m[0]:m[1]]))
		offset = m[1]
	}
	b.WriteString(text[offset:])
	return b.String()
}

func replaceHomePaths(text, replacement string) string {
	folded := lower(text)
	var b strings.Builder
	offset := 0
	for cursor := 0; cursor < len(text); {
		match := homePath.FindStringIndex(folded[cursor:])
		if match == nil {
			break
		}
		start, end := cursor+match[0], cursor+match[1]
		// A failed lookbehind consumes nothing. Search from the next
		// character, which may start a Windows path inside the match.
		if text[start] == '/' && start > 0 && text[start-1] == '.' {
			cursor = start + 1
			continue
		}
		b.WriteString(text[offset:start])
		b.WriteString(replacement)
		offset = end
		cursor = end
	}
	b.WriteString(text[offset:])
	return b.String()
}

func (c cleaner) clean(text string) string {
	for _, secret := range c.variants {
		text = replaceSecret(text, secret, c.mask("env"))
	}
	text = provider.ReplaceAllLiteralString(text, c.mask("token"))
	if c.ProvidersOnly {
		return text
	}
	text = replaceFold(text, header, func(line string) string {
		return line[:strings.IndexByte(line, ':')+1] + " " + c.mask("credential")
	})
	text = pem.ReplaceAllLiteralString(text, c.mask("pem"))
	text = replaceFold(text, auth, func(all string) string {
		if basic.MatchString(all) {
			return all
		}
		return all[:strings.IndexAny(all, " \t")] + " " + c.mask("auth")
	})
	text = urlUser.ReplaceAllLiteralString(text, "://"+c.mask("url")+"@")
	if !c.KeepHomePaths {
		path := c.mask("home")
		if c.Legacy {
			path = "~"
		}
		if localHome != nil {
			text = localHome.ReplaceAllLiteralString(text, path)
		}
		text = replaceHomePaths(text, path)
	}
	return c.assignments(text)
}

func (c cleaner) visit(item any, key string) any {
	item = jsjson.ValueOf(item)
	if s, ok := item.(string); ok {
		if !c.ProvidersOnly {
			if kind := context(key, s); kind != "" {
				return c.mask(kind)
			}
		}
		return c.clean(s)
	}
	if !c.ProvidersOnly && item != nil && sensitive.MatchString(lower(key)) {
		return c.mask("credential")
	}
	switch v := item.(type) {
	case []any:
		out := make([]any, len(v))
		for i, val := range v {
			out[i] = c.visit(val, "")
		}
		return out
	case *jsjson.Object:
		out := jsjson.New()
		for _, k := range v.Keys(false) {
			out.Set(c.clean(k), c.visit(v.Get(k), k))
		}
		return out
	}
	return item
}

// Redact visits a parsed JSON value, preserving the order of cleaned keys.
func Redact(value any, opts Options) (any, error) {
	c := cleaner{Options: opts}
	if !opts.ProvidersOnly {
		secrets := opts.Secrets
		if secrets == nil {
			secrets = EnvironmentSecrets(opts.Env)
		}
		var err error
		c.variants, err = variants(secrets)
		if err != nil {
			return nil, err
		}
	}
	return c.visit(value, ""), nil
}
