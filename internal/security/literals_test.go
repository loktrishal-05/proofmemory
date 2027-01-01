package security

import (
	"strings"
	"testing"
)

func TestRedactsQuotedAndNestedLiterals(t *testing.T) {
	secret := "hunter" + "2x9"
	for _, text := range []string{
		`password = "` + secret + `;"`,
		`api_key = "` + secret + `)"`,
		`token = "/` + secret + `"`,
		`detail: "login failed: password=` + secret + `"`,
		`note = 'token=` + secret + `'`,
		`note = "password: ` + secret + `"`,
		`password = "abc\"` + secret + `"`,
		`token = 'abc\'` + secret + `'`,
	} {
		got, err := Redact(text, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(got.(string), secret) {
			t.Errorf("secret left in %q", got)
		}
	}
}

func TestOrdinaryCodeIsNotRedacted(t *testing.T) {
	for _, text := range []string{
		`fetch(url, { credentials: 'omit' })`,
		`const schema = { token: 'string', auth: 'plain' };`,
		`const auth = "/login";`,
		`const msg = "Expected password: must be at least 8 characters";`,
	} {
		got, err := Redact(text, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if got.(string) != text {
			t.Errorf("changed %q to %q", text, got)
		}
	}
}
