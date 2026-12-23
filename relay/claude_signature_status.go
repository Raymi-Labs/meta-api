package relay

import (
	"net/http"
	"regexp"
	"strconv"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
)

// Deliberately separate from the self-heal matcher: normalizing presentation
// must never authorize deleting signed history or replaying a request.
var rejectedThinkingBlock = regexp.MustCompile(`^(?:status_code=(?:400|500), )?(?:messages\.([0-9]{1,9})|\*\*\*\.\*\*\*)\.content\.([0-9]{1,9}): Invalid ` + "`signature` in `thinking` block" + `(?:\. The block is bound to a different conversation\. Remove the block, or set ` + "`thinking\\.block_binding\\.prefix_mismatch_behavior`" + ` to "drop_block"\.)?(?: \(request id: [A-Za-z0-9_-]{1,128}\)){0,2}$`)

// Keep effective, explicitly configured channel mappings ahead of normalization.
func setClaudeFinalErrorStatus(info *relaycommon.RelayInfo, resp *http.Response, e *types.NewAPIError, mapping string, originalHistory bool) {
	before := e.StatusCode
	service.ResetStatusCode(e, mapping)
	if originalHistory && before == e.StatusCode && nativeThinkingSignatureRejected(info, resp, e) {
		e.MarkThinkingSignatureRejection(resp.StatusCode)
	}
}

func nativeThinkingSignatureRejected(info *relaycommon.RelayInfo, resp *http.Response, e *types.NewAPIError) bool {
	if e == nil || resp == nil || info == nil || info.ChannelMeta == nil || info.ApiType != constant.APITypeAnthropic || info.RelayFormat != types.RelayFormatClaude {
		return false
	}
	if (e.StatusCode != 400 && e.StatusCode != 500) || (resp.StatusCode != 200 && resp.StatusCode != 400 && resp.StatusCode != 500) {
		return false
	}
	// Only an error parsed from this upstream HTTP response, or a Claude error
	// object inside a successful transport. Local errors after a 200 do not qualify.
	if resp.StatusCode == http.StatusOK {
		if e.GetErrorType() != types.ErrorTypeClaudeError {
			return false
		}
	} else if e.UpstreamStatusCode != resp.StatusCode || e.GetErrorType() != types.ErrorTypeOpenAIError {
		return false
	}
	var msg, typ, code string
	switch v := e.RelayError.(type) {
	case types.OpenAIError:
		msg, typ = v.Message, v.Type
		if v.Code != nil {
			var ok bool
			code, ok = v.Code.(string)
			if !ok {
				return false
			}
		}
	case types.ClaudeError:
		msg, typ = v.Message, v.Type
	default:
		return false
	}
	if len(msg) > 512 || !signatureErrorType(typ, resp.StatusCode) || !signatureEnvelope(code) {
		return false
	}
	m := rejectedThinkingBlock.FindStringSubmatch(msg)
	if m == nil {
		return false
	}
	req, ok := info.Request.(*dto.ClaudeRequest)
	if !ok || req == nil {
		return false
	}
	ci, _ := strconv.Atoi(m[2])
	if m[1] != "" {
		i, _ := strconv.Atoi(m[1])
		return i < len(req.Messages) && hasSignedThinkingAt(req.Messages[i], ci)
	}
	// In the masked form only the content index survives; never trust it without a matching signed turn.
	for _, msg := range req.Messages {
		if hasSignedThinkingAt(msg, ci) {
			return true
		}
	}
	return false
}

func hasSignedThinkingAt(msg dto.ClaudeMessage, ci int) bool {
	if msg.Role != "assistant" {
		return false
	}
	switch c := msg.Content.(type) {
	case []any:
		if ci >= len(c) {
			return false
		}
		b, _ := c[ci].(map[string]any)
		sig, _ := b["signature"].(string)
		return b["type"] == "thinking" && sig != ""
	case []dto.ClaudeMediaMessage:
		return ci < len(c) && c[ci].Type == "thinking" && c[ci].Signature != ""
	}
	return false
}

// Older Messages relays formatted a missing code as the literal "<nil>".
// Accept this only as an error type on a real 400, never as an error code.
func signatureErrorType(typ string, status int) bool {
	return signatureEnvelope(typ) || status == http.StatusBadRequest && (typ == "<nil>" || typ == "invalid_request")
}

func signatureEnvelope(s string) bool {
	switch s {
	case "", "unknown_error", "upstream_error", "server_error", "api_error", "invalid_request_error", "internal_server_error", "internal_error", "new_api_error":
		return true
	}
	return false
}
