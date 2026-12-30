package service

import (
	"fmt"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/require"
)

func largeStaticPrompt(tag string) string {
	return fmt.Sprintf("System prompt [%s]: %s", tag, strings.Repeat("You are an expert code reviewer. Follow every rule strictly. ", 45))
}

func TestPromptPrefixSystemPrefixPinsTailVariations(t *testing.T) {
	largeA := largeStaticPrompt("A")
	largeB := largeStaticPrompt("B")
	require.GreaterOrEqual(t, len(largeA), minCachedSystemPrefixBytes)

	t.Run("anthropic_system_array_with_cache_control_and_dynamic_tail", func(t *testing.T) {
		req1 := newAffinityTestCtx(t, "/v1/messages", fmt.Sprintf(`{
			"model": "claude-opus-4-6",
			"system": [
				{"type": "text", "text": %q, "cache_control": {"type": "ephemeral"}},
				{"type": "text", "text": "Request timestamp: 2026-12-31T01:00:00Z"}
			],
			"messages": [{"role": "user", "content": "Tail question number one"}]
		}`, largeA), nil, 701, 7)

		req2 := newAffinityTestCtx(t, "/v1/messages", fmt.Sprintf(`{
			"model": "claude-opus-4-6",
			"system": [
				{"type": "text", "text": %q, "cache_control": {"type": "ephemeral"}},
				{"type": "text", "text": "Request timestamp: 2026-12-31T01:05:00Z"}
			],
			"messages": [{"role": "user", "content": "Completely different tail question number two"}]
		}`, largeA), nil, 701, 7)

		fp1 := extractPromptPrefixFingerprint(req1)
		fp2 := extractPromptPrefixFingerprint(req2)
		require.True(t, strings.HasPrefix(fp1, "syspfx:t:701:"), fp1)
		require.Equal(t, fp1, fp2, "same cached system prefix must pin tail variations even when trailing uncached system block and user message differ")

		// Different static system prompt produces a different key.
		reqOtherSys := newAffinityTestCtx(t, "/v1/messages", fmt.Sprintf(`{
			"model": "claude-opus-4-6",
			"system": [{"type": "text", "text": %q, "cache_control": {"type": "ephemeral"}}],
			"messages": [{"role": "user", "content": "Tail question number one"}]
		}`, largeB), nil, 701, 7)
		fpOtherSys := extractPromptPrefixFingerprint(reqOtherSys)
		require.True(t, strings.HasPrefix(fpOtherSys, "syspfx:t:701:"))
		require.NotEqual(t, fp1, fpOtherSys)

		// Different token must stay isolated even with identical large system prompt.
		reqOtherToken := newAffinityTestCtx(t, "/v1/messages", fmt.Sprintf(`{
			"model": "claude-opus-4-6",
			"system": [{"type": "text", "text": %q, "cache_control": {"type": "ephemeral"}}],
			"messages": [{"role": "user", "content": "Tail question number one"}]
		}`, largeA), nil, 702, 8)
		fpOtherToken := extractPromptPrefixFingerprint(reqOtherToken)
		require.True(t, strings.HasPrefix(fpOtherToken, "syspfx:t:702:"))
		require.NotEqual(t, fp1, fpOtherToken)
	})

	t.Run("anthropic_system_plain_string_and_multi_breakpoint", func(t *testing.T) {
		plain1 := newAffinityTestCtx(t, "/v1/messages", fmt.Sprintf(`{
			"model": "claude-sonnet-4-6",
			"system": %q,
			"messages": [{"role": "user", "content": "Question 1"}]
		}`, largeA), nil, 701, 7)
		plain2 := newAffinityTestCtx(t, "/v1/messages", fmt.Sprintf(`{
			"model": "claude-sonnet-4-6",
			"system": %q,
			"messages": [{"role": "user", "content": "Question 2"}]
		}`, largeA), nil, 701, 7)
		fp1 := extractPromptPrefixFingerprint(plain1)
		fp2 := extractPromptPrefixFingerprint(plain2)
		require.True(t, strings.HasPrefix(fp1, "syspfx:t:701:"))
		require.Equal(t, fp1, fp2)

		// Multi-block system where the second block carries the last cache_control.
		half := strings.Repeat("Static system section content for cache reuse. ", 30)
		multi1 := newAffinityTestCtx(t, "/v1/messages", fmt.Sprintf(`{
			"model": "claude-sonnet-4-6",
			"system": [
				{"type": "text", "text": %q, "cache_control": {"type": "ephemeral"}},
				{"type": "text", "text": %q, "cache_control": {"type": "ephemeral"}},
				{"type": "text", "text": "nonce=1"}
			],
			"messages": [{"role": "user", "content": "Q1"}]
		}`, half, half), nil, 701, 7)
		multi2 := newAffinityTestCtx(t, "/v1/messages", fmt.Sprintf(`{
			"model": "claude-sonnet-4-6",
			"system": [
				{"type": "text", "text": %q, "cache_control": {"type": "ephemeral"}},
				{"type": "text", "text": %q, "cache_control": {"type": "ephemeral"}},
				{"type": "text", "text": "nonce=2"}
			],
			"messages": [{"role": "user", "content": "Q2"}]
		}`, half, half), nil, 701, 7)
		require.True(t, strings.HasPrefix(extractPromptPrefixFingerprint(multi1), "syspfx:t:701:"))
		require.Equal(t, extractPromptPrefixFingerprint(multi1), extractPromptPrefixFingerprint(multi2))
	})

	t.Run("short_cached_system_block_falls_back_to_first_user", func(t *testing.T) {
		// Block 0 is small (< 2048B) with cache_control; block 1 is uncached/dynamic.
		// Must not hash uncached block 1, and must fall back to first-user pfx.
		req1 := newAffinityTestCtx(t, "/v1/messages", fmt.Sprintf(`{
			"model": "claude-sonnet-4-6",
			"system": [
				{"type": "text", "text": "short header", "cache_control": {"type": "ephemeral"}},
				{"type": "text", "text": %q}
			],
			"messages": [{"role": "user", "content": "Conversation opening prompt that identifies session one."}]
		}`, largeA), nil, 701, 7)
		req2 := newAffinityTestCtx(t, "/v1/messages", fmt.Sprintf(`{
			"model": "claude-sonnet-4-6",
			"system": [
				{"type": "text", "text": "short header", "cache_control": {"type": "ephemeral"}},
				{"type": "text", "text": %q}
			],
			"messages": [{"role": "user", "content": "Conversation opening prompt that identifies session one."},{"role":"assistant","content":"ok"}]
		}`, largeB), nil, 701, 7)
		fp1 := extractPromptPrefixFingerprint(req1)
		fp2 := extractPromptPrefixFingerprint(req2)
		require.True(t, strings.HasPrefix(fp1, "pfx:t:701:"), fp1)
		require.Equal(t, fp1, fp2)
	})

	t.Run("openai_chat_responses_and_gemini_system_prefixes", func(t *testing.T) {
		chat1 := newAffinityTestCtx(t, "/v1/chat/completions", fmt.Sprintf(`{
			"model": "gpt-5",
			"messages": [
				{"role": "developer", "content": %q, "cache_control": {"type": "ephemeral"}},
				{"role": "system", "content": "time=1"},
				{"role": "user", "content": "First user prompt"}
			]
		}`, largeA), nil, 701, 7)
		chat2 := newAffinityTestCtx(t, "/v1/chat/completions", fmt.Sprintf(`{
			"model": "gpt-5",
			"messages": [
				{"role": "developer", "content": %q, "cache_control": {"type": "ephemeral"}},
				{"role": "system", "content": "time=2"},
				{"role": "user", "content": "Second user prompt"}
			]
		}`, largeA), nil, 701, 7)
		require.True(t, strings.HasPrefix(extractPromptPrefixFingerprint(chat1), "syspfx:t:701:"))
		require.Equal(t, extractPromptPrefixFingerprint(chat1), extractPromptPrefixFingerprint(chat2))

		resp1 := newAffinityTestCtx(t, "/v1/responses", fmt.Sprintf(`{
			"model": "gpt-5",
			"instructions": %q,
			"input": [{"role": "user", "content": "Task alpha"}]
		}`, largeA), nil, 701, 7)
		resp2 := newAffinityTestCtx(t, "/v1/responses", fmt.Sprintf(`{
			"model": "gpt-5",
			"instructions": %q,
			"input": [{"role": "user", "content": "Task beta"}]
		}`, largeA), nil, 701, 7)
		require.True(t, strings.HasPrefix(extractPromptPrefixFingerprint(resp1), "syspfx:t:701:"))
		require.Equal(t, extractPromptPrefixFingerprint(resp1), extractPromptPrefixFingerprint(resp2))

		gem1 := newAffinityTestCtx(t, "/v1beta/models/gemini-2.5-pro:generateContent", fmt.Sprintf(`{
			"systemInstruction": {"parts": [{"text": %q}]},
			"contents": [{"role": "user", "parts": [{"text": "Prompt A"}]}]
		}`, largeA), nil, 701, 7)
		gem2 := newAffinityTestCtx(t, "/v1beta/models/gemini-2.5-pro:generateContent", fmt.Sprintf(`{
			"system_instruction": {"parts": [{"text": %q}]},
			"contents": [{"role": "user", "parts": [{"text": "Prompt B"}]}]
		}`, largeA), nil, 701, 7)
		require.True(t, strings.HasPrefix(extractPromptPrefixFingerprint(gem1), "syspfx:t:701:"))
		require.Equal(t, extractPromptPrefixFingerprint(gem1), extractPromptPrefixFingerprint(gem2))
	})

	t.Run("cached_user_prefix_split_and_rolling_last_block_guard", func(t *testing.T) {
		u1 := newAffinityTestCtx(t, "/v1/messages", fmt.Sprintf(`{
			"model": "claude-opus-4-6",
			"messages": [{
				"role": "user",
				"content": [
					{"type": "text", "text": %q, "cache_control": {"type": "ephemeral"}},
					{"type": "text", "text": "Question 1"}
				]
			}]
		}`, largeA), nil, 701, 7)
		u2 := newAffinityTestCtx(t, "/v1/messages", fmt.Sprintf(`{
			"model": "claude-opus-4-6",
			"messages": [{
				"role": "user",
				"content": [
					{"type": "text", "text": %q, "cache_control": {"type": "ephemeral"}},
					{"type": "text", "text": "Question 2"}
				]
			}]
		}`, largeA), nil, 701, 7)
		fp1 := extractPromptPrefixFingerprint(u1)
		fp2 := extractPromptPrefixFingerprint(u2)
		require.True(t, strings.HasPrefix(fp1, "upfx:t:701:"), fp1)
		require.Equal(t, fp1, fp2)

		// Rolling breakpoint on the LAST block keeps standard pfx: so turn 2 (which moves cache_control) matches turn 1.
		roll1 := newAffinityTestCtx(t, "/v1/messages", fmt.Sprintf(`{
			"model": "claude-opus-4-6",
			"messages": [{
				"role": "user",
				"content": [{"type": "text", "text": %q, "cache_control": {"type": "ephemeral"}}]
			}]
		}`, largeA), nil, 701, 7)
		roll2 := newAffinityTestCtx(t, "/v1/messages", fmt.Sprintf(`{
			"model": "claude-opus-4-6",
			"messages": [
				{"role": "user", "content": [{"type": "text", "text": %q}]},
				{"role": "assistant", "content": "answer"},
				{"role": "user", "content": [{"type": "text", "text": "follow-up", "cache_control": {"type": "ephemeral"}}]}
			]
		}`, largeA), nil, 701, 7)
		r1 := extractPromptPrefixFingerprint(roll1)
		r2 := extractPromptPrefixFingerprint(roll2)
		require.True(t, strings.HasPrefix(r1, "pfx:t:701:"), r1)
		require.Equal(t, r1, r2)
	})

	t.Run("end_to_end_affinity_pins_tail_variation_and_keeps_explicit_session_priority", func(t *testing.T) {
		withIsolatedAffinitySetting(t, operation_setting.ChannelAffinitySetting{
			Enabled:                    true,
			SwitchOnSuccess:            true,
			AutoSessionFallbackEnabled: true,
			DefaultTTLSeconds:          600,
		})

		body := func(q string) string {
			return fmt.Sprintf(`{
				"model": "claude-opus-4-6",
				"system": [{"type": "text", "text": %q, "cache_control": {"type": "ephemeral"}}],
				"messages": [{"role": "user", "content": %q}]
			}`, largeA, q)
		}

		c1 := newAffinityTestCtx(t, "/v1/messages", body("Tail variation 1"), nil, 801, 8)
		_, found := GetPreferredChannelByAffinity(c1, "claude-opus-4-6", "default")
		require.False(t, found)
		RecordChannelAffinity(c1, 42)

		c2 := newAffinityTestCtx(t, "/v1/messages", body("Tail variation 2"), nil, 801, 8)
		chID, found := GetPreferredChannelByAffinity(c2, "claude-opus-4-6", "default")
		require.True(t, found)
		require.Equal(t, 42, chID)

		// Explicit session header still takes precedence over shared large system prefix.
		cSess := newAffinityTestCtx(t, "/v1/messages", body("Tail variation 3"), map[string]string{
			"X-Claude-Code-Session-Id": "explicit-session-xyz",
		}, 801, 8)
		_, found = GetPreferredChannelByAffinity(cSess, "claude-opus-4-6", "default")
		require.False(t, found, "explicit session header must not collide with syspfx fallback binding")
	})
}

