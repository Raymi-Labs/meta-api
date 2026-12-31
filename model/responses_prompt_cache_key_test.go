package model

import (
	"strings"
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestResponsesPromptCacheKeyRules(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	oldDB, oldMap, oldRules := DB, common.OptionMap, promptCacheRules
	t.Cleanup(func() {
		DB, common.OptionMap, promptCacheRules = oldDB, oldMap, oldRules
		_ = sqlDB.Close()
	})
	DB, common.OptionMap, promptCacheRules = db, make(map[string]string), make(map[string]promptCacheScopes)
	require.NoError(t, db.AutoMigrate(&Option{}))
	const key = ResponsesPromptCacheKeyOption
	const valid = `[{"token_id":7,"channel_ids":[41,42],"group":"group A","model":"gpt-5"}]`
	allowed := func() bool { return ResponsesPromptCacheKeyEnabled(7, 42, "group A", "gpt-5") }
	loadPromptCacheScopes(key, nil)
	require.False(t, allowed())
	require.NoError(t, UpdateOption(key, valid))
	require.True(t, allowed())
	require.True(t, ResponsesPromptCacheKeyEnabled(7, 41, "group A", "gpt-5"))
	require.False(t, ResponsesPromptCacheKeyEnabled(8, 42, "group A", "gpt-5"))
	require.False(t, ResponsesPromptCacheKeyEnabled(7, 43, "group A", "gpt-5"))
	require.False(t, ResponsesPromptCacheKeyEnabled(7, 42, "group B", "gpt-5"))
	require.False(t, ResponsesPromptCacheKeyEnabled(7, 42, "group A", "gpt-5-mini"))
	require.Error(t, UpdateOption(strings.ToLower(key), "[]"))
	for _, invalid := range []string{"", "null", "{}", "[{}]", valid[:len(valid)-1], strings.ReplaceAll(valid, "41,42", ""), strings.ReplaceAll(valid, "41,42", "41,0"), strings.ReplaceAll(valid, "group A", "auto"), strings.ReplaceAll(valid, "gpt-5", "*")} {
		require.Error(t, UpdateOption(key, invalid))
	}
	rows, err := AllOption()
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, valid, rows[0].Value)
	loadPromptCacheScopes(key, []*Option{{Key: key, Value: "invalid"}})
	require.False(t, allowed())
	loadPromptCacheScopes(key, rows)
	require.True(t, allowed())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 2000; i++ {
			allowed()
		}
	}()
	for i := 0; i < 20; i++ {
		loadPromptCacheScopes(key, nil)
		loadPromptCacheScopes(key, rows)
	}
	wg.Wait()
	const chat = ChatPromptCacheKeyOption
	chatAllowed := func() bool { return ChatPromptCacheKeyEnabled(7, 42, "group A", "gpt-5") }
	require.False(t, chatAllowed())
	require.Error(t, UpdateOption(strings.ToLower(chat), valid))
	require.Error(t, UpdateOption(" "+chat, valid))
	require.NoError(t, UpdateOption(chat, valid))
	require.True(t, chatAllowed())
	require.Error(t, UpdateOption(chat, "null"))
	require.True(t, chatAllowed())
	rows, err = AllOption()
	require.NoError(t, err)
	require.Len(t, rows, 2)
	loadPromptCacheScopes(chat, []*Option{{Key: chat, Value: "invalid"}})
	require.False(t, chatAllowed())
	require.True(t, allowed())
	loadPromptCacheScopes(chat, rows)
	require.True(t, chatAllowed())
	require.NoError(t, UpdateOption(chat, "[]"))
	require.False(t, chatAllowed())
	require.True(t, allowed())
	require.NoError(t, UpdateOption(key, "[]"))
	require.False(t, allowed())
	require.NoError(t, db.Migrator().DropTable(&Option{}))
	require.Error(t, UpdateOption(key, valid))
	require.False(t, allowed())
}
