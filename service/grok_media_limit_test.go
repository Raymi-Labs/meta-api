package service

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/types"
	"github.com/alicebob/miniredis/v2"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/require"
)

func TestGrokMediaLimits(t *testing.T) {
	useLocalRateLimitCooldown(t)
	resetChannelModelCircuitForTest()
	t.Cleanup(resetChannelModelCircuitForTest)
	server := miniredis.RunT(t)
	common.RedisEnabled = true
	common.RDB = redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = common.RDB.Close() })
	for i, pair := range [][2]string{
		{"grok-imagine-video", "grok-imagine-image"},
		{"grok-imagine-image", "grok-imagine-video"},
		{"grok-2-image-1212", "grok-imagine-video"},
		{"grok-imagine-image-pro", "grok-imagine-video"},
		{"grok-imagine-video-1.5", "grok-imagine-video"},
	} {
		target, other := pair[0], pair[1]
		ch := &model.Channel{Id: 97000 + i, Status: common.ChannelStatusEnabled, Type: constant.ChannelTypeXai, ModelMapping: common.GetPointer(`{"alias":"` + target + `"}`)}
		ch.ChannelInfo.IsMultiKey = i == 1
		msg := `{"code":"resource-exhausted","error":"Too many requests for team team-1 and model ` + target + `. Your team's rate limit is 0/0."}`
		api := types.NewOpenAIError(errors.New(msg), types.ErrorCodeBadResponseStatusCode, 429)
		api.UpstreamStatusCode = 429
		api.RetryAfter = 3 * time.Minute
		ttl, scoped := RecordModelOrChannelRateLimit(nil, ch, "alias", api)
		require.True(t, scoped)
		require.Greater(t, ttl, 2*time.Minute)
		require.True(t, IsChannelModelCircuitOpen(ch, "alias"))
		require.True(t, IsChannelModelCircuitOpen(ch, target))
		require.False(t, IsChannelModelCircuitOpen(ch, other))
		require.False(t, IsChannelUnavailableForRequest(ch))
		require.False(t, IsChannelModelCircuitOpen(&model.Channel{Id: 98000 + i}, target))
		api.RetryAfter = time.Second
		_, scoped = RecordModelOrChannelRateLimit(nil, ch, target, api)
		require.True(t, scoped)
		key := channelModelCircuitKey(ch.Id, target)
		require.Greater(t, server.TTL(key), 2*time.Minute)
		require.Greater(t, time.Until(channelModelLocalCircuit[key]), 2*time.Minute)
		resetChannelModelCircuitForTest()
		require.True(t, IsChannelModelCircuitOpen(ch, target))
		server.FastForward(4 * time.Minute)
		require.False(t, IsChannelModelCircuitOpen(ch, target))
	}
}

func TestGrokMediaLimitBoundaries(t *testing.T) {
	useLocalRateLimitCooldown(t)
	resetChannelModelCircuitForTest()
	t.Cleanup(resetChannelModelCircuitForTest)
	msg := "Too many requests for team test and model grok-imagine-video."
	for i, tc := range []struct {
		kind, status int
		name, msg    string
	}{
		{constant.ChannelTypeXai, 429, "grok-imagine-video", "Too many requests for team test"},
		{constant.ChannelTypeOpenAI, 429, "grok-imagine-video", msg},
		{constant.ChannelTypeXai, 429, "grok-imagine-image", msg},
		{constant.ChannelTypeXai, 403, "grok-imagine-video", msg},
		{constant.ChannelTypeXai, 429, "grok-imagine-video", msg + "5"},
	} {
		ch := &model.Channel{Type: tc.kind, Id: 99000 + i}
		api := types.NewOpenAIError(errors.New(tc.msg), types.ErrorCodeBadResponseStatusCode, tc.status)
		_, scoped := RecordModelOrChannelRateLimit(nil, ch, tc.name, api)
		require.False(t, scoped)
		if tc.status == http.StatusTooManyRequests {
			require.True(t, IsChannelRateLimitCoolingDown(ch))
		}
	}
}

func TestGrokMediaImageErrorHandler(t *testing.T) {
	useLocalRateLimitCooldown(t)
	resetChannelModelCircuitForTest()
	t.Cleanup(resetChannelModelCircuitForTest)
	ch := &model.Channel{Type: constant.ChannelTypeXai, Id: 97005, Status: common.ChannelStatusEnabled}
	for _, showBody := range []bool{true, false} {
		resp := &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"150"}}, Body: io.NopCloser(strings.NewReader(`{"code":"resource-exhausted","error":"Too many requests for team test and model grok-imagine-image. Your team's rate limit is 0/0."}`))}
		api := RelayErrorHandler(t.Context(), resp, showBody)
		ttl, limited := RecordModelOrChannelRateLimit(nil, ch, "grok-imagine-image", api)
		require.True(t, limited)
		require.Equal(t, 150*time.Second, ttl)
		require.True(t, IsChannelModelCircuitOpen(ch, "grok-imagine-image"))
		require.False(t, IsChannelModelCircuitOpen(ch, "grok-imagine-video"))
		require.False(t, IsChannelUnavailableForRequest(ch))
	}
}

