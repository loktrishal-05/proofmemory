package jsjson

import (
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// DecodeRune also accepts the three-byte encoding of a surrogate.
func DecodeRune(s string) (rune, int) {
	if len(s) >= 3 && s[0] == 0xed && s[1]&0xe0 == 0xa0 && s[2]&0xc0 == 0x80 {
		return 0xd000 | rune(s[1]&63)<<6 | rune(s[2]&63), 3
	}
	return utf8.DecodeRuneInString(s)
}

func writeUnit(b *strings.Builder, r rune) {
	if utf16.IsSurrogate(r) {
		b.WriteByte(0xed)
		b.WriteByte(0x80 | byte((r>>6)&63))
		b.WriteByte(0x80 | byte(r&63))
		return
	}
	b.WriteRune(r)
}

func Length(s string) int {
	units := 0
	for len(s) > 0 {
		r, n := DecodeRune(s)
		units++
		if r > 0xffff {
			units++
		}
		s = s[n:]
	}
	return units
}

// TrimSpace follows JavaScript String.prototype.trim.
func TrimSpace(s string) string {
	return strings.TrimFunc(s, func(r rune) bool {
		return r == '\ufeff' || (unicode.IsSpace(r) && r != '\u0085')
	})
}

// UTF8 encodes a JavaScript string as Node does for files and hashes.
func UTF8(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	var out strings.Builder
	for len(s) > 0 {
		r, n := DecodeRune(s)
		out.WriteRune(r)
		s = s[n:]
	}
	return out.String()
}

// Compare compares strings in JavaScript's default UTF-16 sort order.
func Compare(a, b string) int {
	return compareUTF16(a, b)
}

func Prefix(s string, units int) string {
	for i := 0; i < len(s); {
		if units == 0 {
			return s[:i]
		}
		r, n := DecodeRune(s[i:])
		units--
		if r > 0xffff {
			if units == 0 {
				high, _ := utf16.EncodeRune(r)
				var b strings.Builder
				b.WriteString(s[:i])
				writeUnit(&b, high)
				return b.String()
			}
			units--
		}
		i += n
	}
	return s
}

func sortUnits(r rune, rest string) (rune, rune) {
	if r > 0xffff {
		return utf16.EncodeRune(r)
	}
	// A lone high surrogate can tie the first unit of a pair. Compare
	// the following unit against the low surrogate, unless the key ends.
	if r >= 0xd800 && r <= 0xdbff && rest != "" {
		next, _ := DecodeRune(rest)
		if next > 0xffff {
			next, _ = utf16.EncodeRune(next)
		}
		return r, next
	}
	return r, -1
}

func compareUTF16(a, b string) int {
	for len(a) > 0 && len(b) > 0 {
		x, n := DecodeRune(a)
		y, m := DecodeRune(b)
		if x != y {
			x, x2 := sortUnits(x, a[n:])
			y, y2 := sortUnits(y, b[m:])
			if x == y {
				return int(x2 - y2)
			}
			return int(x - y)
		}
		a = a[n:]
		b = b[m:]
	}
	return len(a) - len(b)
}

// DecodeBytes follows Buffer.toString('utf8'): an incomplete but otherwise
// valid prefix contributes one replacement character, not one per byte.
func DecodeBytes(data []byte) string {
	if utf8.Valid(data) {
		return string(data)
	}
	var b strings.Builder
	for len(data) > 0 {
		r, n := utf8.DecodeRune(data)
		b.WriteRune(r)
		if n == 1 && data[0] >= 0xc2 && data[0] <= 0xf4 {
			for n < len(data) && !utf8.FullRune(data[:n+1]) {
				n++
			}
		}
		data = data[n:]
	}
	return b.String()
}
