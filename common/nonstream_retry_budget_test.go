package common

import (
	"testing"
	"time"
)

func TestNonStreamRetryBudgetFromEnv(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want time.Duration
	}{
		{"", 25 * time.Minute}, {"0", 0}, {"67", 67 * time.Second},
		{"-1", 25 * time.Minute}, {"bad", 25 * time.Minute}, {"9223372037", 25 * time.Minute},
	} {
		t.Setenv("NONSTREAM_RETRY_BUDGET_SECONDS", tc.raw)
		if got := nonStreamRetryBudgetFromEnv(); got != tc.want {
			t.Fatalf("value %q: got %v, want %v", tc.raw, got, tc.want)
		}
	}
}
