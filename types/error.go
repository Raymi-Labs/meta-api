package types

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
)

type OpenAIError struct {
	Message  string          `json:"message"`
	Type     string          `json:"type"`
	Param    string          `json:"param"`
	Code     any             `json:"code"`
	Metadata json.RawMessage `json:"metadata,omitempty"`
}

type ClaudeError struct {
	Type    string `json:"type,omitempty"`
	Message string `json:"message,omitempty"`
}

type ErrorType string

const (
	ErrorTypeNewAPIError     ErrorType = "new_api_error"
	ErrorTypeOpenAIError     ErrorType = "openai_error"
	ErrorTypeClaudeError     ErrorType = "claude_error"
	ErrorTypeMidjourneyError ErrorType = "midjourney_error"
	ErrorTypeGeminiError     ErrorType = "gemini_error"
	ErrorTypeRerankError     ErrorType = "rerank_error"
	ErrorTypeUpstreamError   ErrorType = "upstream_error"
)

type ErrorCode string

const (
	ErrorCodeInvalidRequest         ErrorCode = "invalid_request"
	ErrorCodeMaxTokensExceeded      ErrorCode = "max_tokens_exceeded"
	ErrorCodeSensitiveWordsDetected ErrorCode = "sensitive_words_detected"
	ErrorCodeViolationFeeGrokCSAM   ErrorCode = "violation_fee.grok.csam"

	// new api error
	ErrorCodeContentSafetyStateUnavailable     ErrorCode = "content_safety_state_unavailable"
	ErrorCodeCountTokenFailed                  ErrorCode = "count_token_failed"
	ErrorCodeModelPriceError                   ErrorCode = "model_price_error"
	ErrorCodeEnterpriseBillingGroupUnavailable ErrorCode = "enterprise_billing_group_unavailable"
	ErrorCodeInvalidApiType                    ErrorCode = "invalid_api_type"
	ErrorCodeJsonMarshalFailed                 ErrorCode = "json_marshal_failed"
	ErrorCodeDoRequestFailed                   ErrorCode = "do_request_failed"
	ErrorCodeRelayPanic                        ErrorCode = "new_api_panic"
	ErrorCodeRetryBudgetExceeded               ErrorCode = "retry_budget_exceeded"
	ErrorCodeLongOutputTimeout                 ErrorCode = "long_output_timeout"
	ErrorCodeClientCanceled                    ErrorCode = "client_canceled"
	ErrorCodeGetChannelFailed                  ErrorCode = "get_channel_failed"
	ErrorCodeGenRelayInfoFailed                ErrorCode = "gen_relay_info_failed"

	// channel error
	ErrorCodeChannelNoAvailableKey        ErrorCode = "channel:no_available_key"
	ErrorCodeChannelParamOverrideInvalid  ErrorCode = "channel:param_override_invalid"
	ErrorCodeChannelHeaderOverrideInvalid ErrorCode = "channel:header_override_invalid"
	ErrorCodeChannelModelMappedError      ErrorCode = "channel:model_mapped_error"
	ErrorCodeChannelAwsClientError        ErrorCode = "channel:aws_client_error"
	ErrorCodeChannelInvalidKey            ErrorCode = "channel:invalid_key"
	ErrorCodeChannelResponseTimeExceeded  ErrorCode = "channel:response_time_exceeded"

	// client request error
	ErrorCodeReadRequestBodyFailed     ErrorCode = "read_request_body_failed"
	ErrorCodeConvertRequestFailed      ErrorCode = "convert_request_failed"
	ErrorCodeAccessDenied              ErrorCode = "access_denied"
	ErrorCodeConversationStateNotFound ErrorCode = "conversation_state_not_found"

	// request error
	ErrorCodeBadRequestBody ErrorCode = "bad_request_body"

	// response error
	ErrorCodeReadResponseBodyFailed ErrorCode = "read_response_body_failed"
	ErrorCodeBadResponseStatusCode  ErrorCode = "bad_response_status_code"
	ErrorCodeBadResponse            ErrorCode = "bad_response"
	ErrorCodeBadResponseBody        ErrorCode = "bad_response_body"
	ErrorCodeEmptyResponse          ErrorCode = "empty_response"
	ErrorCodeAwsInvokeError         ErrorCode = "aws_invoke_error"
	ErrorCodeModelRetired           ErrorCode = "model_retired"
	ErrorCodeModelNotFound          ErrorCode = "model_not_found"
	ErrorCodeNoAvailableChannel     ErrorCode = "no_available_channel"
	ErrorCodePromptBlocked          ErrorCode = "prompt_blocked"
	ErrorCodeClaudeRefusal          ErrorCode = "claude_refusal"

	// sql error
	ErrorCodeQueryDataError  ErrorCode = "query_data_error"
	ErrorCodeUpdateDataError ErrorCode = "update_data_error"

	// quota error
	ErrorCodeInsufficientUserQuota      ErrorCode = "insufficient_user_quota"
	ErrorCodePreConsumeTokenQuotaFailed ErrorCode = "pre_consume_token_quota_failed"
)

