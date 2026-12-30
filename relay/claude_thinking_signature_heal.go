package relay

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/relay/channel"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const claudeThinkingSignatureHealDoneKey = "claude_thinking_signature_heal_done"
const claudeThinkingSignatureAdjustment = "claude_thinking_signature_stripped"

var errStripThinkingLeavesEmptyContent = errors.New("stripping thinking blocks would leave an empty assistant message")

type claudeThinkingSignatureHealError struct {
	Type  string `json:"type"`
	Error struct {
		Type    string `json:"type"`
		Code    any    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func claudeThinkingSignatureHealMessage(body []byte, status int) string {
	var response claudeThinkingSignatureHealError
	if common.Unmarshal(body, &response) != nil {
		return ""
	}
	code, ok := response.Error.Code.(string)
	if response.Error.Code != nil && !ok {
		return ""
	}
	if status == http.StatusBadRequest {
		if !signatureErrorType(response.Error.Type, status) || !signatureEnvelope(code) {
			return ""
		}
		return strings.TrimPrefix(response.Error.Message, "status_code=400, ")
	}
	// The transport does not establish a request rejection here. Require
	// a native error envelope without any adjacent output or usage.
	if response.Type != "error" || response.Error.Type != "invalid_request_error" || (code != "" && code != "invalid_request_error") {
		return ""
	}
	onlyError := true
	gjson.ParseBytes(body).ForEach(func(key, _ gjson.Result) bool {
		onlyError = key.Str == "type" || key.Str == "error" || key.Str == "request_id"
		return onlyError
	})
	if !onlyError {
		return ""
	}
	return response.Error.Message
}

func assistantJSONHasSignedThinkingAt(msg gjson.Result, contentIdx int) bool {
	if msg.Get("role").String() != "assistant" {
		return false
	}
	content := msg.Get("content")
	if !content.IsArray() {
		return false
	}
	block := content.Get(fmt.Sprintf("%d", contentIdx))
	if !block.Exists() {
		return false
	}
	sig := block.Get("signature")
	return block.Get("type").String() == "thinking" && sig.Type == gjson.String && sig.Str != ""
}

// A relay may merge consecutive user turns before reporting a message index.
// Only a masked index permits searching arbitrary assistant turns.
func hasSignedThinkingInRequestJSON(requestJSON []byte, msgIdx int, hasMsgIdx bool, contentIdx int) bool {
	messages := gjson.GetBytes(requestJSON, "messages")
	if !messages.IsArray() {
		return false
	}
	mergedIdx := -1
	previousUser, found := false, false
	messages.ForEach(func(idx, msg gjson.Result) bool {
		user := msg.Get("role").String() == "user"
		if !user || !previousUser {
			mergedIdx++
		}
		previousUser = user
		if !hasMsgIdx || int(idx.Int()) == msgIdx || mergedIdx == msgIdx {
			found = assistantJSONHasSignedThinkingAt(msg, contentIdx)
		}
		return !found && (!hasMsgIdx || mergedIdx < msgIdx)
	})
	return found
}

// stripThinkingSignatures removes all thinking-type content blocks (and their
// paired redacted_thinking blocks) from every assistant message in the request
// JSON. This is a lossy transformation: the caller loses thinking history but
// the conversation can continue. Returns an error without mutating if stripping
// would leave any assistant message with an empty content array.
func stripThinkingSignatures(requestJSON []byte) ([]byte, error) {
	if !gjson.ValidBytes(requestJSON) || !gjson.ParseBytes(requestJSON).IsObject() {
		return requestJSON, nil
	}
	messages := gjson.GetBytes(requestJSON, "messages")
	if !messages.IsArray() {
		return requestJSON, nil
	}

	adjusted := requestJSON
	var stripErr error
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
		var totalBlocks int
		var thinkingIndices []int
		content.ForEach(func(blockIdx, block gjson.Result) bool {
			totalBlocks++
			t := block.Get("type").String()
			if t == "thinking" || t == "redacted_thinking" {
				thinkingIndices = append(thinkingIndices, int(blockIdx.Int()))
			}
			return true
		})
		if len(thinkingIndices) == 0 {
			return true
		}
		if len(thinkingIndices) == totalBlocks {
			stripErr = errStripThinkingLeavesEmptyContent
			return false
		}
		for i := len(thinkingIndices) - 1; i >= 0; i-- {
			path := fmt.Sprintf("messages.%d.content.%d", msgIdx.Int(), thinkingIndices[i])
			var err error
			adjusted, err = sjson.DeleteBytes(adjusted, path)
			if err != nil {
				stripErr = err
				return false
			}
		}
		return true
	})
	if stripErr != nil {
		return requestJSON, stripErr
	}
	return adjusted, nil
}

func canAdjustClaudeThinkingSignature(c *gin.Context, info *relaycommon.RelayInfo) bool {
	if info != nil && info.RelayFormat == types.RelayFormatClaude {
		return helper.CanAdjustClaudeRequestBeforeOutput(c)
	}
	if c == nil || c.Request == nil || c.Request.Context().Err() != nil || c.Writer == nil {
		return false
	}
	return !c.Writer.Written()
}