const grokVideoMessage = "Too many requests for team test-123 and model grok-imagine-video. Your team's rate limit is 0/0."

func TestGrokMediaCurrentEvidenceOnly(t *testing.T) {
	useLocalRateLimitCooldown(t)
	resetChannelModelCircuitForTest()
	t.Cleanup(resetChannelModelCircuitForTest)
	for _, body := range []string{
		`{"error":{"message":"` + grokVideoMessage + `"}}`,
		`{"message":"` + grokVideoMessage + `"}`,
		`bad response status code 429, body: {"error":"` + grokVideoMessage + `"}`,
	} {
		require.Equal(t, "grok-imagine-video", grokMediaLimitModel(body))
	}
	for i, body := range []string{
		`bad response status code 429, message: account limit, body: {"error":"` + grokVideoMessage + `"}`,
		`{"error":"account-wide rate limit","previous_error":"` + grokVideoMessage + `"}`,
		`{"error":{"message":"account-wide rate limit","details":"` + grokVideoMessage + `"}}`,
		`{"message":"account-wide rate limit","error":"` + grokVideoMessage + `"}`,
		`{"error":"account-wide rate limit","previous_error":"` + grokVideoMessage,
		"account throttled; last error: " + grokVideoMessage,
		`bad response status code 429, message: account limit, body: {"previous_error":"` + grokVideoMessage + `"}`,
	} {
		ch := &model.Channel{Id: 98100 + i, Status: common.ChannelStatusEnabled, Type: constant.ChannelTypeXai, Models: "grok-imagine-video,grok-imagine-image"}
		api := types.NewOpenAIError(errors.New(body), types.ErrorCodeBadResponseStatusCode, 429)
		_, limited := RecordModelOrChannelRateLimit(nil, ch, "grok-imagine-video", api)
		require.False(t, limited, body)
		require.True(t, IsChannelRateLimitCoolingDown(ch))
	}
}

type grokPollFixture struct {
	mockAdaptor
	body  string
	calls int
}

func (a *grokPollFixture) FetchTask(string, string, map[string]any, string) (*http.Response, error) {
	a.calls++
	return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"90"}}, Body: io.NopCloser(strings.NewReader(a.body))}, nil
}

func TestGrokMediaPollIsolation(t *testing.T) {
	useLocalRateLimitCooldown(t)
	resetChannelModelCircuitForTest()
	t.Cleanup(resetChannelModelCircuitForTest)
	ch := &model.Channel{Id: 98201, Status: common.ChannelStatusEnabled, Type: constant.ChannelTypeXai, Models: "grok-imagine-video,grok-imagine-image"}
	task := &model.Task{TaskID: "poll-fixture", ChannelId: ch.Id, Status: model.TaskStatusInProgress}
	task.Properties.UpstreamModelName = "grok-imagine-video"
	tasks := map[string]*model.Task{task.TaskID: task}
	adaptor := &grokPollFixture{body: `{"code":"resource-exhausted","error":"` + grokVideoMessage + `"}`}
	poll := func() error { return updateVideoSingleTask(t.Context(), adaptor, ch, task.TaskID, tasks) }
	// A rejected submission must not pause polling of an accepted job.
	extendModelRateLimit(ch.Id, task.Properties.UpstreamModelName, time.Minute)
	require.ErrorContains(t, poll(), "429")
	require.False(t, IsChannelUnavailableForRequest(ch))
	require.False(t, IsChannelModelCircuitOpen(ch, "grok-imagine-image"))
	require.True(t, IsChannelModelCircuitOpen(ch, "grok-imagine-video"))
	require.Greater(t, time.Until(channelModelLocalCircuit[channelModelCircuitKey(ch.Id, "grok-imagine-video")]), 89*time.Second)
	require.NoError(t, poll())
	require.Equal(t, 1, adaptor.calls)
	require.Equal(t, model.TaskStatus(model.TaskStatusInProgress), task.Status)
}

func TestGrokMediaPollUncertainScope(t *testing.T) {
	useLocalRateLimitCooldown(t)
	resetChannelModelCircuitForTest()
	t.Cleanup(resetChannelModelCircuitForTest)
	for i, body := range []string{
		`{"error":"account-wide rate limit"}`,
		`{"error":"Too many requests for team test and model grok-imagine-image."}`,
		`{"error":"` + grokVideoMessage + `"`,
		grokVideoMessage + strings.Repeat(" ", 16<<10),
	} {
		ch := &model.Channel{Id: 98300 + i, Type: constant.ChannelTypeXai}
		resp := &http.Response{StatusCode: 429, Body: io.NopCloser(strings.NewReader(body))}
		recordPollingLimit(t.Context(), ch, resp, "grok-imagine-video")
		require.True(t, IsChannelRateLimitCoolingDown(ch))
		require.False(t, IsChannelModelCircuitOpen(ch, "grok-imagine-video"))
	}
}