type NewAPIError struct {
	Err                error
	RelayError         any
	skipRetry          bool
	recordErrorLog     *bool
	errorType          ErrorType
	errorCode          ErrorCode
	StatusCode         int
	UpstreamStatusCode int
	RetryAfter         time.Duration
	Metadata           json.RawMessage
	Upstream           *UpstreamDiagnostics

	thinkingSignatureRejection bool

	// ResponseHeaderTimeout is local transport evidence, never inferred from an upstream 504.
	ResponseHeaderTimeout bool `json:"-"`
}

// ChatOutputBudget contains only field names. A nil list means it could not be observed.
type ChatOutputBudget struct {
	InboundFields  []string `json:"inbound_fields"`
	OutboundFields []string `json:"outbound_fields"`
	Protocol       string   `json:"protocol"`
	Model          string   `json:"model,omitempty"`
	Passthrough    bool     `json:"passthrough"`
}

type UpstreamDiagnostics struct {
	OutputBudget      *ChatOutputBudget `json:"output_budget,omitempty"`
	RequestID         string            `json:"request_id,omitempty"`
	RequestIDHeader   string            `json:"request_id_header,omitempty"`
	RequestLength     int64             `json:"request_length,omitempty"`
	ResponseLength    int64             `json:"response_length,omitempty"`
	URL               string            `json:"url,omitempty"`
	ConfiguredBaseURL string            `json:"configured_base_url,omitempty"`
}

func (d *UpstreamDiagnostics) IsZero() bool {
	if d == nil {
		return true
	}
	return d.OutputBudget == nil && d.RequestID == "" &&
		d.RequestIDHeader == "" &&
		d.RequestLength <= 0 &&
		d.ResponseLength <= 0 &&
		d.URL == "" &&
		d.ConfiguredBaseURL == ""
}

func (d *UpstreamDiagnostics) LogString() string {
	if d == nil || d.IsZero() {
		return ""
	}
	parts := make([]string, 0, 6)
	if d.RequestID != "" {
		header := d.RequestIDHeader
		if header == "" {
			header = "request_id"
		}
		parts = append(parts, fmt.Sprintf("%s=%s", header, d.RequestID))
	}
	if d.ConfiguredBaseURL != "" {
		parts = append(parts, fmt.Sprintf("upstream_base_url=%s", d.ConfiguredBaseURL))
	}
	if d.URL != "" {
		parts = append(parts, fmt.Sprintf("upstream_url=%s", d.URL))
	}
	if d.RequestLength > 0 {
		parts = append(parts, fmt.Sprintf("upstream_request_length=%d", d.RequestLength))
	}
	if d.ResponseLength > 0 {
		parts = append(parts, fmt.Sprintf("upstream_response_length=%d", d.ResponseLength))
	}
	return strings.Join(parts, ", ")
}

func (e *NewAPIError) UpstreamDiagnosticsLogString() string {
	if e == nil {
		return ""
	}
	return e.Upstream.LogString()
}

