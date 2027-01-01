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
