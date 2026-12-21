package controller

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

const videoRPMFailure = `{"code":"resource-exhausted","error":"Too many requests for team example and model grok-imagine-video. Your team's rate limit is 0/0."}`

// Model cooldowns outlive the fixture DB, including across go test -count runs.
var grokTestSequence atomic.Int32

func grokFixture(t *testing.T) *model.Channel {
	id := 890200 + int(grokTestSequence.Add(1))
	t.Helper()
	setupChannelSearchControllerTestDB(t)
	old := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	db, err := model.DB.DB()
	require.NoError(t, err)
	t.Cleanup(func() {
		common.MemoryCacheEnabled = old
		_ = db.Close()
	})
	return &model.Channel{
		Id: id, Type: constant.ChannelTypeXai, Key: "fixture", Name: "mixed", Group: "default",
		Status: common.ChannelStatusEnabled, AutoBan: common.GetPointer(1),
		TestModel: common.GetPointer("grok-imagine-video"), Models: "grok-imagine-image,grok-imagine-video",
	}
}

func assertGrokImageOnly(t *testing.T, ch *model.Channel) {
	t.Helper()
	for _, name := range ch.GetModels() {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		path := "/v1/images/generations"
		if name == "grok-imagine-video" {
			path = "/v1/videos"
		}
		c.Request = httptest.NewRequest(http.MethodPost, path, nil)
		got, _, err := service.CacheGetRandomSatisfiedChannel(&service.RetryParam{Ctx: c, TokenGroup: ch.Group, ModelName: name, Retry: common.GetPointer(0)})
		require.NoError(t, err)
		if name == "grok-imagine-image" {
			require.NotNil(t, got)
			require.Equal(t, ch.Id, got.Id)
		} else {
			require.Nil(t, got)
		}
	}
}

func TestGrokMediaPendingRecovery(t *testing.T) {
	ch := grokFixture(t)
	ch.SetOtherInfo(map[string]any{"preserve": "unchanged"})
	ch.SetPendingDisable(time.Now().Unix()-3600, "status_code=429, "+videoRPMFailure)
	require.NoError(t, ch.Insert())
	require.True(t, service.IsChannelUnavailableForRequest(ch))
	require.True(t, channelVideoTest(ch, channelTestModel(ch, ""), ""))
	common.MemoryCacheEnabled = true
	model.InitChannelCache()
	before, err := model.CacheGetChannel(ch.Id)
	require.NoError(t, err)
	processPendingDisableChannels()
	require.True(t, before.HasPendingDisable())
	cached, err := model.CacheGetChannel(ch.Id)
	require.NoError(t, err)
	require.False(t, cached.HasPendingDisable())
	assertGrokImageOnly(t, ch)
	common.MemoryCacheEnabled = false
	dbCh, err := model.GetChannelById(ch.Id, true)
	require.NoError(t, err)
	require.False(t, dbCh.HasPendingDisable())
	require.Equal(t, "unchanged", dbCh.GetOtherInfo()["preserve"])
	require.Equal(t, common.ChannelStatusEnabled, dbCh.Status)
	require.Equal(t, ch.Key, dbCh.Key)
	assertGrokImageOnly(t, ch)
}

func TestGrokMediaPendingKeyRecovery(t *testing.T) {
	ch := grokFixture(t)
	ch.Key = "fixture0\nfixture1"
	ch.ChannelInfo.IsMultiKey = true
	ch.ChannelInfo.MultiKeySize = 2
	ch.SetPendingDisableKey(0, time.Now().Unix()-10, "status_code=429, "+videoRPMFailure)
	ch.SetPendingDisableKey(1, time.Now().Unix()-10, "status_code=401, invalid key")
	require.NoError(t, ch.Insert())
	confirmMultiKeyPendingDisable(ch, 0)
	current, err := model.GetChannelById(ch.Id, true)
	require.NoError(t, err)
	require.False(t, current.HasPendingDisableKey(0))
	require.True(t, current.HasPendingDisableKey(1))
	require.Equal(t, "status_code=401, invalid key", current.GetPendingDisableKeyReason(1))
	require.Equal(t, ch.Key, current.Key)
}

