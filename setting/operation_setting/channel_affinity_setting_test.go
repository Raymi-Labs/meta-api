package operation_setting

import (
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
)

func TestChannelAffinityDefaultRulesSkipRetryOnFailure(t *testing.T) {
	rules := GetChannelAffinitySetting().Rules
	expected := map[string]bool{
		"codex trace":       true,
		"claude code trace": true,
	}

	for name, want := range expected {
		found := false
		for _, rule := range rules {
			if rule.Name != name {
				continue
			}
			found = true
			if rule.SkipRetryOnFailure != want {
				t.Fatalf("unexpected skip_retry_on_failure for %q, want %v, got %v", name, want, rule.SkipRetryOnFailure)
			}
			break
		}
		if !found {
			t.Fatalf("expected default rule %q to exist", name)
		}
	}
}

func TestChannelAffinityDefaultSettingAutoSessionFallbackAndKeySources(t *testing.T) {
	setting := GetChannelAffinitySetting()
	if !setting.AutoSessionFallbackEnabled {
		t.Fatal("expected AutoSessionFallbackEnabled to default to true")
	}
	wantSource := map[string]struct {
		header string
		prefix bool
	}{
		"codex trace":       {header: "Session_id", prefix: true},
		"claude code trace": {header: "X-Claude-Code-Session-Id", prefix: true},
	}
	for _, rule := range setting.Rules {
		expect, ok := wantSource[rule.Name]
		if !ok {
			continue
		}
		hasHeader, hasPrefix := false, false
		for _, src := range rule.KeySources {
			if src.Type == "header" && src.Key == expect.header {
				hasHeader = true
			}
			if src.Type == "prompt_prefix" {
				hasPrefix = true
			}
		}
		if !hasHeader || (expect.prefix && !hasPrefix) {
			t.Fatalf("rule %q missing expected key sources (header=%v prefix=%v): %+v", rule.Name, hasHeader, hasPrefix, rule.KeySources)
		}
	}
}

func TestChannelAffinityRuleMarshalIncludesFalseSkipRetryOnFailure(t *testing.T) {
	data, err := common.Marshal(ChannelAffinityRule{
		Name:               "demo",
		SkipRetryOnFailure: false,
	})
	if err != nil {
		t.Fatalf("marshal ChannelAffinityRule: %v", err)
	}

	if !strings.Contains(string(data), `"skip_retry_on_failure":false`) {
		t.Fatalf("expected marshaled rule to include false skip_retry_on_failure, got %s", string(data))
	}
}
