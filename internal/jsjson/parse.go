package jsjson

import (
	"errors"
	"io"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Parse distinguishes unexpected EOF from a syntax error before EOF.
// Only the former may be a torn write. Offsets into s are byte offsets.
func Parse(s string) (any, error) {
	p := parser{s: s}
	v, err := p.value(0)
	if err != nil {
		return nil, err
	}
	p.space()
	if p.s != "" {
		return nil, errSyntax
	}
	return v, nil
}

var errSyntax = errors.New("invalid JSON")

type parser struct {
	s string
}

func (p *parser) space() {
	p.s = strings.TrimLeft(p.s, " \r\n\t")
}

func (p *parser) invalid() error {
	if p.s == "" {
		return io.ErrUnexpectedEOF
	}
	return errSyntax
}

func (p *parser) take(c byte) bool {
	if len(p.s) == 0 || p.s[0] != c {
		return false
	}
	p.s = p.s[1:]
	return true
}

func (p *parser) value(depth int) (any, error) {
	p.space()
	if p.s == "" || depth > 10000 {
		return nil, p.invalid()
	}
	switch p.s[0] {
	case '{':
		p.s = p.s[1:]
		o := New()
		p.space()
		if p.take('}') {
			return o, nil
		}
		for {
			p.space()
			key, err := p.quoted()
			if err != nil {
				return nil, err
			}
			p.space()
			if !p.take(':') {
				return nil, p.invalid()
			}
			v, err := p.value(depth + 1)
			if err != nil {
				return nil, err
			}
			o.Set(key, v)
			p.space()
			if p.take('}') {
				return o, nil
			}
			if !p.take(',') {
				return nil, p.invalid()
			}
		}
	case '[':
		p.s = p.s[1:]
		a := []any{}
		p.space()
		if p.take(']') {
			return a, nil
		}
		for {
			v, err := p.value(depth + 1)
			if err != nil {
				return nil, err
			}
			a = append(a, v)
			p.space()
			if p.take(']') {
				return a, nil
			}
			if !p.take(',') {
				return nil, p.invalid()
			}
		}
	case '"':
		return p.quoted()
	case 't':
		return true, p.literal("true")
	case 'f':
		return false, p.literal("false")
	case 'n':
		return nil, p.literal("null")
	default:
		return p.number()
	}
}

func (p *parser) literal(s string) error {
	for i := range s {
		if !p.take(s[i]) {
			return p.invalid()
		}
	}
	return nil
}

func (p *parser) digits() bool {
	before := len(p.s)
	for len(p.s) > 0 && p.s[0] >= '0' && p.s[0] <= '9' {
		p.s = p.s[1:]
	}
	return before != len(p.s)
}

func (p *parser) number() (any, error) {
	start := p.s
	p.take('-')
	if !p.take('0') && !p.digits() {
		return nil, p.invalid()
	}
	if p.take('.') && !p.digits() {
		return nil, p.invalid()
	}
	if p.take('e') || p.take('E') {
		if !p.take('+') {
			p.take('-')
		}
		if !p.digits() {
			return nil, p.invalid()
		}
	}
	// JSON.parse accepts overflow as infinity.
	n, _ := strconv.ParseFloat(start[:len(start)-len(p.s)], 64)
	return n, nil
}

func (p *parser) hex() (rune, error) {
	var unit rune
	for range 4 {
		if p.s == "" {
			return 0, p.invalid()
		}
		d := strings.IndexByte("0123456789abcdefABCDEF", p.s[0])
		if d < 0 {
			return 0, errSyntax
		}
		if d >= 16 {
			d -= 6
		}
		unit = unit*16 + rune(d)
		p.s = p.s[1:]
	}
	return unit, nil
}

func (p *parser) quoted() (string, error) {
	if !p.take('"') {
		return "", p.invalid()
	}
	var b strings.Builder
	for len(p.s) > 0 {
		if p.take('"') {
			return b.String(), nil
		}
		if p.s[0] < 32 {
			return "", errSyntax
		}
		if !p.take('\\') {
			b.WriteByte(p.s[0])
			p.s = p.s[1:]
			continue
		}
		if p.take('u') {
			r, err := p.hex()
			if err != nil {
				return "", err
			}
			if r >= 0xd800 && r <= 0xdbff && strings.HasPrefix(p.s, "\\u") {
				next := parser{s: p.s[2:]}
				low, err := next.hex()
				if err == nil && low >= 0xdc00 && low <= 0xdfff {
					r = utf16.DecodeRune(r, low)
					p.s = next.s
				}
			}
			writeUnit(&b, r)
			continue
		}
		if p.s == "" {
			return "", p.invalid()
		}
		i := strings.IndexByte("\"\\/bfnrt", p.s[0])
		if i < 0 {
			return "", errSyntax
		}
		b.WriteByte("\"\\/\b\f\n\r\t"[i])
		p.s = p.s[1:]
	}
	return "", p.invalid()
}
