package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestEnabledModelChannelsUsesRoutingSource(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	oldDB, oldMemory := DB, common.MemoryCacheEnabled
	oldGroups, oldChannels := group2model2channels, channelsIDM
	t.Cleanup(func() {
		DB, common.MemoryCacheEnabled = oldDB, oldMemory
		group2model2channels, channelsIDM = oldGroups, oldChannels
	})
	DB, common.MemoryCacheEnabled = db, false
	require.NoError(t, db.Exec("CREATE TABLE abilities (\"group\" TEXT, model TEXT COLLATE NOCASE, channel_id INTEGER, enabled BOOLEAN)").Error)
	require.NoError(t, db.AutoMigrate(&Channel{}))
	require.NoError(t, db.Create(&[]Channel{{Id: 1, Key: "test"}, {Id: 2, Key: "test"}}).Error)
	require.NoError(t, db.Select("Group", "Model", "ChannelId", "Enabled").Create(&[]Ability{
		{Group: "default", Model: "studio-H3", ChannelId: 1, Enabled: true},
		{Group: "default", Model: "studio-h3", ChannelId: 2, Enabled: true},
	}).Error)

	candidates := func() []int {
		routes, err := EnabledModelChannels([]string{"default"}, []string{"studio-H3"})
		require.NoError(t, err)
		var ids []int
		for _, ch := range routes["studio-H3"] {
			ids = append(ids, ch.Id)
		}
		return ids
	}
	require.ElementsMatch(t, []int{1, 2}, candidates())

	common.MemoryCacheEnabled = true
	group2model2channels = map[string]map[string][]int{"default": {"studio-H3": {1}, "studio-h3": {2}}}
	channelsIDM = map[int]*Channel{1: {Id: 1}, 2: {Id: 2}}
	require.Equal(t, []int{1}, candidates())
}