func isClaudeThinkingSignatureHealEnabled(info *relaycommon.RelayInfo) bool {
	if info == nil || info.ChannelMeta == nil {
		return false
	}
	if model_setting.GetGlobalSettings().PassThroughRequestEnabled || info.ChannelSetting.PassThroughBodyEnabled {
		return false
	}
	switch info.ChannelSetting.GetClaudeThinkingSignatureHealMode() {
	case dto.CapabilityModeEnabled:
		return true
	case dto.CapabilityModeDisabled:
		return false
	default:
		return model_setting.GetClaudeSettings().ThinkingSignatureHealEnabled
	}
}

// A native Messages relay can report the same rejection as HTTP 400, an
// invalid_request_error wrapped in HTTP 500, or the first event of a 200
// stream. All three share the same history checks and one adjustment budget.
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
	if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusInternalServerError && resp.StatusCode != http.StatusOK {
		return resp, false
	}
	if resp.StatusCode != http.StatusBadRequest {
		if info.RelayFormat != types.RelayFormatClaude || info.ApiType != constant.APITypeAnthropic ||
			len(info.ParamOverride) > 0 || info.ClaudeStreamFrameDelivered {
			return resp, false
		}
		// An effective explicit status mapping wins over wrapped refusals.
		status := resp.StatusCode
		if status == http.StatusOK {
			status = http.StatusBadRequest // SSE invalid_request_error
		}
		mapped := &types.NewAPIError{StatusCode: status}
		service.ResetStatusCode(mapped, c.GetString("status_code_mapping"))
		if mapped.StatusCode != status {
			return resp, false
		}
	}
	if !isClaudeThinkingSignatureHealEnabled(info) {
		return resp, false
	}
	if c.GetBool(claudeThinkingSignatureHealDoneKey) {
		return resp, false
	}
	if !canAdjustClaudeThinkingSignature(c, info) {
		return resp, false
	}

	var body []byte
	if resp.StatusCode == http.StatusOK {
		// The scanner has closed the stream and joined its reader. Never
		// re-read a 200 body or infer eligibility from a normalized status.
		if !info.IsStream || info.StreamStatus == nil || info.StreamStatus.EndReason != relaycommon.StreamEndReasonHandlerStop ||
			info.StreamStatus.InitialClaudeError == "" {
			return resp, false
		}
		body = []byte(info.StreamStatus.InitialClaudeError)
	} else {
		var ok bool
		body, ok = peekClaudeHealError(resp)
		if !ok {
			return resp, false
		}
	}
	message := claudeThinkingSignatureHealMessage(body, resp.StatusCode)
	msgIdx, hasMsgIdx, contentIdx, matched := service.ParseClaudeInvalidThinkingSignature(message)
	if !matched {
		return resp, false
	}
	if !hasSignedThinkingInRequestJSON(requestJSON, msgIdx, hasMsgIdx, contentIdx) {
		logger.LogWarn(c, "thinking signature adjustment skipped: no signed assistant block at the rejected position")
		return resp, false
	}

	adjusted, err := stripThinkingSignatures(requestJSON)
	if errors.Is(err, errStripThinkingLeavesEmptyContent) {
		logger.LogWarn(c, "thinking signature adjustment skipped: would leave empty assistant content")
		return resp, false
	}
	if err != nil || bytes.Equal(adjusted, requestJSON) || !canAdjustClaudeThinkingSignature(c, info) {
		return resp, false
	}

	c.Set(claudeThinkingSignatureHealDoneKey, true)
	recordClaudeAdjustment(c, info, resp, body, claudeThinkingSignatureAdjustment)
	value, _ := c.Get("request_failure_attempts")
	attempts, _ := value.([]map[string]interface{})
	var attempt map[string]interface{}
	if len(attempts) > 0 && attempts[len(attempts)-1]["adjustment"] == claudeThinkingSignatureAdjustment {
		attempt = attempts[len(attempts)-1]
		attempt["upstream_status_code"] = resp.StatusCode
		attempt["status_code"] = http.StatusBadRequest
		if c.Writer.Written() {
			attempt["after_keepalive"] = true
		}
	}
	logger.LogWarn(c, fmt.Sprintf(
		"request adjustment: upstream rejected invalid thinking signature; stripped thinking blocks and retrying once (channel #%d, model %s)",
		info.ChannelId, info.UpstreamModelName,
	))

	retry, retryErr := adaptor.DoRequest(c, info, bytes.NewReader(adjusted))
	if retryErr != nil {
		logger.LogWarn(c, fmt.Sprintf("thinking signature adjustment retry failed, preserving original rejection: %v", retryErr))
		return resp, false
	}
	healed, ok := retry.(*http.Response)
	if !ok || healed == nil {
		return resp, false
	}
	if resp.StatusCode == http.StatusOK {
		info.StreamStatus = nil
		info.ReceivedResponseCount = 0
		info.ResetFirstResponseTime()
		service.ClearClaudeStreamFailure(c)
	} else if healed != resp && resp.Body != nil {
		_ = resp.Body.Close()
	}
	helper.StopStreamKeepAlive(c)
	if !c.Writer.Written() {
		c.Header("X-Request-Adjusted", claudeThinkingSignatureAdjustment)
	} else if attempt != nil {
		attempt["adjustment_header_not_delivered"] = true
	}
	return healed, true
}
