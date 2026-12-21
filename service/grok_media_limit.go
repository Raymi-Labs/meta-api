package service

import (
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

// Only the current upstream error can establish a model-specific 429.
// Scanning the whole body also matches previous_error, metadata or echoes.
var grokMediaRPM = regexp.MustCompile(`(?i)^too many requests for team [a-z0-9_-]+ and model (grok-2-image-1212|grok-imagine-(?:image|video)(?:-[a-z0-9]+(?:\.[a-z0-9]+)*)*)\.?(?:\s|$)`)

func grokMediaLimitModel(message string) string {
	message = strings.TrimSpace(message)
	// RelayErrorHandler may include both a summary and the raw response.
	if wrapped, ok := strings.CutPrefix(message, "bad response status code 429, "); ok {
		if body, ok := strings.CutPrefix(wrapped, "body: "); ok {
			message = body
		} else if summary, ok := strings.CutPrefix(wrapped, "message: "); ok {
			text, body, found := strings.Cut(summary, ", body: ")
			if !found || strings.TrimSpace(text) != grokCurrentErrorText(body) {
				return ""
			}
			message = text
		} else {
			return ""
		}
	}
	match := grokMediaRPM.FindStringSubmatch(grokCurrentErrorText(message))
	if len(match) == 0 {
		return ""
	}
	return match[1]
}

func grokCurrentErrorText(body string) string {
	body = strings.TrimSpace(body)
	if !strings.HasPrefix(body, "{") {
		return body
	}
	var current dto.GeneralErrorResponse
	if common.UnmarshalJsonStr(body, &current) != nil {
		return ""
	}
	if len(current.Error) == 0 {
		return strings.TrimSpace(current.Message)
	}
	var detail string
	switch common.GetJsonType(current.Error) {
	case "string":
		if common.Unmarshal(current.Error, &detail) != nil {
			return ""
		}
	case "object":
		nested := current.TryToOpenAIError()
		if nested == nil {
			return ""
		}
		detail = nested.Message
	default:
		return ""
	}
	if current.Message != "" && current.Message != detail {
		return ""
	}
	return strings.TrimSpace(detail)
}

// RecordModelOrChannelRateLimit returns true only if the failure has already
// been isolated to the requested upstream model, including mapped aliases.
func RecordModelOrChannelRateLimit(c *gin.Context, ch *model.Channel, requested string, apiErr *types.NewAPIError) (time.Duration, bool) {
	if RecordGrokMediaLimit(ch, requested, apiErr) {
		return apiErr.RetryAfter, true
	}
	return RecordChannelRateLimitCooldown(c, ch, apiErr), false
}

func RecordGrokMediaLimit(ch *model.Channel, requested string, apiErr *types.NewAPIError) bool {
	if ch == nil || ch.Id <= 0 || ch.Type != constant.ChannelTypeXai ||
		apiErr == nil || types.IsSkipRetryError(apiErr) || RelayErrorSource(apiErr) != "upstream" {
		return false
	}
	status := apiErr.UpstreamStatusCode
	if status == 0 {
		status = apiErr.StatusCode
	}
	if status != http.StatusTooManyRequests {
		return false
	}
	name := grokMediaLimitModel(apiErr.Error())
	if name == "" || name != ResolveChannelUpstreamModel(ch, requested) {
		return false
	}
	apiErr.RetryAfter = extendModelRateLimit(ch.Id, name, normalizeRateLimitCooldown(apiErr.RetryAfter))
	return true
}

// ExpireGrokMediaPending handles only legacy per-model 429s. Expiration
// releases the unrelated models without asserting a successful health test.
func ExpireGrokMediaPending(ch *model.Channel, index int, now int64) (bool, error) {
	if ch == nil || ch.Type != constant.ChannelTypeXai || ch.Status != common.ChannelStatusEnabled {
		return false, nil
	}
	until, reason := ch.GetPendingDisableUntil(), ch.GetPendingDisableReason()
	if index >= 0 {
		until, reason = ch.ChannelInfo.MultiKeyPendingDisableUntil[index], ch.GetPendingDisableKeyReason(index)
	}
	if until <= 0 || until > now || !strings.HasPrefix(reason, "status_code=429, ") {
		return false, nil
	}
	name := grokMediaLimitModel(strings.TrimPrefix(reason, "status_code=429, "))
	if name == "" {
		return false, nil
	}
	for _, candidate := range ch.GetModels() {
		if ResolveChannelUpstreamModel(ch, candidate) == name {
			changed, err := model.ClearObservedPendingDisable(ch, index)
			if changed {
				extendModelRateLimit(ch.Id, name, defaultRateLimitCooldown)
			}
			// A stale scan or write failure must not fall through to a probe.
			return true, err
		}
	}
	return false, nil
}
