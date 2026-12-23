package common

import (
	"os"
	"os/exec"
	"strconv"
	"testing"
)

func TestInitEnvClaudeRefusalRetry(t *testing.T) {
	// InitEnv changes process-wide settings. Exercise real startup in isolation.
	if want := os.Getenv("TEST_CLAUDE_REFUSAL_RETRY_WANT"); want != "" {
		InitEnv()
		if strconv.FormatBool(ClaudeRefusalRetryEnabled) != want {
			t.Fatalf("ClaudeRefusalRetryEnabled = %t, want %s", ClaudeRefusalRetryEnabled, want)
		}
		return
	}
	for _, tc := range []struct {
		name, value string
		want        bool
	}{
		{"unset", "", true},
		{"disabled", "false", false},
		{"enabled", "true", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestInitEnvClaudeRefusalRetry$", "-log-dir=")
			cmd.Env = []string{"TEST_CLAUDE_REFUSAL_RETRY_WANT=" + strconv.FormatBool(tc.want)}
			if tc.value != "" {
				cmd.Env = append(cmd.Env, "CLAUDE_REFUSAL_RETRY_ENABLED="+tc.value)
			}
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("startup check: %v\n%s", err, output)
			}
		})
	}
}
