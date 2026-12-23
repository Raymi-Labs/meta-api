package service

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

const (
	serverOverloadCode       = "server_is_overloaded"
	serversOverloadedMessage = "servers are currently overloaded"
	cpuOverloadedMessage     = "system cpu overloaded"
)

// IsRetryableUpstreamQuotaError returns true only for upstream quota failures.
// Local quota failures use skipRetry and must not trigger failover.
func IsRetryableUpstreamQuotaError(err *types.NewAPIError) bool {
	if err == nil || types.IsSkipRetryError(err) {
		return false
	}
	return RelayErrorSource(err) != "local" && IsQuotaRelatedError(err)
}

func IsTemporaryUpstreamError(err *types.NewAPIError) bool {
	if err == nil || types.IsSkipRetryError(err) {
		return false
	}
	if types.IsChannelError(err) {
		return true
	}
	if IsRetryableUpstreamOverloadError(err) {
		return true
	}
	if IsUpstreamCapabilityError(err) {
		return true
	}
	if IsQuotaRelatedError(err) || IsChannelModelMismatchError(err) {
		return false
	}
	if IsRetryableSpecialBadRequestError(err) {
		return true
	}

	code := err.StatusCode
	if code < 100 || code > 599 {
		return true
	}
	if code >= 200 && code < 300 {
		return false
	}
	if operation_setting.IsAlwaysSkipRetryCode(err.GetErrorCode()) {
		return false
	}
	return operation_setting.ShouldRetryByStatusCode(code)
}

func ShouldRetryChannelError(c *gin.Context, openaiErr *types.NewAPIError, retryTimes int) bool {
	if c != nil {
		if _, bound := c.Get(AudioVoiceContext); bound {
			return false
		}
	}
	if openaiErr == nil {
		return false
	}
	if c != nil && c.Request != nil && c.Request.Context().Err() != nil {
		return false
	}
	if ShouldSkipRetryAfterChannelAffinityFailure(c, openaiErr) {
		return false
	}
	source := RelayErrorSource(openaiErr)
	if source == "channel" {
		return true
	}
	if source == "local" {
		// An explicit return_error rule can opt into normal status-based retry.
		if _, configured := relaycommon.AsParamOverrideReturnError(openaiErr); !configured {
			return false
		}
	}
	if types.IsSkipRetryError(openaiErr) {
		return false
	}
	if retryTimes <= 0 {
		return false
	}
	if _, ok := c.Get("specific_channel_id"); ok {
		return false
	}
	if IsRetryableUpstreamOverloadError(openaiErr) {
		return true
	}
	code := openaiErr.StatusCode
	if code >= 200 && code < 300 {
		return false
	}
	if code < 100 || code > 599 {
		return true
	}
	if IsUpstreamCapabilityError(openaiErr) {
		return c.Writer != nil && !c.Writer.Written()
	}
	if IsUpstreamRequestTooLargeError(openaiErr) && isUpstreamRequestTooLargeBeyondKnownLimit(c, openaiErr) {
		return false
	}
	if IsRetryableSpecialBadRequestError(openaiErr) {
		return true
	}
	if operation_setting.IsAlwaysSkipRetryCode(openaiErr.GetErrorCode()) {
		return false
	}
	return operation_setting.ShouldRetryByStatusCode(code)
}

// IsRetryableUpstreamOverloadError identifies provider-side capacity failures
// that are safe to reroute only before any response content reaches the client.
func IsRetryableUpstreamOverloadError(err *types.NewAPIError) bool {
	if err == nil || types.IsSkipRetryError(err) {
		return false
	}
	oaiErr := err.ToOpenAIError()
	signal := strings.ToLower(strings.Join([]string{
		strings.TrimSpace(oaiErr.Type),
		strings.TrimSpace(fmt.Sprintf("%v", oaiErr.Code)),
		strings.TrimSpace(oaiErr.Message),
		strings.TrimSpace(err.Error()),
	}, " "))
	return strings.Contains(signal, "service_unavailable_error") ||
		strings.Contains(signal, serverOverloadCode) ||
		strings.Contains(signal, serversOverloadedMessage) ||
		strings.Contains(signal, cpuOverloadedMessage)
}

func IsRetryableChatStreamOverload(err *types.NewAPIError) bool {
	return err != nil && !types.IsSkipRetryError(err) && err.PrivateAvailabilityMessage() == "" &&
		isExplicitUpstreamOverload(err, err.ToOpenAIError())
}

// An unset URL selects a provider default, not an explicitly shared proxy.
func channelRetryOrigin(channel *model.Channel) string {
	if channel.BaseURL == nil || strings.TrimSpace(*channel.BaseURL) == "" {
		return ""
	}
	return model.NormalizeChannelBaseURL(channel.GetBaseURL())
}

