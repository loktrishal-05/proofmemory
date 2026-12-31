// Package jsjson implements the JSON value model used by ProofMemory.
// Objects retain insertion order. Strings use WTF-8 internally so escaped,
// unpaired UTF-16 surrogates survive parsing, sorting and serialization.
package jsjson

import (
	"cmp"
	"slices"
	"strconv"
)

type undefined struct{}

// Undefined is omitted in objects and becomes null in arrays.
var Undefined = undefined{}

type Object struct {
	keys   []string
	values map[string]any
}

// New takes alternating string keys and JSON values.
func New(pairs ...any) *Object {
	o := &Object{values: make(map[string]any)}
	for i := 0; i < len(pairs); i += 2 {
		o.Set(pairs[i].(string), pairs[i+1])
	}
	return o
}

func (o *Object) Set(key string, value any) {
	if _, ok := o.values[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.values[key] = value
}

func (o *Object) Get(key string) any {
	if o != nil {
		if v, ok := o.values[key]; ok {
			return v
		}
	}
	return Undefined
}

func (o *Object) String(key string) string {
	s, _ := o.Get(key).(string)
	return s
}

// JS enumerates array indices first, even after canonical sorting.
func index(key string) uint64 {
	const other = 1<<32 - 1
	if key == "" || len(key) > 10 || (len(key) > 1 && key[0] == '0') {
		return other
	}
	n, err := strconv.ParseUint(key, 10, 32)
	if err != nil {
		return other
	}
	return n
}

func (o *Object) Keys(canonical bool) []string {
	keys := slices.Clone(o.keys)
	slices.SortStableFunc(keys, func(a, b string) int {
		if d := cmp.Compare(index(a), index(b)); d != 0 || !canonical {
			return d
		}
		return compareUTF16(a, b)
	})
	return keys
}

func (o *Object) Without(key string) *Object {
	out := New()
	for _, k := range o.keys {
		if k != key {
			out.Set(k, o.Get(k))
		}
	}
	return out
}
