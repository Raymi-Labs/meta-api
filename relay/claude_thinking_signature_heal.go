package relay

import (
	"bytes"
	"fmt"
	"net/http"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/relay/channel"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const claudeThinkingSignatureHealDoneKey = "claude_thinking_signature_heal_done"
const claudeThinkingSignatureAdjustment = "claude_thinking_signature_stripped"

// stripThinkingSignatures removes all thinking-type content blocks (and their
// paired redacted_thinking blocks) from every assistant message in the request
// JSON. This is a lossy transformation: the caller loses thinking history but
// the conversation can continue. The returned JSON equals the input when no
// thinking blocks are present (bytes.Equal check by caller).
func stripThinkingSignatures(requestJSON []byte) ([]byte, error) {
	messages := gjson.GetBytes(requestJSON, "messages")
	if !messages.IsArray() {
		return requestJSON, nil
	}

	adjusted := requestJSON
	messages.ForEach(func(msgIdx, msg gjson.Result) bool {
		if msg.Get("role").String() != "assistant" {
			return true
		}
		content := msg.Get("content")
		if !content.IsArray() {
			return true
		}
		// Collect indices of thinking/redacted_thinking blocks (reverse order
		// so sjson path indices stay valid after each delete).
		var thinkingIndices []int
		content.ForEach(func(blockIdx, block gjson.Result) bool {
			t := block.Get("type").String()
			if t == "thinking" || t == "redacted_thinking" {
				thinkingIndices = append(thinkingIndices, int(blockIdx.Int()))
			}
			return true
		})
		for i := len(thinkingIndices) - 1; i >= 0; i-- {
			path := fmt.Sprintf("messages.%d.content.%d", msgIdx.Int(), thinkingIndices[i])
			var err error
			adjusted, err = sjson.DeleteBytes(adjusted, path)
			if err != nil {
				return false
			}
		}
		return true
	})
	return adjusted, nil
}

// tryHealClaudeInvalidThinkingSignature intercepts the upstream 400 that
// Anthropic returns when a historical thinking block carries an unverifiable
// signature, strips all thinking blocks from assistant history, and retries
// the request once. This matches the existing param-heal pattern.
func tryHealClaudeInvalidThinkingSignature(
	c *gin.Context,
	info *relaycommon.RelayInfo,
	adaptor channel.Adaptor,
	requestJSON []byte,
	resp *http.Response,
) (*http.Response, bool) {
	if c == nil || info == nil || info.ChannelMeta == nil || adaptor == nil || resp == nil || len(requestJSON) == 0 {
		return resp, false
	}
	if info.ChannelType != constant.ChannelTypeAnthropic {
		return resp, false
	}
	if resp.StatusCode != http.StatusBadRequest {
		return resp, false
	}
	if c.Request == nil || c.Request.Context().Err() != nil || c.Writer == nil || c.Writer.Written() {
		return resp, false
	}
	if model_setting.GetGlobalSettings().PassThroughRequestEnabled || info.ChannelSetting.PassThroughBodyEnabled {
		return resp, false
	}
	if c.GetBool(claudeThinkingSignatureHealDoneKey) {
		return resp, false
	}

	body, ok := peekClaudeHealError(resp)
	if !ok || c.Request.Context().Err() != nil || c.Writer.Written() {
		return resp, false
	}
	message := claudeHealErrorMessage(body)
	if !service.IsClaudeInvalidThinkingSignature(message) {
		return resp, false
	}

	adjusted, err := stripThinkingSignatures(requestJSON)
	if err != nil || bytes.Equal(adjusted, requestJSON) {
		return resp, false
	}

	c.Set(claudeThinkingSignatureHealDoneKey, true)
	recordClaudeAdjustment(c, info, resp, body, claudeThinkingSignatureAdjustment)
	logger.LogWarn(c, fmt.Sprintf(
		"request adjustment: upstream rejected invalid thinking signature; stripped thinking blocks and retrying once (channel #%d, model %s)",
		info.ChannelId, info.UpstreamModelName,
	))

	retry, retryErr := adaptor.DoRequest(c, info, bytes.NewReader(adjusted))
	if retryErr != nil {
		logger.LogWarn(c, fmt.Sprintf("thinking signature adjustment retry failed, preserving original 400: %v", retryErr))
		return resp, false
	}
	healed, ok := retry.(*http.Response)
	if !ok || healed == nil {
		return resp, false
	}
	if healed != resp && resp.Body != nil {
		_ = resp.Body.Close()
	}
	helper.StopStreamKeepAlive(c)
	if !c.Writer.Written() {
		c.Header("X-Request-Adjusted", claudeThinkingSignatureAdjustment)
	} else if value, exists := c.Get("request_failure_attempts"); exists {
		if attempts, ok := value.([]map[string]interface{}); ok && len(attempts) > 0 {
			attempt := attempts[len(attempts)-1]
			if attempt["adjustment"] == claudeThinkingSignatureAdjustment {
				attempt["adjustment_header_not_delivered"] = true
			}
		}
	}
	return healed, true
}
