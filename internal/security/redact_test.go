package security

import "testing"

func TestHomePatternUsesJavaScriptCaseFolding(t *testing.T) {
	pattern := homePattern(`C:\test\KΣs.𐐀ßᾀ`)
	for _, path := range []string{`c:/TEST/kσS.𐐀ßᾀ`, `C:\\test//Kςs.𐐀ßᾀ`} {
		if got := pattern.FindString(path); got != path {
			t.Errorf("home pattern matched %q in %q", got, path)
		}
	}
	for _, path := range []string{`C:/test/KΣs.𐐀ßᾀ`, `C:/test/KΣſ.𐐀ßᾀ`, `C:/test/KΣs.𐐨ßᾀ`, `C:/test/KΣs.𐐀ẞᾀ`, `C:/test/KΣs.𐐀ßᾈ`} {
		if pattern.MatchString(path) {
			t.Errorf("home pattern matched %q", path)
		}
	}
}
