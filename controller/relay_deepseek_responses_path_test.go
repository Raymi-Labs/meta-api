package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func deepSeekVersionedOnly(w http.ResponseWriter, path string, body []byte) {
	if path != "/v1/responses" {
		http.Error(w, "POST not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeDeepSeekResponse(w, body, false)
}

func (f *deepSeekRelayFixture) expectPaths(t *testing.T, paths ...string) {
	t.Helper()
	require.Len(t, f.requests, len(paths))
	var first []byte
	for _, path := range paths {
		req := <-f.requests
		require.Equal(t, path, req.path)
		require.Equal(t, "Bearer deepseek-fixture-key", req.auth)
		require.NotContains(t, string(req.body), "stream_options")
		if first == nil {
			first = req.body
		} else {
			require.Equal(t, first, req.body, "retry must use the same final payload")
		}
	}
}

func TestRelayDeepSeekResponsesPath(t *testing.T) {
	for _, stream := range []bool{true, false} {
		t.Run(fmt.Sprintf("stream=%t", stream), func(t *testing.T) {
			var rootReady atomic.Bool
			f := newDeepSeekPathFixture(t, func(w http.ResponseWriter, path string, body []byte) {
				if rootReady.Load() {
					if path == "/responses" {
						writeDeepSeekResponse(w, body, false)
					} else {
						w.WriteHeader(http.StatusMethodNotAllowed)
					}
					return
				}
				deepSeekVersionedOnly(w, path, body)
			})
			f.channel.ModelMapping = common.GetPointer(`{"company-deepseek":"deepseek-flash-max"}`)
			body := fmt.Sprintf(`{"model":"company-deepseek","input":"Reply OK.","stream":%t,"stream_options":{"include_usage":true}}`, stream)
			run := func(paths ...string) {
				t.Helper()
				deepSeekClientOutput(t, f.relay(t, body), stream)
				f.expectPaths(t, paths...)
			}
			run("/responses", "/v1/responses")
			run("/v1/responses")
			f.channel.Id++
			run("/responses", "/v1/responses")
			rootReady.Store(true)
			run("/v1/responses", "/responses")
			run("/responses")
		})
	}
}

func TestRelayDeepSeekResponsesPathFailure(t *testing.T) {
	f := newDeepSeekRelayFixture(t, func(w http.ResponseWriter, _ []byte) {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	})
	const body = `{"model":"deepseek-flash","input":"OK"}`
	for range 2 {
		require.Equal(t, http.StatusMethodNotAllowed, f.relay(t, body).Code)
		f.expectPaths(t, "/responses", "/v1/responses")
	}
	f.channel.BaseURL = common.GetPointer(*f.channel.BaseURL + "/v1/")
	require.Equal(t, http.StatusMethodNotAllowed, f.relay(t, body).Code)
	f.expectPaths(t, "/v1/responses")
}

var deepSeekRPMTestID atomic.Int32

func TestRelayDeepSeekResponsesPathRPM(t *testing.T) {
	f := newDeepSeekPathFixture(t, deepSeekVersionedOnly)
	enableControllerCapacityForTest(t)
	f.channel.Id = 997875 + int(deepSeekRPMTestID.Add(2))
	f.channel.Setting = common.GetPointer(`{"rpm_limit":1,"max_concurrency":1}`)
	require.NoError(t, model.DB.Create(f.channel).Error)
	w := f.relay(t, `{"model":"deepseek-flash","input":"OK"}`)
	require.Equal(t, http.StatusTooManyRequests, w.Code, w.Body.String())
	f.expectPaths(t, "/responses")

	// Both HTTP attempts fit in two RPM slots and share the single in-flight lease.
	f.channel.Id++
	f.channel.Setting = common.GetPointer(`{"rpm_limit":2,"max_concurrency":1}`)
	require.NoError(t, model.DB.Create(f.channel).Error)
	deepSeekClientOutput(t, f.relay(t, `{"model":"deepseek-flash","input":"OK"}`), false)
	f.expectPaths(t, "/responses", "/v1/responses")
	require.False(t, middleware.AcquireChannelRpmForChannel(f.channel, "next-request").Acquired)
}

func TestDeepSeekResponsesPathChannelTest(t *testing.T) {
	f := newDeepSeekPathFixture(t, deepSeekVersionedOnly)
	execution := buildChannelStyleTestExecution(f.channel, "deepseek-flash", string(constant.EndpointTypeOpenAIResponse), common.GetPointer(true))
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, execution.requestPath, nil)
	c.Request.Header.Set("Content-Type", "application/json")
	require.Nil(t, middleware.SetupContextForSelectedChannel(c, f.channel, execution.modelName))
	result := executeChannelStyleTest(c, w, f.channel, execution.modelName, execution.endpointType, execution.request, execution.relayFormat, execution.isStream, testExecutionOptions{isChannelTest: true})
	require.NoError(t, result.localErr)
	require.Nil(t, result.newAPIError)
	require.Equal(t, 15, result.usage.TotalTokens)
	f.expectPaths(t, "/responses", "/v1/responses")
}
