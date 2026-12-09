package controller

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestShouldWriteRelayErrorResponseSkipsErrorAlreadySentInResponsesStream(t *testing.T) {
	t.Parallel()

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	require.True(t, shouldWriteRelayErrorResponse(c))

	common.SetContextKey(c, constant.ContextKeyResponsesStreamErrorWritten, true)
	require.False(t, shouldWriteRelayErrorResponse(c))
}

func TestStreamStallFinalChatErrorHasNoDone(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	c.Writer.WriteHeaderNow()
	writeRelayStreamError(c, types.RelayFormatOpenAI, types.NewOpenAIError(errors.New("timed out"), types.ErrorCodeBadResponseBody, 504), true)
	require.Contains(t, w.Body.String(), `"error"`)
	require.NotContains(t, w.Body.String(), "[DONE]")
}

func TestResponsesFinalErrorUsesFailureEvent(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	c.Header("Content-Type", "text/event-stream")
	c.Writer.WriteHeaderNow()
	writeRelayStreamError(c, types.RelayFormatOpenAIResponses, types.NewErrorWithStatusCode(errors.New("unsupported video input"), types.ErrorCode("unsupported_video_input"), 400), false)
	require.Equal(t, 200, recorder.Code)
	require.Contains(t, recorder.Body.String(), "event: error\n")
	require.Contains(t, recorder.Body.String(), `"code":"unsupported_video_input"`)
	require.Contains(t, recorder.Body.String(), `"type":"error"`)
	require.NotContains(t, recorder.Body.String(), "[DONE]")
	require.NotContains(t, recorder.Body.String(), "response.completed")
}
