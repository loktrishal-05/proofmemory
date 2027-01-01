package cli

import (
	"os"
	"testing"
)

func TestClearGitOverridesDropsInjectedConfig(t *testing.T) {
	names := []string{"GIT_CONFIG_COUNT", "GIT_CONFIG_KEY_0", "GIT_CONFIG_PARAMETERS", "GIT_OBJECT_DIRECTORY", "GIT_DIR"}
	for _, name := range names {
		t.Setenv(name, "x")
	}
	clearGitOverrides()
	for _, name := range names {
		if _, exists := os.LookupEnv(name); exists {
			t.Errorf("%s was kept", name)
		}
	}
}
