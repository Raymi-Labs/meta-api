package router

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/stretchr/testify/require"
)

func TestH3DownstreamReceipt(t *testing.T) {
	t.Setenv("CRYPTO_SECRET", "test-only")
	api := setupEnterpriseAPI(t, false)
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	started := make(chan struct{})
	var submissions atomic.Int32
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		io.WriteString(w, "\x00\x00\x00\x18ftypisom-fixture")
	}))
	defer cdn.Close()
	api.relayTo(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "GET" {
			fmt.Fprintf(w, `{"task":{"id":"receipt-provider","status":"succeeded","content":{"url":%q}}}`, cdn.URL+"/clip.mp4")
			return
		}
		n := submissions.Add(1)
		switch n {
		case 1:
			close(started)
			<-release
			io.WriteString(w, `{"task_id":"receipt-provider"}`)
		case 2:
			w.WriteHeader(400)
		case 3:
			w.WriteHeader(503)
		default:
			t.Errorf("unexpected paid attempt %d", n)
		}
	})
	defer unblock()
	require.NoError(t, model.DB.AutoMigrate(&model.VideoSubmission{}, &model.VideoSubmissionPart{}))
	prices := ratio_setting.ModelPrice2JSONString()
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(prices)) })
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"MiniMax-H3":0.001}`))
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = 1").Updates(map[string]any{"type": constant.ChannelTypeMiniMax, "models": "MiniMax-H3"}).Error)
	require.NoError(t, model.DB.Create(&model.Ability{Model: "MiniMax-H3", Group: "default", Enabled: true, ChannelId: 1}).Error)
	user := api.user("receipt")
	require.NoError(t, model.DB.Model(user).Update("quota", 1000000).Error)
	key := api.token(user, "integration", model.TokenPayerPersonal, nil)
	other := api.token(user, "other application", model.TokenPayerPersonal, nil)
	const body = `{"model":"MiniMax-H3","prompt":"fixture","duration":5,"resolution":"768P","ratio":"16:9"}`
	post := func(k, b string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/v1/videos/submissions", strings.NewReader(b))
		req.Header.Set("Authorization", "Bearer sk-"+key.Key)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", k)
		w := httptest.NewRecorder()
		api.engine.ServeHTTP(w, req)
		return w
	}
	lookup := func(k string) *httptest.ResponseRecorder {
		return api.relayCall(key, "GET", "/v1/video-submissions/"+k, "")
	}
	const op = "order-fixture-001"
	require.Equal(t, 404, lookup(op).Code)
	before := api.personalQuota(user)
	invalid := post("invalid-input-fixture", strings.Replace(body, `"duration":5`, `"duration":300`, 1))
	require.Equal(t, 400, invalid.Code, invalid.Body.String())
	require.Equal(t, 404, lookup("invalid-input-fixture").Code)
	require.Zero(t, submissions.Load())
	require.Equal(t, before, api.personalQuota(user))
	begin := time.Now()
	w := post(op, body)
	require.Equal(t, 200, w.Code, w.Body.String())
	var receipt dto.OpenAIVideo
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &receipt))
	require.NotEmpty(t, receipt.ID)
	require.Equal(t, "queued", receipt.Status)
	require.Less(t, time.Since(begin), 2*time.Second)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("dispatch did not start")
	}
	require.Contains(t, lookup(op).Body.String(), receipt.ID)
	require.Contains(t, api.relayCall(key, "GET", "/v1/videos/"+receipt.ID, "").Body.String(), `"status":"queued"`)
	require.Equal(t, 404, api.relayCall(other, "GET", "/v1/video-submissions/"+op, "").Code)
	paid := api.personalQuota(user)
	require.Less(t, paid, before)
	for i := 0; i < 3; i++ {
		w = post(op, body)
		require.Equal(t, 200, w.Code, w.Body.String())
		require.Contains(t, w.Body.String(), receipt.ID)
	}
	require.Equal(t, 409, post(op, body+" ").Code)
	require.EqualValues(t, 1, submissions.Load())
	require.Equal(t, paid, api.personalQuota(user))
	var pending []*model.Task
	pending = model.GetAllUnFinishSyncTasks(10)
	for _, task := range pending {
		require.NotEqual(t, receipt.ID, task.TaskID)
	}
	t.Logf("queued receipt with upstream held: %s", time.Since(begin))
	if os.Getenv("H3_TEST_SLOW_ACK") == "1" {
		time.Sleep(150 * time.Second)
	}
	unblock()
	require.Eventually(t, func() bool {
		var tsk model.Task
		return model.DB.Where("task_id = ?", receipt.ID).First(&tsk).Error == nil && tsk.PrivateData.UpstreamTaskID == "receipt-provider"
	}, 4*time.Second, 20*time.Millisecond)
	result := api.relayCall(key, "GET", "/v1/videos/"+receipt.ID, "")
	require.Contains(t, result.Body.String(), `"status":"completed"`)
	require.NotContains(t, result.Body.String(), cdn.URL)
	require.Equal(t, paid, api.personalQuota(user))
	download := api.relayCall(key, "GET", "/v1/videos/"+receipt.ID+"/content", "")
	require.Equal(t, 200, download.Code, download.Body.String())
	require.Contains(t, download.Body.String(), "ftyp")
	bad := post("order-fixture-002", body)
	require.Equal(t, 200, bad.Code, bad.Body.String())
	require.Eventually(t, func() bool {
		return strings.Contains(lookup("order-fixture-002").Body.String(), `"status":"failed"`) && api.personalQuota(user) == paid
	}, 3*time.Second, 25*time.Millisecond)
	unknown := post("order-fixture-003", body)
	require.Equal(t, 200, unknown.Code, unknown.Body.String())
	require.Eventually(t, func() bool { return strings.Contains(lookup("order-fixture-003").Body.String(), "reconciling") }, 3*time.Second, 25*time.Millisecond)
	require.Contains(t, post("order-fixture-003", body).Body.String(), "reconciling")
	require.EqualValues(t, 3, submissions.Load())
}
