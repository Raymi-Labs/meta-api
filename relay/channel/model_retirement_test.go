package channel

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestRetirementRejectsWireOverrideAndLateDispatch(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	old := model.DB
	model.DB = db
	t.Cleanup(func() {
		db.Where("1 = 1").Delete(&model.ModelRetirement{})
		require.NoError(t, model.RefreshRetirements(context.Background()))
		model.DB = old
		sql, _ := db.DB()
		_ = sql.Close()
	})
	require.NoError(t, db.AutoMigrate(&model.ModelRetirement{}, &model.Channel{}))
	require.NoError(t, db.Create(&model.ModelRetirement{ModelName: "retired", EffectiveAt: time.Now().Unix() - 2, Review: model.RetirementApproved}).Error)
	require.NoError(t, model.RefreshRetirements(context.Background()))
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer upstream.Close()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	info := &relaycommon.RelayInfo{OriginModelName: "allowed", ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "retired"}}
	req, err := http.NewRequest(http.MethodPost, upstream.URL, nil)
	require.NoError(t, err)
	_, err = doRequest(c, req, info)
	var apiErr *types.NewAPIError
	require.ErrorAs(t, err, &apiErr)
	require.Equal(t, types.ErrorCodeModelRetired, apiErr.GetErrorCode())
	require.True(t, types.IsSkipRetryError(apiErr))
	info.UpstreamModelName = "allowed"
	_, err = DoApiRequest(nil, c, info, bytes.NewBufferString(`{"model":"retired"}`))
	require.ErrorAs(t, err, &apiErr)
	require.Equal(t, types.ErrorCodeModelRetired, apiErr.GetErrorCode())
	require.Zero(t, calls.Load())
}
