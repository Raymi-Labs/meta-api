package controller

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestMessagesChannelCapabilityBeforeAdmission(t *testing.T) {
	db := useControllerCapacityTestDB(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&model.Ability{}))
	settings := model_setting.GetGlobalSettings()
	oldPass := settings.PassThroughRequestEnabled
	settings.PassThroughRequestEnabled = false
	t.Cleanup(func() { settings.PassThroughRequestEnabled = oldPass })

	const alias = "messages-admission"
	const legacyID, compatibleID = 986621, 986622
	for id, channelType := range map[int]int{legacyID: constant.ChannelTypeDify, compatibleID: constant.ChannelTypeAnthropic} {
		ch := model.Channel{Id: id, Name: "messages", Type: channelType, Key: "fixture", Status: common.ChannelStatusEnabled, Models: alias, Group: "default"}
		require.NoError(t, db.Create(&ch).Error)
		require.NoError(t, db.Create(&model.Ability{Group: "default", Model: alias, ChannelId: id, Enabled: true, Weight: 100, Priority: common.GetPointer[int64](0)}).Error)
	}

	for _, tc := range []struct {
		name             string
		pinned, capacity bool
		allowed          []int
		wantID           int
	}{
		{"fixed", true, false, nil, 0},
		{"fixed_with_capacity", true, true, nil, 0},
		{"no_compatible_candidate", false, true, []int{legacyID}, 0},
		{"incompatible_preselection_only", false, false, []int{legacyID}, 0},
		{"mixed_capacity_candidates", false, true, nil, compatibleID},
		{"reselect_incompatible_preselection", false, false, nil, compatibleID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
			c.Set("channel_id", legacyID)
			if tc.pinned {
				common.SetContextKey(c, constant.ContextKeyTokenSpecificChannelId, strconv.Itoa(legacyID))
			}
			info := &relaycommon.RelayInfo{OriginModelName: alias, UsingGroup: "default", TokenGroup: "default"}
			param := &service.RetryParam{Ctx: c, TokenGroup: "default", ModelName: alias, AllowedChannels: tc.allowed}
			var ch *model.Channel
			var apiErr *types.NewAPIError
			if tc.capacity {
				var channels []*model.Channel
				channels, _, apiErr = getChannelCapacityCandidates(c, info, param)
				if len(channels) != 0 {
					require.Len(t, channels, 1)
					ch = channels[0]
				}
			} else {
				ch, apiErr = getChannel(c, info, param)
			}
			require.Empty(t, c.GetStringSlice("use_channel"))
			if tc.wantID > 0 {
				require.Nil(t, apiErr)
				require.NotNil(t, ch)
				require.Equal(t, tc.wantID, ch.Id)
				return
			}
			require.Nil(t, ch)
			require.NotNil(t, apiErr)
			require.Equal(t, http.StatusBadRequest, apiErr.StatusCode)
			require.Equal(t, types.ErrorCode("unsupported_endpoint"), apiErr.GetErrorCode())
			require.True(t, types.IsSkipRetryError(apiErr))
		})
	}
}
