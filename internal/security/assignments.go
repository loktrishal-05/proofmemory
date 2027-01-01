package security

import (
	"regexp"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

const assignment = `(?:--([\w-]{1,96})[ \t]+|["']?([\w-]{1,96})["']?[ \t]*[:=][ \t]*)`

var (
	firstPrefix = regexp.MustCompile(`(?:^|[^\w.-])` + assignment)
	nextPrefix  = regexp.MustCompile(`[^\w.-]` + assignment)
	nested      = regexp.MustCompile(`^[\w-]{1,96}[:=][^=` + whitespace + `]`)
	nestedLabel = regexp.MustCompile(`^[ \t]*[\w-]{1,96}[ \t]*:`)
	field       = regexp.MustCompile(`^(?:"((?:\\[^\r\n]|[^"\\\r\n])*\\?)"|'((?:\\[^\r\n]|[^'\\\r\n])*\\?)'|([^"',{}` + whitespace + `]+))`)
	typeEnd     = regexp.MustCompile(`\btype$`)
	schemaWord  = regexp.MustCompile(`^(?:string|Token|plain|omit|include|same-origin)$`)
	route       = regexp.MustCompile(`^/[A-Za-z_./-]*$`)
	expression  = regexp.MustCompile(`^(?:[=>]|\(\)|process\.env\.|undefined\))`)
	annotation  = regexp.MustCompile("^(?:(?:string|Token|plain|omit)\\b|\x60)")
	source      = regexp.MustCompile("^(?:typeof|\x60|/|[\\w.]+\\()")
)

func sourceExpression(before, prefix, value, after string, flag, quoted bool) bool {
	if flag || strings.Contains(prefix, `"`) {
		return false
	}
	if typeEnd.MatchString(before) {
		return true
	}
	// A quoted value is a literal, never code, unless it is a schema word or a route.
	if quoted {
		return schemaWord.MatchString(value) || route.MatchString(value)
	}
	if expression.MatchString(value) {
		return true
	}
	if strings.HasSuffix(prefix, ": ") && annotation.MatchString(value) {
		return true
	}
	return strings.HasSuffix(prefix, " = ") && (source.MatchString(value) || strings.HasSuffix(value, ";") || strings.HasSuffix(value, ")") || strings.HasPrefix(after, " ?"))
}

func (c cleaner) assignments(text string) string {
	// RE2 treats the three WTF-8 bytes of an unpaired surrogate as
	// three invalid characters. Give it one stand-in at the same offsets.
	search := assignmentText(text)
	var b strings.Builder
	offset := 0
	for cursor := 0; cursor < len(text); {
		prefix := nextPrefix
		prev, _ := utf8.DecodeLastRuneInString(search[:cursor])
		if cursor == 0 || strings.ContainsRune("\r\n\u2028\u2029", prev) {
			prefix = firstPrefix
		}
		rest := text[cursor:]
		m := prefix.FindStringSubmatchIndex(search[cursor:])
		if m == nil {
			break
		}
		flag := m[2] >= 0
		keyIndex := 4
		if flag {
			keyIndex = 2
		}
		key := rest[m[keyIndex]:m[keyIndex+1]]
		start := cursor + m[0]
		cursor += m[1]
		// Rewind to the separator so the inner assignment can match its
		// boundary. Only test the next character, do not consume it.
		if !sensitive.MatchString(lower(key)) && nested.MatchString(text[cursor:]) {
			cursor--
			continue
		}
		found := field.FindStringSubmatchIndex(search[cursor:])
		if found == nil {
			continue
		}
		valueStart, end := cursor, cursor+found[1]
		quoted := found[6] < 0
		if quoted {
			valueStart++
			end--
		}
		value := text[valueStart:end]
		after := text[cursor+len(value):]
		cursor += found[1]
		before := text[:start]
		if r, _ := utf8.DecodeRuneInString(search[start:]); r > 0xffff {
			// JS matches the low surrogate as the prefix boundary. The
			// high surrogate before it prevents /\btype$/ from matching.
			before = ""
		}
		if sourceExpression(before, rest[m[0]:m[1]], value, after, flag, quoted) {
			continue
		}
		if kind := context(key, value); kind != "" {
			b.WriteString(text[offset:valueStart])
			b.WriteString(c.mask(kind))
			offset = end
		} else if quoted && (strings.Contains(value, "=") || nestedLabel.MatchString(value)) {
			// An ordinary name can hold text such as "failed: password=...".
			if inner := c.assignments(value); inner != value {
				b.WriteString(text[offset:valueStart])
				b.WriteString(inner)
				offset = end
			}
		}
	}
	b.WriteString(text[offset:])
	return b.String()
}

func assignmentText(text string) string {
	if utf8.ValidString(text) {
		return text
	}
	var b strings.Builder
	b.Grow(len(text))
	for len(text) > 0 {
		r, n := jsjson.DecodeRune(text)
		if utf16.IsSurrogate(r) {
			b.WriteRune(utf8.RuneError)
		} else {
			b.WriteString(text[:n])
		}
		text = text[n:]
	}
	return b.String()
}
