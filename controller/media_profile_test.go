package controller

import (
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestUserModelsPublishMediaProfilesForEveryRoute(t *testing.T) {
	originalPrices := ratio_setting.H3VideoInputPricesJSON()
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateH3VideoInputPrices(originalPrices)) })
	require.NoError(t, ratio_setting.UpdateH3VideoInputPrices(`{"MiniMax-H3":{"image_usd_per_image":0.25,"free_images_per_task":1}}`))
	setupTokenModelHelperDB(t)
	seedTokenModelHelperData(t)
	previousGroups := setting.UserUsableGroups2JSONString()
	t.Cleanup(func() { require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(previousGroups)) })
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"默认分组","vip":"VIP","auto":"自动分组"}`))
	alias, toMax := `{"studio-h3":"alias-h3","alias-h3":"MiniMax-H3","cycle":"cycle-2","cycle-2":"cycle"}`, `{"MiniMax-H3":"MiniMax-H3-Max"}`
	channels := []model.Channel{
		{Id: 20, Name: "minimax", Key: "k", Type: constant.ChannelTypeMiniMax, ModelMapping: &alias},
		{Id: 21, Name: "compatible", Key: "k", Type: constant.ChannelTypeOpenAI},
		{Id: 22, Name: "minimax-lite", Key: "k", Type: constant.ChannelTypeMiniMax},
		{Id: 23, Name: "disabled", Key: "k", Type: constant.ChannelTypeMiniMax, Status: common.ChannelStatusManuallyDisabled},
		{Id: 24, Name: "vip-max", Key: "k", Type: constant.ChannelTypeMiniMax, ModelMapping: &toMax},
	}
	require.NoError(t, model.DB.Create(&channels).Error)
	abilities := []model.Ability{
		{Group: "default", Model: "MiniMax-H3", ChannelId: 20, Enabled: true},
		{Group: "default", Model: "studio-h3", ChannelId: 20, Enabled: true},
		{Group: "default", Model: "cycle", ChannelId: 20, Enabled: true},
		{Group: "default", Model: "studio-h3", ChannelId: 24, Enabled: false},
		{Group: "default", Model: "MiniMax-H3", ChannelId: 22, Enabled: true},
		{Group: "default", Model: "MiniMax-M2", ChannelId: 20, Enabled: true},
		{Group: "default", Model: "MiniMax-H3-Lite", ChannelId: 21, Enabled: true},
		{Group: "default", Model: "MiniMax-H3-Lite", ChannelId: 22, Enabled: true},
		{Group: "default", Model: "MiniMax-H3-Highspeed", ChannelId: 23, Enabled: true},
		{Group: "vip", Model: "MiniMax-H3", ChannelId: 24, Enabled: true},
	}
	require.NoError(t, model.DB.Create(&abilities).Error)
	catalog := func(query string) map[string]any {
		res := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(res)
		ctx.Request = httptest.NewRequest("GET", "/api/user/models?"+query, nil)
		ctx.Set("id", 1)
		GetUserModels(ctx)
		var envelope map[string]any
		require.NoError(t, common.Unmarshal(res.Body.Bytes(), &envelope))
		require.Equal(t, true, envelope["success"])
		return envelope
	}
	h3 := map[string]any{
		"kind":        "video",
		"duration":    map[string]any{"field": "duration", "encoding": "number", "min": float64(4), "max": float64(15), "default": float64(4)},
		"resolution":  map[string]any{"field": "resolution", "values": []any{"768P", "2K"}, "default": "768P"},
		"aspectRatio": map[string]any{"field": "ratio", "values": []any{"21:9", "16:9", "4:3", "1:1", "3:4", "9:16"}, "default": "16:9"},
		"reference":   map[string]any{"mode": "optional", "field": "images", "maxCount": float64(9), "list": true},
	}

	legacy := catalog("group=default")
	require.NotContains(t, legacy, "mediaProfiles")
	both := catalog("group=default&include=reasoning_profiles,media_profiles")
	require.Equal(t, legacy["data"], both["data"])
	require.Contains(t, both, "reasoningProfiles")
	require.Equal(t, float64(mediaProfileVersion), both["mediaProfileVersion"])
	// Aliases resolve through channel mapping; chat models, mixed protocols and
	// disabled routes publish nothing so clients keep their own fallback.
	require.Equal(t, map[string]any{"MiniMax-H3": h3, "studio-h3": h3}, both["mediaProfiles"])

	vip := catalog("group=vip&include=media_profiles")["mediaProfiles"].(map[string]any)
	require.Equal(t, []any{"480P", "768P"}, vip["MiniMax-H3"].(map[string]any)["resolution"].(map[string]any)["values"])
	require.Equal(t, float64(5), vip["MiniMax-H3"].(map[string]any)["duration"].(map[string]any)["min"])
	// The auto group may route MiniMax-H3 to either upstream, so no single contract holds.
	auto := catalog("group=auto&include=media_profiles")
	require.Contains(t, auto["data"], "MiniMax-H3")
	require.Equal(t, map[string]any{"studio-h3": h3}, auto["mediaProfiles"])
	require.Equal(t, auto["mediaProfiles"], catalog("include=media_profiles")["mediaProfiles"])
	require.Equal(t, map[string]any{}, catalog("group=forbidden&include=media_profiles")["mediaProfiles"])

	permission := model.ModelPermission{ModelName: "studio-h3", NameRule: model.NameRuleExact, VisibilityScope: model.ModelPermissionScopeNone, CallScope: model.ModelPermissionScopeAll}
	require.NoError(t, permission.Insert())
	filtered := catalog("group=default&include=media_profiles")
	require.NotContains(t, filtered["data"], "studio-h3")
	require.Equal(t, map[string]any{"MiniMax-H3": h3}, filtered["mediaProfiles"])

	require.NoError(t, model.DB.Migrator().DropTable(&model.Channel{}))
	unavailable := catalog("group=default&include=media_profiles")
	require.Equal(t, filtered["data"], unavailable["data"])
	require.NotContains(t, unavailable, "mediaProfiles")
	require.NotContains(t, unavailable, "mediaProfileVersion")
}
