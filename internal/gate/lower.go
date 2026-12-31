package gate

import (
	"strings"
	"unicode"

	"github.com/loktrishal-05/proofmemory/internal/jsjson"
)

// LowerPath follows JavaScript toLowerCase, including the two special
// mappings in Unicode's default (locale-independent) lowercase algorithm.
func LowerPath(path string) string {
	var out strings.Builder
	precededByCased := false
	for len(path) > 0 {
		r, n := jsjson.DecodeRune(path)
		rest := path[n:]
		switch {
		case r == 'İ':
			out.WriteString("i\u0307")
		case r == 'Σ' && precededByCased && !followedByCased(rest):
			out.WriteRune('ς')
		case unicode.ToLower(r) == r:
			out.WriteString(path[:n])
		default:
			out.WriteRune(unicode.ToLower(r))
		}
		if !caseIgnorable(r) {
			precededByCased = cased(r)
		}
		path = rest
	}
	return out.String()
}

func followedByCased(s string) bool {
	for _, r := range s {
		if !caseIgnorable(r) {
			return cased(r)
		}
	}
	return false
}

func cased(r rune) bool {
	return unicode.In(r, unicode.Lu, unicode.Ll, unicode.Lt, unicode.Other_Lowercase, unicode.Other_Uppercase)
}

func caseIgnorable(r rune) bool {
	// Case_Ignorable also includes Word_Break punctuation.
	return unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk) ||
		strings.ContainsRune("'.:··՟״‘’․‧︓﹒﹕＇．：", r)
}
