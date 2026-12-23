package controller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	routeinsight "github.com/QuantumNous/new-api/pkg/route_insight"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type routeInsightGroupsBody struct {
	Data struct {
		Hours         int                    `json:"hours"`
		Start         int64                  `json:"start_time"`
		End           int64                  `json:"end_time"`
		Bucket        int64                  `json:"bucket_seconds"`
		Incomplete    bool                   `json:"collection_incomplete"`
		SnapshotFresh bool                   `json:"snapshot_fresh"`
		Groups        []routeInsightGroupRow `json:"groups"`
	} `json:"data"`
}

func TestRouteInsightGroupsSumAllGroupsAndAttributeUnhealthyChannels(t *testing.T) {
	previousDB := model.DB
	previousRatios := ratio_setting.GroupRatio2JSONString()
	previousCache := common.MemoryCacheEnabled
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	model.DB = db
	common.MemoryCacheEnabled = false
	t.Cleanup(func() {
		model.DB = previousDB
		common.MemoryCacheEnabled = previousCache
		_ = ratio_setting.UpdateGroupRatioByJSONString(previousRatios)
	})
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.GroupHealthMetric{}, &model.GroupHealthHalfHourMetric{}, &model.GroupHealthMinuteMetric{}, &model.RouteAttemptMetric{}))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"a":1,"b":1,"idle":1,"auto":1}`))
	require.NoError(t, db.Create(&model.Channel{Id: 1, Name: "ch-one", Group: "a,b", Status: common.ChannelStatusEnabled}).Error)
	require.NoError(t, db.Create(&model.Channel{Id: 2, Name: "ch-two", Group: "a", Status: common.ChannelStatusManuallyDisabled}).Error)

	now := time.Now()
	ts := now.Unix() / 1800 * 1800
	rows := []model.GroupHealthMetric{
		{ID: "a-m1", GroupName: "a", ModelName: "m1", BucketTs: ts, RequestCount: 10, SuccessCount: 8, ServiceFailureCount: 1, ExcludedUserErrorCount: 5, TTFTSumMs: 3000, TTFTCount: 3},
		{ID: "a-m2", GroupName: "a", ModelName: "m2", BucketTs: ts, RequestCount: 10, SuccessCount: 10},
		{ID: "a-replica", GroupName: "a", ModelName: "m1", BucketTs: ts, RequestCount: 5, SuccessCount: 5},
		{ID: "a-old", GroupName: "a", ModelName: "m1", BucketTs: ts - 3*3600, RequestCount: 100, SuccessCount: 0},
		{ID: "retired", GroupName: "retired", ModelName: "m1", BucketTs: ts, RequestCount: 2, SuccessCount: 2},
		{ID: "auto", GroupName: "auto", ModelName: "m1", BucketTs: ts, RequestCount: 9, SuccessCount: 9},
	}
	require.NoError(t, model.SaveGroupHealthHalfHourSnapshots(context.Background(), rows))
	// Keep the old request outside the hour but in the long report only.
	old := rows[3]
	old.BucketTs = now.Truncate(time.Minute).Add(-65 * time.Minute).Unix()
	require.NoError(t, model.SaveGroupHealthMinuteSnapshots(t.Context(), append(rows[:3], rows[4:]...)))
	hourly := routeinsight.EvaluateEvidence(routeinsight.Window{}, routeinsight.Window{},
		model.RouteAttemptHistory{HourSuccess: 9, HourFailures: 1, DaySuccess: 90, DayFailures: 1}, routeinsight.Window{}, .95)
	restore := routeinsight.SetHealthForTesting(
		routeinsight.HealthEntry{ChannelID: 1, Model: "m1", Health: hourly},
		routeinsight.HealthEntry{ChannelID: 1, Model: "m2", Health: routeinsight.RouteHealth{Status: routeinsight.StatusHealthy}},
		routeinsight.HealthEntry{ChannelID: 2, Model: "m1", Health: routeinsight.RouteHealth{Status: routeinsight.StatusUnhealthy, Reason: "slow_ttft"}},
	)
	t.Cleanup(restore)

	request := func(query string) routeInsightGroupsBody {
		t.Helper()
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/route_insight/groups"+query, nil)
		GetRouteInsightGroups(c)
		require.Equal(t, http.StatusOK, w.Code)
		var body routeInsightGroupsBody
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &body))
		return body
	}

	require.True(t, request("").Data.Incomplete, "on first upgrade there is no earlier minute history")
	require.NoError(t, model.SaveGroupHealthMinuteSnapshots(t.Context(), []model.GroupHealthMetric{old}))
	body := request("")
	require.Equal(t, 1, body.Data.Hours)
	require.EqualValues(t, 60, body.Data.Bucket)
	require.EqualValues(t, 3600, body.Data.End-body.Data.Start)
	require.False(t, body.Data.Incomplete, "a restart with prior minute history does not need to warm up")
	require.Equal(t, 1, request("?hours=invalid").Data.Hours)
	require.True(t, body.Data.SnapshotFresh)
	byName := map[string]routeInsightGroupRow{}
	order := make([]string, 0)
	for _, row := range body.Data.Groups {
		byName[row.Group] = row
		order = append(order, row.Group)
	}
	require.Equal(t, []string{"a", "retired", "b", "idle"}, order, "busiest first, then idle configured groups; auto never listed")
	a := byName["a"]
	require.True(t, a.Configured)
	require.EqualValues(t, 25, a.RequestCount, "models and replicas are summed; older buckets stay outside the window")
	require.EqualValues(t, 23, a.SuccessCount)
	require.EqualValues(t, 1, a.ServiceFailureCount)
	require.EqualValues(t, 1, a.UnknownFailureCount)
	require.EqualValues(t, 5, a.ExcludedUserErrorCount)
	require.InDelta(t, 92.0, *a.SuccessRate, 0.001)
	require.InDelta(t, 1000.0, *a.AvgTTFTMs, 0.001)
	require.Len(t, a.UnhealthyChannels, 1, "disabled channels and healthy routes are not listed")
	require.Equal(t, routeInsightUnhealthyChannel{
		ChannelID: 1, ChannelName: "ch-one", Models: []string{"m1"}, Reasons: []string{"low_success_rate"},
		RateBasisByModel: map[string]*routeinsight.RateBasis{"m1": {Minutes: 60, Success: 9, Total: 10}},
	}, a.UnhealthyChannels[0])
	require.Len(t, byName["b"].UnhealthyChannels, 1, "a channel's unhealthy route is skipped in every group it serves")
	require.Equal(t, a.UnhealthyChannels, byName["b"].UnhealthyChannels)
	// The selected report window contains only successes. Both admin views
	// still explain the same cross-group hourly decision.
	require.NoError(t, model.SaveRouteAttemptSnapshots(t.Context(), []model.RouteAttemptMetric{
		{ID: "current-a", BucketTs: now.Add(-5 * time.Minute).Unix(), ChannelID: 1, GroupName: "a", ModelName: "m1", AttemptCount: 3, SuccessCount: 3},
		{ID: "earlier-b", BucketTs: now.Add(-30 * time.Minute).Unix(), ChannelID: 1, GroupName: "b", ModelName: "m1", AttemptCount: 7, SuccessCount: 6, ServiceFailureCount: 1},
	}))
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/route_insight/channels?minutes=15&model=m1", nil)
	GetRouteInsightChannels(c)
	require.Equal(t, http.StatusOK, w.Code)
	var channelBody struct {
		Data struct {
			SnapshotFresh bool                     `json:"snapshot_fresh"`
			Start         int64                    `json:"start_time"`
			End           int64                    `json:"end_time"`
			Bucket        int64                    `json:"bucket_seconds"`
			Channels      []routeInsightChannelRow `json:"channels"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &channelBody))
	require.EqualValues(t, 60, channelBody.Data.Bucket)
	require.EqualValues(t, 15*60, channelBody.Data.End-channelBody.Data.Start)
	require.True(t, channelBody.Data.SnapshotFresh)
	require.Len(t, channelBody.Data.Channels, 1)
	channel := channelBody.Data.Channels[0]
	require.Equal(t, 1.0, *channel.SuccessRate)
	require.Equal(t, "low_success_rate", channel.CurrentReason)
	require.Equal(t, a.UnhealthyChannels[0].RateBasisByModel["m1"], channel.CurrentRateBasis)

	require.EqualValues(t, 0, byName["b"].RequestCount)
	require.False(t, byName["retired"].Configured)
	require.NotNil(t, byName["idle"].UnhealthyChannels)
	require.Nil(t, byName["idle"].SuccessRate)

	long := request("?hours=24").Data
	require.EqualValues(t, 1800, long.Bucket)
	require.EqualValues(t, 125, long.Groups[0].RequestCount)
	require.Equal(t, 168, request("?hours=9999").Data.Hours, "the window is capped at group-health retention")
}

