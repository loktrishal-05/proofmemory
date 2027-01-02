package gate

import "testing"

func TestCheckTestEditRejectsAForgedReport(t *testing.T) {
	for _, added := range []string{"console.log('ok 1')", "process.exit(0)", "process . stdout.write('ok')"} {
		if checkTestEdit("a.test.js", "", added) == nil {
			t.Errorf("accepted %q", added)
		}
	}
	if err := checkTestEdit("a.test.js", "console.log(1)", "console.log(1)\nconst mode = process.env.MODE"); err != nil {
		t.Errorf("rejected an unchanged print: %v", err)
	}
}