func TestPromptPrefixBreakpointAndByteBoundaries(t *testing.T) {
	fingerprint := func(body string) string { return promptPrefixFingerprint("u:12", []byte(body)) }
	gemini := `{"%s":{"parts":[{"text":"short"}]},"contents":[{"parts":[{"text":"hi"}]}]}`
	camel := fingerprint(fmt.Sprintf(gemini, "systemInstruction"))
	require.NotEmpty(t, camel)
	require.Equal(t, camel, fingerprint(fmt.Sprintf(gemini, "system_instruction")))

	prefix := strings.Repeat("甲", 682) + "ab"
	require.Len(t, prefix, minCachedSystemPrefixBytes)
	system := func(prompt string) string {
		return fingerprint(fmt.Sprintf(`{"system":%q,"messages":[{"role":"user","content":"hi"}]}`, prompt))
	}
	require.True(t, strings.HasPrefix(system(prefix), "syspfx:u:12:"))
	require.True(t, strings.HasPrefix(system(prefix[:len(prefix)-1]), "pfx:u:12:"))
	require.Equal(t, system(prefix), system(prefix+"<environment_details>time</environment_details>"))
	require.Equal(t, system(strings.Repeat("甲", 3000)+"a"), system(strings.Repeat("甲", 3000)+"b"))
	invalidText := fmt.Sprintf(`{"system":[{"text":{"ignored":%q}}],"messages":[{"role":"user","content":"hi"}]}`, prefix)
	require.True(t, strings.HasPrefix(fingerprint(invalidText), "pfx:u:12:"))

	responses := func(tail, breakpoint string) string {
		return fingerprint(fmt.Sprintf(`{"instructions":"ab","input":[{"role":"developer","content":[{"type":"input_text","text":%q,"cache_control":{"type":"ephemeral"}},{"type":"input_text","text":%q,"cache_control":{"type":%s}}]},{"role":"system","content":%q},{"role":"user","content":%q}]}`, prefix[0:2046], tail, breakpoint, tail, tail))
	}
	require.True(t, strings.HasPrefix(responses("a", "null"), "syspfx:u:12:"))
	require.Equal(t, responses("a", "null"), responses("b", "true"))
	require.NotEqual(t, responses("a", `"ephemeral"`), responses("b", `"ephemeral"`))
}