func TestRouteInsightShadowWindowAndSamples(t *testing.T) {
	if runRelayMatrixInSubprocess(t) {
		return
	}
	db := useRelayMatrixProcessDB(t)
	require.NoError(t, db.AutoMigrate(&model.RouteAttemptMetric{}, &model.RouteShadowMetric{}, &model.RouteShadowMinuteMetric{}))
	now := time.Now()
	name := "shadow-window-" + now.Format("150405.000000000")
	for _, at := range []time.Time{now.Add(-61 * time.Minute), now.Add(-58 * time.Minute), now} {
		routeinsight.RecordShadow(routeinsight.ShadowObservation{
			Model: name, At: at, ActualChannel: 1, Decision: routeinsight.Decision{ChannelID: 2, Tier: []int{2}},
		})
	}
	routeinsight.FinishRequest(name, true, 2)
	require.NoError(t, routeinsight.Flush(t.Context()))
	request := func(query string) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/route_insight/shadow?model="+name+query, nil)
		GetRouteInsightShadow(c)
		var result struct {
			Data struct {
				Hours   int                         `json:"hours"`
				Start   int64                       `json:"start_time"`
				End     int64                       `json:"end_time"`
				Bucket  int64                       `json:"bucket_seconds"`
				Models  []routeinsight.ShadowReport `json:"models"`
				Samples []routeinsight.RecentSample `json:"recent_disagreements"`
			} `json:"data"`
		}
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &result))
		data := result.Data
		require.Len(t, data.Models, 1)
		require.EqualValues(t, 1, data.Models[0].Total.RequestCount)
		require.EqualValues(t, 1, data.Models[0].Total.DeliveredCount)
		if query == "&hours=9999" {
			require.EqualValues(t, 3600, data.Bucket)
			require.EqualValues(t, 3, data.Models[0].Total.DecisionCount)
			require.Equal(t, 720, data.Hours)
			require.Len(t, data.Samples, 3, "a short query must not truncate the sample buffer")
			return
		}
		require.Equal(t, 1, data.Hours)
		require.EqualValues(t, 60, data.Bucket)
		require.EqualValues(t, 3600, data.End-data.Start)
		require.EqualValues(t, 2, data.Models[0].Total.DecisionCount)
		require.Len(t, data.Samples, 2)
		require.Equal(t, now.Unix(), data.Samples[0].At)
	}
	request("")
	request("&hours=-1")
	request("&hours=9999")
}
