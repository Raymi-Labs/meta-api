package relay

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestSelectResponsesAutoContinueChannelAllowsSameTagSibling(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}

	originDB := model.DB
	originLogDB := model.LOG_DB
	originMemoryCacheEnabled := common.MemoryCacheEnabled
	model.DB = db
	model.LOG_DB = db
	common.MemoryCacheEnabled = false
	t.Cleanup(func() {
		model.DB = originDB
		model.LOG_DB = originLogDB
		common.MemoryCacheEnabled = originMemoryCacheEnabled
	})

	if err := db.AutoMigrate(&model.Channel{}, &model.Ability{}); err != nil {
		t.Fatalf("migrate db: %v", err)
	}
	tag := "shared-tag"
	channels := []model.Channel{
		{Id: 1, Name: "failed", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Tag: &tag},
		{Id: 2, Name: "healthy-sibling", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Tag: &tag},
	}
	if err := db.Create(&channels).Error; err != nil {
		t.Fatalf("seed channels: %v", err)
	}
	abilities := []model.Ability{
		{Group: "vip", Model: "gpt-5.6-sol", ChannelId: 1, Enabled: true},
		{Group: "vip", Model: "gpt-5.6-sol", ChannelId: 2, Enabled: true},
	}
	if err := db.Create(&abilities).Error; err != nil {
		t.Fatalf("seed abilities: %v", err)
	}

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	info := &relaycommon.RelayInfo{
		TokenGroup: "vip", OriginModelName: "gpt-5.6-sol",
		StreamRouteModel: "gpt-5.6-sol", StreamRouteGroup: "previous",
	}
	channel, releaseSlot, ok := selectResponsesAutoContinueChannel(ctx, info, 1)
	if releaseSlot != nil {
		defer releaseSlot()
	}
	if !ok || channel == nil || channel.Id != 2 {
		t.Fatalf("expected same-tag sibling channel 2, got %#v", channel)
	}
	require.Equal(t, 2, info.ChannelId)
	require.Equal(t, "vip", info.StreamRouteGroup)
	require.Equal(t, "gpt-5.6-sol", info.StreamRouteModel)
}

func TestSelectResponsesAutoContinueChannelSkipsFullCandidate(t *testing.T) {
	enableLocalChannelCapacityForTest(t)
	db := useRelayCapacityTestDB(t)
	if err := db.AutoMigrate(&model.Ability{}); err != nil {
		t.Fatalf("migrate ability: %v", err)
	}

	priority := int64(10)
	channelSetting := `{"max_concurrency":1,"rpm_limit":10}`
	channels := []model.Channel{
		{Id: 992011, Name: "failed", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Priority: &priority, Setting: &channelSetting},
		{Id: 992012, Name: "full", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Priority: &priority, Setting: &channelSetting},
		{Id: 992013, Name: "available", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Priority: &priority, Setting: &channelSetting},
	}
	if err := db.Create(&channels).Error; err != nil {
		t.Fatalf("seed channels: %v", err)
	}
	abilities := []model.Ability{
		{Group: "vip", Model: "gpt-5.6-sol", ChannelId: 992011, Enabled: true, Priority: &priority, Weight: 100},
		{Group: "vip", Model: "gpt-5.6-sol", ChannelId: 992012, Enabled: true, Priority: &priority, Weight: 100},
		{Group: "vip", Model: "gpt-5.6-sol", ChannelId: 992013, Enabled: true, Priority: &priority, Weight: 100},
	}
	if err := db.Create(&abilities).Error; err != nil {
		t.Fatalf("seed abilities: %v", err)
	}

	occupied := middleware.TryAcquireChannelCapacity(992012, 1, 10, time.Minute, "occupied")
	if !occupied.Acquired {
		t.Fatal("expected to occupy full candidate")
	}
	defer occupied.Release()

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	channel, releaseSlot, ok := selectResponsesAutoContinueChannel(ctx, &relaycommon.RelayInfo{
		TokenGroup:      "vip",
		OriginModelName: "gpt-5.6-sol",
	}, 992011)
	if releaseSlot != nil {
		defer releaseSlot()
	}
	if !ok || channel == nil || channel.Id != 992013 {
		t.Fatalf("expected available channel 992013, got %#v", channel)
	}
}

func TestSelectResponsesAutoContinueChannelPrefersPositiveWeightOverZero(t *testing.T) {
	db := useRelayCapacityTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Ability{}))

	zeroWeight := uint(0)
	positiveWeight := uint(5)
	channels := []model.Channel{
		{Id: 992101, Name: "zero-weight", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Weight: &zeroWeight},
		{Id: 992102, Name: "positive-weight", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Weight: &positiveWeight},
	}
	require.NoError(t, db.Create(&channels).Error)
	abilities := []model.Ability{
		{Group: "vip", Model: "gpt-5.6-sol", ChannelId: 992101, Enabled: true, Weight: zeroWeight},
		{Group: "vip", Model: "gpt-5.6-sol", ChannelId: 992102, Enabled: true, Weight: positiveWeight},
	}
	require.NoError(t, db.Create(&abilities).Error)

	for range 32 {
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		channel, releaseSlot, ok := selectResponsesAutoContinueChannel(ctx, &relaycommon.RelayInfo{
			TokenGroup:      "vip",
			OriginModelName: "gpt-5.6-sol",
		}, 999999)
		if releaseSlot != nil {
			releaseSlot()
		}
		require.True(t, ok)
		require.NotNil(t, channel)
		require.Equal(t, 992102, channel.Id)
	}
}
