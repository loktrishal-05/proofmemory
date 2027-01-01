package gate

import "testing"

func TestWriteTestsRejectsDashSegments(t *testing.T) {
	dir := t.TempDir()
	for _, path := range []string{"--flag.test.js", "test/-fixtures/example.spec.ts"} {
		err := WriteTests(dir, []TestFile{{Path: path}})
		if err == nil {
			t.Errorf("wrote proof with a dash segment in %q", path)
		}
	}
}