func TestGrokMediaPendingBoundaries(t *testing.T) {
	ch := grokFixture(t)
	now := time.Now().Unix()
	const reason = "status_code=429, " + videoRPMFailure
	for _, tc := range []struct {
		status int
		until  int64
		reason string
	}{
		{common.ChannelStatusEnabled, now + 1, reason},
		{common.ChannelStatusManuallyDisabled, now, reason},
		{common.ChannelStatusAutoDisabled, now, reason},
		{common.ChannelStatusEnabled, now, "status_code=401, " + videoRPMFailure},
		{common.ChannelStatusEnabled, now, "status_code=429, team limit"},
	} {
		ch.Status = tc.status
		ch.SetPendingDisable(tc.until, tc.reason)
		handled, err := service.ExpireGrokMediaPending(ch, -1, now)
		require.NoError(t, err)
		require.False(t, handled)
	}
	ch.Status = common.ChannelStatusEnabled
	ch.SetPendingDisable(now-1, reason)
	require.NoError(t, ch.Insert())
	fresh, err := model.GetChannelById(ch.Id, true)
	require.NoError(t, err)
	fresh.SetPendingDisable(now+500, "status_code=401, invalid key")
	require.NoError(t, fresh.SaveWithoutKey())
	confirmSingleChannelPendingDisable(ch)
	got, err := model.GetChannelById(ch.Id, true)
	require.NoError(t, err)
	require.Equal(t, fresh.GetPendingDisableReason(), got.GetPendingDisableReason())
	require.Equal(t, fresh.GetPendingDisableUntil(), got.GetPendingDisableUntil())
	require.False(t, service.IsChannelModelCircuitOpen(ch, "grok-imagine-video"))
}

func TestGrokMediaSubmissionLimitDoesNotDisable(t *testing.T) {
	ch := grokFixture(t)
	require.NoError(t, ch.Insert())
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", nil)
	apiErr := types.NewOpenAIError(errors.New(videoRPMFailure), types.ErrorCodeBadResponseStatusCode, 429)
	apiErr.UpstreamStatusCode = 429
	oldLogging := constant.ErrorLogEnabled
	constant.ErrorLogEnabled = true
	t.Cleanup(func() { constant.ErrorLogEnabled = oldLogging })
	for range 2 {
		_, limited := service.RecordModelOrChannelRateLimit(c, ch, "grok-imagine-video", apiErr)
		require.True(t, limited)
		processRelayChannelError(c, ch, apiErr, limited)
	}
	attempts, ok := c.Get("request_failure_attempts")
	require.True(t, ok)
	require.Len(t, attempts, 2)
	assertGrokImageOnly(t, ch)
	current, err := model.GetChannelById(ch.Id, true)
	require.NoError(t, err)
	require.False(t, current.HasPendingDisable())
	require.Equal(t, common.ChannelStatusEnabled, current.Status)
}

func TestGrokMediaPendingIgnoresPreviousError(t *testing.T) {
	ch := grokFixture(t)
	ch.SetPendingDisable(1, `status_code=429, {"error":"account-wide rate limit","previous_error":"Too many requests for team test and model grok-imagine-video."}`)
	require.NoError(t, ch.Insert())
	handled, err := service.ExpireGrokMediaPending(ch, -1, time.Now().Unix())
	require.NoError(t, err)
	got, err := model.GetChannelById(ch.Id, true)
	require.NoError(t, err)
	require.True(t, got.HasPendingDisable())
	require.False(t, handled)
}

func TestGrokMediaDownloadDoesNotCoolChannel(t *testing.T) {
	ch := grokFixture(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Task{}))
	require.NoError(t, ch.Insert())
	service.InitHttpClient()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "72")
		w.WriteHeader(429)
		_, _ = w.Write([]byte(videoRPMFailure))
	}))
	defer server.Close()
	task := &model.Task{TaskID: "grok-download", UserId: 42, ChannelId: ch.Id, Status: model.TaskStatusSuccess, PrivateData: model.TaskPrivateData{ResultURL: server.URL + "/media"}}
	require.NoError(t, model.DB.Create(task).Error)
	c, w := videoTestContext()
	c.Params = gin.Params{{Key: "task_id", Value: task.TaskID}}
	VideoProxy(c)
	require.Equal(t, 429, w.Code, w.Body.String())
	require.Equal(t, "72", w.Header().Get("Retry-After"))
	require.False(t, service.IsChannelUnavailableForRequest(ch))
	require.False(t, service.IsChannelModelCircuitOpen(ch, "grok-imagine-video"))
}

