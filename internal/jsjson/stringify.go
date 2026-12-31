package jsjson

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Stringify accepts the values returned by Parse, Go numbers and slices,
// and string-keyed maps (use Object when insertion order matters).
// An empty result represents top-level undefined.
func Stringify(v any, space int) string {
	return stringify(v, false, space)
}

func CanonicalJSON(v any) string {
	return stringify(v, true, 0)
}

type writer struct {
	strings.Builder
	canonical bool
	gap       string
}

func stringify(v any, canonical bool, space int) string {
	if v == Undefined {
		return ""
	}
	w := writer{canonical: canonical, gap: strings.Repeat(" ", min(10, max(0, space)))}
	w.value(v, 0)
	return w.String()
}

func (w *writer) quote(s string) {
	w.WriteByte('"')
	for len(s) > 0 {
		r, n := DecodeRune(s)
		s = s[n:]
		switch r {
		case '"', '\\':
			w.WriteByte('\\')
			w.WriteRune(r)
		case '\b', '\f', '\n', '\r', '\t':
			w.WriteString("\\" + string("bfnrt"[strings.IndexRune("\b\f\n\r\t", r)]))
		default:
			if r < 32 || utf16.IsSurrogate(r) {
				fmt.Fprintf(w, "\\u%04x", r)
			} else {
				w.WriteRune(r)
			}
		}
	}
	w.WriteByte('"')
}

func (w *writer) number(f float64) {
	switch {
	case math.IsNaN(f) || math.IsInf(f, 0):
		w.WriteString("null")
	case f == 0:
		w.WriteByte('0')
	case math.Abs(f) < 1e-6 || math.Abs(f) >= 1e21:
		w.WriteString(strings.Replace(strconv.FormatFloat(f, 'e', -1, 64), "e-0", "e-", 1))
	default:
		w.WriteString(strconv.FormatFloat(f, 'f', -1, 64))
	}
}

func (w *writer) indent(depth int) {
	if w.gap != "" {
		w.WriteByte('\n')
		w.WriteString(strings.Repeat(w.gap, depth))
	}
}

// ValueOf exposes one level of a Go container to JSON visitors. Map
// iteration order must be stable when redaction makes two keys identical.
func ValueOf(v any) any {
	switch v.(type) {
	case []any, *Object, string:
		return v
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Map:
		keys := rv.MapKeys()
		slices.SortFunc(keys, func(a, b reflect.Value) int { return compareUTF16(a.String(), b.String()) })
		o := New()
		for _, k := range keys {
			o.Set(k.String(), rv.MapIndex(k).Interface())
		}
		return o
	case reflect.Array, reflect.Slice:
		items := make([]any, rv.Len())
		for i := range items {
			items[i] = rv.Index(i).Interface()
		}
		return items
	case reflect.String:
		return rv.String()
	}
	return v
}

func (w *writer) value(v any, depth int) {
	switch x := v.(type) {
	case nil, undefined:
		w.WriteString("null")
	case bool:
		w.WriteString(strconv.FormatBool(x))
	case string:
		w.quote(x)
	case float64:
		w.number(x)
	case int:
		w.number(float64(x))
	case *Object:
		if x == nil {
			w.WriteString("null")
			return
		}
		w.WriteByte('{')
		first := true
		for _, k := range x.Keys(w.canonical) {
			field := x.Get(k)
			if field == Undefined {
				continue
			}
			if !first {
				w.WriteByte(',')
			}
			first = false
			w.indent(depth + 1)
			w.quote(k)
			w.WriteByte(':')
			if w.gap != "" {
				w.WriteByte(' ')
			}
			w.value(field, depth+1)
		}
		if !first {
			w.indent(depth)
		}
		w.WriteByte('}')
	default:
		rv := reflect.ValueOf(v)
		switch rv.Kind() {
		case reflect.Array, reflect.Slice:
			w.WriteByte('[')
			for i := 0; i < rv.Len(); i++ {
				if i != 0 {
					w.WriteByte(',')
				}
				w.indent(depth + 1)
				w.value(rv.Index(i).Interface(), depth+1)
			}
			if rv.Len() > 0 {
				w.indent(depth)
			}
			w.WriteByte(']')
		case reflect.Map:
			w.value(ValueOf(v), depth)
		case reflect.Bool:
			w.WriteString(strconv.FormatBool(rv.Bool()))
		case reflect.String:
			w.quote(rv.String())
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			w.number(float64(rv.Int()))
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			w.number(float64(rv.Uint()))
		case reflect.Float32, reflect.Float64:
			w.number(rv.Float())
		default:
			panic(fmt.Sprintf("unsupported JSON value %T", v))
		}
	}
}