// IsGatewayFailure includes explicitly mapped upstream statuses and marked
// header timeouts. It describes the failure, not permission to replay it.
func IsGatewayFailure(err *types.NewAPIError) bool {
	if err == nil {
		return false
	}
	isGateway := func(code int) bool {
		return code == http.StatusBadGateway || code == http.StatusServiceUnavailable || code == http.StatusGatewayTimeout
	}
	return err.ResponseHeaderTimeout || isGateway(err.StatusCode) || isGateway(err.UpstreamStatusCode)
}

// IsWrappedUpstreamTimeout recognizes a typed provider timeout without changing
// its HTTP status or granting permission to replay. A message mentioning 504
// can also be a quote from a request and is not evidence on its own.
func IsWrappedUpstreamTimeout(err *types.NewAPIError) bool {
	if err == nil {
		return false
	}
	isTimeout := func(value string) bool {
		return strings.EqualFold(strings.TrimSpace(value), "timeout_error")
	}
	switch detail := err.RelayError.(type) {
	case types.ClaudeError:
		// The native adapter parses errors inside HTTP 200 as ClaudeError.
		// These have no non-2xx UpstreamStatusCode.
		return err.GetErrorType() == types.ErrorTypeClaudeError && isTimeout(detail.Type)
	case types.OpenAIError:
		// RelayErrorHandler preserves the original HTTP status even after
		// channel mapping. Local return_error rules lack this evidence.
		if err.UpstreamStatusCode != http.StatusInternalServerError || err.GetErrorType() != types.ErrorTypeOpenAIError {
			return false
		}
		code, _ := detail.Code.(string)
		return isTimeout(detail.Type) || isTimeout(code)
	}
	return false
}

func ApplyChannelFailureRetryExclusion(param *RetryParam, channel *model.Channel, err *types.NewAPIError) {
	if param == nil || channel == nil {
		return
	}

	if IsGatewayFailure(err) || IsWrappedUpstreamTimeout(err) {
		if origin := channelRetryOrigin(channel); origin != "" {
			if param.AvoidBaseURLs == nil {
				param.AvoidBaseURLs = make(map[string]bool)
			}
			param.AvoidBaseURLs[origin] = true
		}
	}
	ids := []int{channel.Id}
	if shouldExcludeRetryByBaseURL(err) {
		ids = append(ids, retryExclusionIDsByBaseURL(param, channel)...)
	}

	seen := make(map[int]struct{}, len(param.ExcludeChannels))
	for _, id := range param.ExcludeChannels {
		seen[id] = struct{}{}
	}
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		param.ExcludeChannels = append(param.ExcludeChannels, id)
		seen[id] = struct{}{}
	}
}

func retryExclusionIDsByBaseURL(param *RetryParam, channel *model.Channel) []int {
	if param == nil || channel == nil {
		return nil
	}
	baseURL := channel.GetBaseURL()
	if baseURL == "" {
		return nil
	}
	return param.getCachedBaseURLChannelIDs(baseURL, param.AllowedChannels)
}

func shouldExcludeRetryByBaseURL(err *types.NewAPIError) bool {
	return IsUpstreamRequestTooLargeError(err)
}

func isUpstreamRequestTooLargeBeyondKnownLimit(c *gin.Context, err *types.NewAPIError) bool {
	limitBytes := common.GetRequestBodyLimitBytes(c)
	if limitBytes <= 0 {
		return false
	}
	requestLength := int64(0)
	if err != nil && err.Upstream != nil {
		requestLength = err.Upstream.RequestLength
	}
	if requestLength <= 0 && c != nil && c.Request != nil {
		requestLength = c.Request.ContentLength
	}
	return requestLength > limitBytes
}

func IsRetryableSharedUpstreamPoolError(err *types.NewAPIError) bool {
	if err == nil || types.IsSkipRetryError(err) {
		return false
	}
	return IsQuotaRelatedError(err) ||
		IsUpstreamModelTemporaryUnavailableError(err) ||
		IsUpstreamAccountPoolUnavailableError(err) ||
		IsUpstreamRateLimitError(err) ||
		IsCRSMemoryPressureError(err)
}

func IsUpstreamRateLimitError(err *types.NewAPIError) bool {
	if err == nil || types.IsSkipRetryError(err) {
		return false
	}
	if err.StatusCode == http.StatusTooManyRequests || err.UpstreamStatusCode == http.StatusTooManyRequests {
		return true
	}
	lowerMessage := normalizeUpstreamErrorMessage(err)
	return strings.Contains(lowerMessage, "rate limit") ||
		strings.Contains(lowerMessage, "too many requests")
}

func IsUpstreamRequestTooLargeError(err *types.NewAPIError) bool {
	if err == nil || types.IsSkipRetryError(err) {
		return false
	}
	if err.StatusCode == http.StatusRequestEntityTooLarge {
		return true
	}
	lowerMessage := normalizeUpstreamErrorMessage(err)
	return strings.Contains(lowerMessage, "request entity too large") ||
		strings.Contains(lowerMessage, "payload too large") ||
		strings.Contains(lowerMessage, "content too large")
}
