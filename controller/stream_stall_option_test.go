package controller

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestStreamStallOptionRoundTrip(t *testing.T) {
	const key = "route_routing_setting.stream_stall_timeout_seconds"
	db := useControllerCapacityTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Option{}, &model.RouteAttemptMetric{}))
	cfg := config.GlobalConfig.Get("route_routing_setting").(*operation_setting.RouteRoutingSetting)
	common.OptionMapRWMutex.Lock()
	oldSetting, oldMap := *cfg, common.OptionMap
	common.OptionMap = map[string]string{}
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		defer common.OptionMapRWMutex.Unlock()
		*cfg = oldSetting
		common.OptionMap = oldMap
	})
	for _, tc := range []struct {
		value string
		ok    bool
		want  int
	}{{`"0"`, true, 0}, {`-7`, true, 0}, {`1`, true, 30}, {`"90"`, true, 90}, {`"bogus"`, false, 90}, {`1.5`, false, 90}, {`true`, false, 90}, {`"90.1"`, false, 90}, {`null`, false, 90}, {`601`, true, 600}} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("PUT", "/api/option/", strings.NewReader(`{"key":"`+key+`","value":`+tc.value+`}`))
		UpdateOption(c)
		var result struct {
			Success bool `json:"success"`
		}
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &result))
		require.Equal(t, tc.ok, result.Success, w.Body.String())
		w = httptest.NewRecorder()
		c, _ = gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/api/route_insight/channels", nil)
		GetRouteInsightChannels(c)
		var response struct {
			Success bool `json:"success"`
			Data    struct {
				Routing struct {
					Seconds *int `json:"stream_stall_timeout_seconds"`
				} `json:"routing"`
			} `json:"data"`
		}
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &response))
		require.True(t, response.Success, w.Body.String())
		require.NotNil(t, response.Data.Routing.Seconds)
		require.Equal(t, tc.want, *response.Data.Routing.Seconds)
	}
}
