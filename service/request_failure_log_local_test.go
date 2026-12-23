package service

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestFinalFailureLocalDataBeforeAttempt(t *testing.T) {
	const connectionError = "Error 1040: Too many connections"
	for _, tc := range []struct {
		code       types.ErrorCode
		model      string
		channel    int
		httpStatus int
		raw        string
	}{
		{types.ErrorCodeContentSafetyStateUnavailable, "claude-opus-5", 19, 500, connectionError},
		{types.ErrorCodeQueryDataError, "gemini-3-pro", 19, 200, connectionError},
		{types.ErrorCodeUpdateDataError, "gpt-5", 0, 500, connectionError},
		{types.ErrorCodeUpdateDataError, "gpt-5", 19, 500, "Lock wait timeout exceeded"},
	} {
		t.Run(string(tc.code), func(t *testing.T) {
			c := failureLogContext(t)
			c.Set("channel_id", tc.channel)
			c.Set("original_model", tc.model)
			if tc.httpStatus == 200 {
				c.Header("Content-Type", "text/event-stream")
				c.Writer.WriteHeaderNow()
			} else {
				c.Writer.WriteHeader(tc.httpStatus)
			}
			err := types.NewErrorWithStatusCode(errors.New(tc.raw), tc.code, 500)
			fields := finalFailureFields(t, c, err)
			require.Equal(t, "local_error", fields["failure_category"])
			require.Equal(t, "service", fields["failure_class"])
			require.Equal(t, string(tc.code), fields["error_code"])
			require.Equal(t, "错误：服务器内部错误，请联系管理员！", fields["failure_reason"])
			admin := fields["admin_info"].(map[string]any)
			require.Equal(t, tc.channel, c.GetInt("channel_id"))
			if tc.channel > 0 {
				require.EqualValues(t, tc.channel, admin["preselected_channel_id"])
			} else {
				require.NotContains(t, admin, "preselected_channel_id")
			}

			filter := model.AdminLogQueryFilters{LogType: model.LogTypeError, RequestID: c.GetString(common.RequestIdKey)}
			rows, total, readErr := model.GetAllLogsFiltered(c.Request.Context(), filter, 0, 10)
			require.NoError(t, readErr)
			require.EqualValues(t, 1, total)
			require.Len(t, rows, 1)
			require.Zero(t, rows[0].ChannelId)
			filter.Channel = 19
			_, total, readErr = model.GetAllLogsFiltered(c.Request.Context(), filter, 0, 10)
			require.NoError(t, readErr)
			require.Zero(t, total)

			public, readErr := model.GetLogByTokenId(c.GetInt("token_id"))
			require.NoError(t, readErr)
			require.Len(t, public, 1)
			require.Equal(t, fields["failure_reason"], public[0].Content)
			require.NotContains(t, public[0].Other, tc.raw)
			require.NotContains(t, public[0].Other, "admin_info")
			require.NotContains(t, public[0].Other, "preselected_channel_id")
			view, parseErr := common.StrToMap(public[0].Other)
			require.NoError(t, parseErr)
			require.Equal(t, "local_error", view["error_code"])
			require.Equal(t, "local_error", view["failure_category"])
			require.Equal(t, fields["failure_hint"], view["failure_hint"])
		})
	}
}

func TestFinalFailureLocalDataRequiresUnattemptedLocalSource(t *testing.T) {
	const code = types.ErrorCodeQueryDataError
	local := func() *types.NewAPIError { return types.NewError(errors.New("data unavailable"), code) }
	provider := types.WithOpenAIError(types.OpenAIError{Code: string(code), Message: "data unavailable"}, 500)
	for _, tc := range []struct {
		name    string
		err     *types.NewAPIError
		prepare func(*gin.Context, *types.NewAPIError)
		want    string
	}{
		{"same provider code", provider, nil, "upstream_error"},
		{"wrapped provider error", types.NewErrorWithStatusCode(provider, code, 500), nil, "upstream_error"},
		{"provider status", local(), func(_ *gin.Context, e *types.NewAPIError) { e.UpstreamStatusCode = 500 }, "upstream_error"},
		{"header timeout", types.NewError(errors.New("header timeout"), code), func(_ *gin.Context, e *types.NewAPIError) { e.ResponseHeaderTimeout = true }, "timeout"},
		{"response details", local(), func(_ *gin.Context, e *types.NewAPIError) {
			e.Upstream = &types.UpstreamDiagnostics{RequestID: "response"}
		}, "upstream_error"},
		{"previous response", local(), func(c *gin.Context, _ *types.NewAPIError) {
			RecordUpstreamRequestID(c, http.Header{"X-Request-Id": {"response"}})
		}, "upstream_error"},
		{"used channel", local(), func(c *gin.Context, _ *types.NewAPIError) { c.Set("use_channel", []string{"19"}) }, "upstream_error"},
		{"previous attempt", local(), func(c *gin.Context, _ *types.NewAPIError) {
			AppendRequestFailureAttempt(c, *types.NewChannelError(18, 1, "fixture", false, "", false), provider)
		}, "upstream_error"},
		{"other status", types.NewErrorWithStatusCode(errors.New("data unavailable"), code, 503), nil, "unavailable"},
		{"transport", types.NewError(errors.New("data unavailable"), types.ErrorCodeDoRequestFailed), nil, "upstream_error"},
		{"canceled", types.NewError(context.Canceled, code), nil, "client_canceled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := failureLogContext(t)
			if tc.prepare != nil {
				tc.prepare(c, tc.err)
			}
			c.Writer.WriteHeader(tc.err.StatusCode)
			fields := finalFailureFields(t, c, tc.err)
			require.Equal(t, tc.want, fields["failure_category"])
			require.NotContains(t, fields["admin_info"], "preselected_channel_id")
			var row model.Log
			require.NoError(t, model.LOG_DB.Where("request_id = ?", c.GetString(common.RequestIdKey)).First(&row).Error)
			require.Equal(t, 19, row.ChannelId)
		})
	}
}