func TestGrokMediaInspectionBeforeLatencyAndAutoBan(t *testing.T) {
	ch := grokFixture(t)
	ch.TestModel = common.GetPointer("grok-2-image-1212")
	ch.Models = "grok-2-image-1212,grok-imagine-video"
	ch.AutoBan = common.GetPointer(0)
	old := common.AutomaticDisableChannelEnabled
	t.Cleanup(func() { common.AutomaticDisableChannelEnabled = old })
	common.AutomaticDisableChannelEnabled = true
	apiErr := types.NewOpenAIError(errors.New("Too many requests for team abc and model grok-2-image-1212."), types.ErrorCodeBadResponseStatusCode, 429)
	for _, duration := range []int64{10, 5000} {
		got, ban := automaticChannelTestDecision(ch, apiErr, duration, 1000)
		require.Same(t, apiErr, got)
		require.False(t, ban)
		require.True(t, service.IsChannelModelCircuitOpen(ch, *ch.TestModel))
		require.False(t, service.IsChannelModelCircuitOpen(ch, "grok-imagine-video"))
	}
	slow, ban := automaticChannelTestDecision(ch, nil, 5000, 1000)
	require.True(t, ban)
	require.Equal(t, 408, slow.StatusCode)
}

func TestGrokMediaRelayTaskNoReplay(t *testing.T) {
	ch := grokFixture(t)
	service.InitHttpClient()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "POST" || !strings.HasSuffix(r.URL.Path, "/videos/generations") {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Retry-After", "75")
		w.WriteHeader(429)
		_, _ = w.Write([]byte(videoRPMFailure))
	}))
	defer server.Close()
	ch.BaseURL = &server.URL
	require.NoError(t, ch.Insert())
	prices := ratio_setting.ModelPrice2JSONString()
	quota := operation_setting.GetQuotaSetting()
	oldPreconsume, oldRetry := quota.EnableFreeModelPreConsume, common.RetryTimes
	t.Cleanup(func() {
		quota.EnableFreeModelPreConsume, common.RetryTimes = oldPreconsume, oldRetry
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(prices))
	})
	quota.EnableFreeModelPreConsume, common.RetryTimes = false, 2
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"grok-imagine-video":0}`))
	submit := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"model":"grok-imagine-video","prompt":"fixture","duration":5}`))
		c.Request.Header.Set("Content-Type", "application/json")
		defer common.CleanupBodyStorage(c)
		c.Set("id", 42)
		c.Set("group", "default")
		c.Set("token_group", "default")
		c.Set("user_group", "default")
		if strings.HasSuffix(path, "/remix") {
			c.Params = gin.Params{{Key: "video_id", Value: "grok-original"}}
		} else {
			require.Nil(t, middleware.SetupContextForSelectedChannel(c, ch, "grok-imagine-video"))
		}
		RelayTask(c)
		return w
	}
	w := submit("/v1/videos")
	require.Equal(t, 429, w.Code, w.Body.String())
	require.Equal(t, "75", w.Header().Get("Retry-After"))
	for _, private := range []string{"上游", "upstream", "team example", "resource-exhausted", "0/0"} {
		require.NotContains(t, w.Body.String(), private)
	}
	next := submit("/v1/videos")
	require.Equal(t, http.StatusServiceUnavailable, next.Code, next.Body.String())
	require.NoError(t, model.DB.AutoMigrate(&model.Task{}))
	original := &model.Task{TaskID: "grok-original", UserId: 42, ChannelId: ch.Id, Status: model.TaskStatusSuccess}
	original.Properties.OriginModelName = "grok-imagine-video"
	require.NoError(t, model.DB.Create(original).Error)
	locked := submit("/v1/videos/grok-original/remix")
	require.Equal(t, http.StatusBadRequest, locked.Code, locked.Body.String())
	require.Contains(t, locked.Body.String(), "unsupported_remix")
	require.Equal(t, int32(1), calls.Load())
	assertGrokImageOnly(t, ch)
}
