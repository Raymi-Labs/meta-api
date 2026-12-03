package controller

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/stretchr/testify/require"
)

func TestH3RecoverySendsOnlyPersistedReadyWork(t *testing.T) {
	db := setupLogExportDB(t)
	require.NoError(t, db.AutoMigrate(&model.Task{}, &model.VideoSubmission{}, &model.VideoSubmissionPart{}))
	service.InitHttpClient()
	var sends atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sends.Add(1)
		w.Write([]byte(`{"task_id":"after-restart"}`))
	}))
	defer up.Close()
	ch := &model.Channel{Name: "recovery", Status: 1, Type: 1}
	require.NoError(t, db.Create(ch).Error)
	old := time.Now().Add(-time.Hour).Unix()
	for _, phase := range []string{model.VideoSending, model.VideoReady} {
		id := model.GenerateTaskID()
		task := &model.Task{ChannelId: ch.Id, TaskID: id, Status: model.TaskStatusLocalVideo}
		r := &model.VideoSubmission{ID: id, TaskID: id, State: model.VideoPreparing}
		won, err := model.ClaimVideoSubmission(r)
		require.NoError(t, err)
		require.True(t, won)
		wire, err := common.Marshal(map[string]any{"URL": up.URL, "Body": []byte(`{}`), "Header": http.Header{}})
		require.NoError(t, err)
		cipher, nonce, err := common.EncryptSensitiveData(wire, "h3-dispatch-"+id)
		require.NoError(t, err)
		require.NoError(t, model.StoreVideoSubmission(task, append(nonce, cipher...)))
		require.NoError(t, db.Model(r).Updates(map[string]any{"state": phase, "updated_at": old}).Error)
		recoverH3Batch()
		want := model.VideoDelivered
		if phase == model.VideoSending {
			want = model.VideoUncertain
		}
		require.Eventually(t, func() bool { r, e := model.GetVideoSubmission(id); return e == nil && r.State == want }, 3*time.Second, 15*time.Millisecond)
		recoverH3Batch()
		if phase == model.VideoSending {
			require.Zero(t, sends.Load())
		} else {
			require.EqualValues(t, 1, sends.Load())
		}
	}
}