// Unwrap enables errors.Is / errors.As to work with NewAPIError by exposing the underlying error.
func (e *NewAPIError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

func (e *NewAPIError) GetErrorCode() ErrorCode {
	if e == nil {
		return ""
	}
	return e.errorCode
}

func (e *NewAPIError) GetErrorType() ErrorType {
	if e == nil {
		return ""
	}
	return e.errorType
}

func (e *NewAPIError) Error() string {
	if e == nil {
		return ""
	}
	if e.Err == nil {
		// fallback message when underlying error is missing
		return string(e.errorCode)
	}
	return e.Err.Error()
}

func (e *NewAPIError) ErrorWithStatusCode() string {
	if e == nil {
		return ""
	}
	msg := e.Error()
	if e.StatusCode == 0 {
		return msg
	}
	if msg == "" {
		return fmt.Sprintf("status_code=%d", e.StatusCode)
	}
	return fmt.Sprintf("status_code=%d, %s", e.StatusCode, msg)
}

func (e *NewAPIError) MaskSensitiveError() string {
	if e == nil {
		return ""
	}
	if e.Err == nil {
		return string(e.errorCode)
	}
	errStr := e.Err.Error()
	if e.errorCode == ErrorCodeCountTokenFailed {
		return errStr
	}
	return common.MaskSensitiveInfo(errStr)
}

func (e *NewAPIError) MaskSensitiveErrorWithStatusCode() string {
	if e == nil {
		return ""
	}
	msg := e.MaskSensitiveError()
	if e.StatusCode == 0 {
		return msg
	}
	if msg == "" {
		return fmt.Sprintf("status_code=%d", e.StatusCode)
	}
	return fmt.Sprintf("status_code=%d, %s", e.StatusCode, msg)
}

// errorWithMessage changes presentation without discarding authoritative causes.
// Final-result observers still need errors.Is/As after request-ID decoration.
type errorWithMessage struct {
	message string
	cause   error
}

func (e *errorWithMessage) Error() string { return e.message }
func (e *errorWithMessage) Unwrap() error { return e.cause }

func (e *NewAPIError) SetMessage(message string) {
	cause := e.Err
	if previous, ok := cause.(*errorWithMessage); ok {
		cause = previous.cause
	}
	e.Err = &errorWithMessage{message: message, cause: cause}
}

func (e *NewAPIError) ToOpenAIError() OpenAIError {
	if e == nil {
		return OpenAIError{Type: string(ErrorTypeNewAPIError), Message: http.StatusText(http.StatusInternalServerError)}
	}
	var result OpenAIError
	switch e.errorType {
	case ErrorTypeOpenAIError:
		if openAIError, ok := e.RelayError.(OpenAIError); ok {
			result = openAIError
		}
	case ErrorTypeClaudeError:
		if claudeError, ok := e.RelayError.(ClaudeError); ok {
			result = OpenAIError{
				Message: e.Error(),
				Type:    claudeError.Type,
				Param:   "",
				Code:    e.errorCode,
			}
		}
	default:
		result = OpenAIError{
			Message: e.Error(),
			Type:    string(e.errorType),
			Param:   "",
			Code:    e.errorCode,
		}
	}
	if param := e.OutputTokenParamError(); param != nil {
		result.Type = "invalid_request_error"
		result.Param = param.Param
	}
	if e.errorCode != ErrorCodeCountTokenFailed {
		result.Message = common.MaskSensitiveInfo(result.Message)
	}
	if result.Message == "" {
		result.Message = string(e.errorType)
	}
	return result
}

// claudeStandardErrorTypes are the Anthropic Messages API error types. Once a
// stream has committed HTTP 200, clients and downstream relays can only classify
// an SSE error event by this field; anything else ("<nil>", placeholders,
// provider codes) is commonly treated as a 500.
var claudeStandardErrorTypes = map[string]struct{}{
	"invalid_request_error": {},
	"authentication_error":  {},
	"permission_error":      {},
	"not_found_error":       {},
	"request_too_large":     {},
	"rate_limit_error":      {},
	"api_error":             {},
	"overloaded_error":      {},
}

func standardClaudeErrorType(value string) (string, bool) {
	normalized := strings.ToLower(strings.TrimSpace(value))
	_, ok := claudeStandardErrorTypes[normalized]
	return normalized, ok
}

// ClaudeErrorTypeForStatus derives one of the 8 standard Anthropic error types
// from an HTTP status code. Unlisted 4xx stay client errors; anything else is a
// server error, so a real upstream 5xx is never reported as a 4xx.
func ClaudeErrorTypeForStatus(statusCode int) string {
	return claudeErrorTypeForStatus(statusCode)
}

// claudeErrorTypeForStatus derives a standard type from the status this error is
// (or would be) returned with. Unlisted 4xx stay client errors; anything else
// is a server error, so a real upstream 5xx is never reported as a 4xx.
func claudeErrorTypeForStatus(statusCode int) string {
	switch statusCode {
	case http.StatusBadRequest:
		return "invalid_request_error"
	case http.StatusUnauthorized:
		return "authentication_error"
	case http.StatusForbidden:
		return "permission_error"
	case http.StatusNotFound:
		return "not_found_error"
	case http.StatusRequestEntityTooLarge:
		return "request_too_large"
	case http.StatusTooManyRequests:
		return "rate_limit_error"
	case 529:
		return "overloaded_error"
	}
	if statusCode >= 400 && statusCode < 500 {
		return "invalid_request_error"
	}
	return "api_error"
}

// upstreamClaudeErrorType returns the first standard candidate (e.g. an
// Anthropic body parsed as a generic error carries type but a nil code), and
// otherwise maps the HTTP status. Placeholders such as "upstream_error" and
// provider-specific types are never forwarded. On a 5xx only server types are
// accepted: a 4xx type in the body would make clients treat a service fault as
// their own request error.
func upstreamClaudeErrorType(statusCode int, candidates ...string) string {
	for _, candidate := range candidates {
		errorType, ok := standardClaudeErrorType(candidate)
		if !ok {
			continue
		}
		if statusCode >= http.StatusInternalServerError && errorType != "api_error" && errorType != "overloaded_error" {
			continue
		}
		return errorType
	}
	return claudeErrorTypeForStatus(statusCode)
}

func claudeErrorTypeFromOpenAI(openAIError OpenAIError, statusCode int) string {
	var code string
	switch value := openAIError.Code.(type) {
	case string:
		code = value
	case ErrorCode:
		code = string(value)
	}
	// The gateway's body limit is stored in the OpenAI shape for all protocols.
	if statusCode == http.StatusRequestEntityTooLarge && code == "request_body_too_large" {
		return claudeErrorTypeForStatus(statusCode)
	}
	return upstreamClaudeErrorType(statusCode, openAIError.Type, code)
}

func (e *NewAPIError) ToClaudeError() ClaudeError {
	if e == nil {
		return ClaudeError{Type: "api_error", Message: http.StatusText(http.StatusInternalServerError)}
	}
	var result ClaudeError
	switch e.errorType {
	case ErrorTypeOpenAIError:
		result.Message = e.Error()
		if openAIError, ok := e.RelayError.(OpenAIError); ok {
			result.Type = claudeErrorTypeFromOpenAI(openAIError, e.StatusCode)
		}
	case ErrorTypeClaudeError:
		if claudeError, ok := e.RelayError.(ClaudeError); ok {
			// Copy only: RelayError keeps the raw type for ToOpenAIError and logs.
			result = claudeError
			result.Type = upstreamClaudeErrorType(e.StatusCode, claudeError.Type)
		}
	default:
		// Normalize local gateway errors to Anthropic's 8 standard error types
		// while preserving internal errorType/errorCode and ToOpenAIError().
		result = ClaudeError{
			Message: e.Error(),
			Type:    upstreamClaudeErrorType(e.StatusCode, string(e.errorCode), string(e.errorType)),
		}
	}
	if trimmed := strings.TrimSpace(result.Type); trimmed == "" || strings.EqualFold(trimmed, "<nil>") {
		result.Type = claudeErrorTypeForStatus(e.StatusCode)
	}
	if e.errorCode != ErrorCodeCountTokenFailed {
		result.Message = common.MaskSensitiveInfo(result.Message)
	}
	if strings.TrimSpace(result.Message) == "" {
		result.Message = result.Type
	}
	return result
}

type NewAPIErrorOptions func(*NewAPIError)

func NewError(err error, errorCode ErrorCode, ops ...NewAPIErrorOptions) *NewAPIError {
	var newErr *NewAPIError
	// 保留深层传递的 new err
	if errors.As(err, &newErr) {
		for _, op := range ops {
			op(newErr)
		}
		return newErr
	}
	e := &NewAPIError{
		Err:        err,
		RelayError: nil,
		errorType:  ErrorTypeNewAPIError,
		StatusCode: http.StatusInternalServerError,
		errorCode:  errorCode,
	}
	for _, op := range ops {
		op(e)
	}
	return e
}

func NewOpenAIError(err error, errorCode ErrorCode, statusCode int, ops ...NewAPIErrorOptions) *NewAPIError {
	var newErr *NewAPIError
	// 保留深层传递的 new err
	if errors.As(err, &newErr) {
		if newErr.RelayError == nil {
			openaiError := OpenAIError{
				Message: newErr.Error(),
				Type:    string(errorCode),
				Code:    errorCode,
			}
			newErr.RelayError = openaiError
		}
		for _, op := range ops {
			op(newErr)
		}
		return newErr
	}
	openaiError := OpenAIError{
		Message: err.Error(),
		Type:    string(errorCode),
		Code:    errorCode,
	}
	return WithOpenAIError(openaiError, statusCode, ops...)
}

func InitOpenAIError(errorCode ErrorCode, statusCode int, ops ...NewAPIErrorOptions) *NewAPIError {
	openaiError := OpenAIError{
		Type: string(errorCode),
		Code: errorCode,
	}
	return WithOpenAIError(openaiError, statusCode, ops...)
}

func NewErrorWithStatusCode(err error, errorCode ErrorCode, statusCode int, ops ...NewAPIErrorOptions) *NewAPIError {
	e := &NewAPIError{
		Err: err,
		RelayError: OpenAIError{
			Message: err.Error(),
			Type:    string(errorCode),
		},
		errorType:  ErrorTypeNewAPIError,
		StatusCode: statusCode,
		errorCode:  errorCode,
	}
	for _, op := range ops {
		op(e)
	}

	return e
}

func WithOpenAIError(openAIError OpenAIError, statusCode int, ops ...NewAPIErrorOptions) *NewAPIError {
	code, ok := openAIError.Code.(string)
	if !ok {
		if openAIError.Code != nil {
			code = fmt.Sprintf("%v", openAIError.Code)
		} else {
			code = "unknown_error"
		}
	}
	if openAIError.Type == "" {
		openAIError.Type = "upstream_error"
	}
	e := &NewAPIError{
		RelayError: openAIError,
		errorType:  ErrorTypeOpenAIError,
		StatusCode: statusCode,
		Err:        errors.New(openAIError.Message),
		errorCode:  ErrorCode(code),
	}
	// OpenRouter
	if len(openAIError.Metadata) > 0 {
		openAIError.Message = fmt.Sprintf("%s (%s)", openAIError.Message, openAIError.Metadata)
		e.Metadata = openAIError.Metadata
		e.RelayError = openAIError
		e.Err = errors.New(openAIError.Message)
	}
	for _, op := range ops {
		op(e)
	}
	return e
}

func WithClaudeError(claudeError ClaudeError, statusCode int, ops ...NewAPIErrorOptions) *NewAPIError {
	if claudeError.Type == "" {
		claudeError.Type = "upstream_error"
	}
	e := &NewAPIError{
		RelayError: claudeError,
		errorType:  ErrorTypeClaudeError,
		StatusCode: statusCode,
		Err:        errors.New(claudeError.Message),
		errorCode:  ErrorCode(claudeError.Type),
	}
	for _, op := range ops {
		op(e)
	}
	return e
}

func IsChannelError(err *NewAPIError) bool {
	if err == nil {
		return false
	}
	return strings.HasPrefix(string(err.errorCode), "channel:")
}

func IsSkipRetryError(err *NewAPIError) bool {
	if err == nil {
		return false
	}

	return err.skipRetry
}

func ErrOptionWithSkipRetry() NewAPIErrorOptions {
	return func(e *NewAPIError) {
		e.skipRetry = true
	}
}

// ErrOptionWithInternalErrorCode changes gateway classification without
// replacing the structured upstream error returned to the client.
func ErrOptionWithInternalErrorCode(errorCode ErrorCode) NewAPIErrorOptions {
	return func(e *NewAPIError) {
		e.errorCode = errorCode
	}
}

func ErrOptionWithNoRecordErrorLog() NewAPIErrorOptions {
	return func(e *NewAPIError) {
		e.recordErrorLog = common.GetPointer(false)
	}
}

func ErrOptionWithHideErrMsg(replaceStr string) NewAPIErrorOptions {
	return func(e *NewAPIError) {
		if common.DebugEnabled {
			fmt.Printf("ErrOptionWithHideErrMsg: %s, origin error: %s", replaceStr, e.Err)
		}
		e.Err = errors.New(replaceStr)
	}
}

func IsRecordErrorLog(e *NewAPIError) bool {
	if e == nil {
		return false
	}
	if e.recordErrorLog == nil {
		// default to true if not set
		return true
	}
	return *e.recordErrorLog
}
