package router

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/require"
)

const cleanupPath = "/api/channel/batch/models/"

type cleanupMap = map[string]any

func (h *rbacTestHarness) cleanupCall(user *model.User, op string, body any) rbacResp {
	h.t.Helper()
	method := http.MethodPost
	if op == "history" {
		method = http.MethodGet
	}
	r := h.doJSON(user, method, cleanupPath+op, body)
	b, err := common.Marshal(r)
	require.NoError(h.t, err)
	for _, s := range []string{"sk-upstream-", "sensitive-body", "secret-header", "secret-settings", "127.0.0.1:"} {
		require.NotContains(h.t, string(b), s)
	}
	return r
}
func (h *rbacTestHarness) cleanupOK(user *model.User, op string, body any) any {
	h.t.Helper()
	r := h.cleanupCall(user, op, body)
	require.True(h.t, r.Success, "%s: %d %s", op, r.Code, r.Message)
	return r.Data
}
func (h *rbacTestHarness) cleanupReview(user *model.User, mode string, targets []model.CleanupTarget) cleanupMap {
	h.t.Helper()
	req := cleanupMap{"mode": mode, "targets": targets}
	r := h.cleanupOK(user, "review", req).(cleanupMap)
	r["mode"] = mode
	r["targets"] = targets
	return r
}
func cleanupTest(t *testing.T) (*rbacTestHarness, *model.User, *model.User, *model.Channel, *model.Channel) {
	t.Helper()
	h, root, ops, own, other := setupChannelOwnerPair(t)
	require.NoError(t, h.db.AutoMigrate(&model.ChannelModelCleanup{}, &model.ModelDescriptionTranslation{}))
	save := common.LogConsumeEnabled
	common.LogConsumeEnabled = true
	t.Cleanup(func() {
		common.LogConsumeEnabled = save
		h.db.Where("1=1").Delete(&model.Ability{})
		model.InitChannelCache()
		model.RefreshPricing()
	})
	return h, root, ops, own, other
}
func TestChannelCleanupManualReviewUndo(t *testing.T) {
	h, root, ops, _, _ := cleanupTest(t)
	a := h.seedDirectChannel("A", ops.Id, "", 1, "A,shared,alias,keep,deepseek-web-fetch")
	b := h.seedDirectChannel("B", ops.Id, "", 1, "shared,other")
	require.NoError(t, h.db.Model(a).Updates(cleanupMap{"model_mapping": `{"alias":"actual"}`, "test_model": "keep", "settings": `{"other":"secret-settings","upstream_model_update_auto_sync_enabled":true,"upstream_model_update_ignored_models":["shared","prior"],"upstream_model_update_last_removed_models":["A","other"],"upstream_model_update_last_detected_models":["new"]}`}).Error)
	now := time.Now().Unix()
	for _, r := range []model.Log{{ChannelId: a.Id, ModelName: "shared", Type: model.LogTypeConsume, CreatedAt: now}, {ChannelId: a.Id, ModelName: "A", Type: model.LogTypeError, CreatedAt: now}, {ChannelId: a.Id, ModelName: "A", Type: model.LogTypeConsume, CreatedAt: now - 8*86400}, {ChannelId: a.Id, ModelName: "a", Type: model.LogTypeConsume, CreatedAt: now}} {
		require.NoError(t, h.db.Create(&r).Error)
	}
	preview := h.cleanupOK(ops, "preview", cleanupMap{"mode": "manual", "ids": []int{b.Id, a.Id}}).([]any)
	require.Len(t, preview, 2)
	first := preview[0].(cleanupMap)
	require.EqualValues(t, 3, first["protected"])
	candidates := first["candidates"].([]any)
	require.Len(t, candidates, 2)
	require.EqualValues(t, 0, candidates[0].(cleanupMap)["success"])
	require.EqualValues(t, 1, candidates[1].(cleanupMap)["success"])
	targets := []model.CleanupTarget{{ID: a.Id, Version: first["version"].(string), Models: []string{"shared", "A"}}, {ID: b.Id, Version: preview[1].(cleanupMap)["version"].(string), Models: []string{"shared"}}}
	partial := h.cleanupReview(ops, "manual", targets[:1])
	require.Len(t, partial["lost"], 1)
	review := h.cleanupReview(ops, "manual", targets)
	require.Len(t, review["lost"], 2)
	require.EqualValues(t, 1, review["used"])
	require.Equal(t, 409, h.cleanupCall(root, "apply", review).Code)
	tampered := h.cleanupReview(ops, "manual", targets)
	tampered["targets"] = targets[:1]
	require.Equal(t, 409, h.cleanupCall(ops, "apply", tampered).Code)
	stale, err := model.GetChannelById(a.Id, true)
	require.NoError(t, err)
	id := h.cleanupOK(ops, "apply", review).(cleanupMap)["id"]
	require.Equal(t, 409, h.cleanupCall(ops, "apply", review).Code)
	changed, err := model.GetChannelById(a.Id, true)
	require.NoError(t, err)
	require.Equal(t, "alias,keep,deepseek-web-fetch", changed.Models)
	require.Contains(t, changed.OtherSettings, "secret-settings")
	require.Equal(t, []string{"shared", "prior", "A"}, changed.GetOtherSettings().UpstreamModelUpdateIgnoredModels)
	require.Equal(t, []string{"other"}, changed.GetOtherSettings().UpstreamModelUpdateLastRemovedModels)
	require.Equal(t, []string{"new"}, changed.GetOtherSettings().UpstreamModelUpdateLastDetectedModels)
	before := *stale
	stale.Models += ",late"
	require.ErrorIs(t, stale.SaveUpstreamModelsIfUnchanged(true, &before), model.ErrCleanupChanged)
	require.NotContains(t, model.GetGroupEnabledModels("default"), "shared")
	var batch model.ChannelModelCleanup
	require.NoError(t, h.db.First(&batch).Error)
	require.NotContains(t, batch.Changes, "secret-settings")
	require.NotContains(t, batch.Changes, a.Key)
	require.Len(t, h.cleanupOK(ops, "history", nil), 1)
	require.Empty(t, h.cleanupOK(root, "history", nil))
	require.False(t, h.cleanupCall(root, "undo", cleanupMap{"id": id}).Success)
	h.cleanupOK(ops, "undo", cleanupMap{"id": id})
	require.Equal(t, 409, h.cleanupCall(ops, "undo", cleanupMap{"id": id}).Code)
	restored, err := model.GetChannelById(a.Id, true)
	require.NoError(t, err)
	require.Equal(t, a.Models, restored.Models)
	require.Equal(t, []string{"shared", "prior"}, restored.GetOtherSettings().UpstreamModelUpdateIgnoredModels)
	require.Contains(t, model.GetGroupEnabledModels("default"), "shared")
	require.Equal(t, 409, h.cleanupCall(ops, "apply", review).Code, "cannot replay after undo")
}

func TestChannelCleanupSmartRechecksCatalog(t *testing.T) {
	h, _, ops, _, _ := cleanupTest(t)
	var count atomic.Int32
	var recovered atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		switch r.URL.Path {
		case "/ok/v1/models":
			if recovered.Load() {
				fmt.Fprint(w, `{"data":[{"id":"keep"},{"id":"gone"}]}`)
			} else {
				fmt.Fprint(w, `{"data":[{"id":"keep"},{"id":"new"}]}`)
			}
		case "/empty/v1/models":
			fmt.Fprint(w, `{"data":[]}`)
		case "/different/v1/models":
			fmt.Fprint(w, `{"data":[{"id":"foo"}]}`)
		case "/partial/v1/models":
			fmt.Fprint(w, `{"has_more":true,"data":[{"id":"keep"}]}`)
		case "/rejected/v1/models":
			fmt.Fprint(w, `{"success":false,"data":[{"id":"keep"}]}`)
		default:
			http.Error(w, "sensitive-body", 503)
		}
	}))
	defer server.Close()
	ids := []int{}
	for _, label := range []string{"ok", "empty", "different", "partial", "rejected", "bad"} {
		ch := h.seedDirectChannel(label, ops.Id, "", 1, "keep,gone,alias")
		ids = append(ids, ch.Id)
		require.NoError(t, h.db.Model(ch).Updates(cleanupMap{"base_url": server.URL + "/" + label, "model_mapping": `{"alias":"other-id"}`, "header_override": `{"X-Example":"secret-header"}`}).Error)
	}
	req := cleanupMap{"mode": "smart", "ids": ids}
	data := h.cleanupOK(ops, "preview", req).([]any)
	require.Len(t, data, 6)
	first := data[0].(cleanupMap)
	require.Len(t, first["candidates"], 1)
	require.Equal(t, "gone", first["candidates"].([]any)[0].(cleanupMap)["model"])
	for _, r := range data[1:] {
		require.Empty(t, r.(cleanupMap)["candidates"])
		require.NotEmpty(t, r.(cleanupMap)["status"])
	}
	ch, err := model.GetChannelById(ids[0], true)
	require.NoError(t, err)
	require.Empty(t, ch.OtherSettings)
	require.Equal(t, "keep,gone,alias", ch.Models)
	targets := []model.CleanupTarget{{ID: ids[0], Version: first["version"].(string), Models: []string{"gone"}}}
	review := h.cleanupReview(ops, "smart", targets)
	recovered.Store(true)
	require.Equal(t, 409, h.cleanupCall(ops, "apply", review).Code)
	recovered.Store(false)
	h.cleanupOK(ops, "apply", review)
	require.EqualValues(t, 8, count.Load())
	ch, err = model.GetChannelById(ids[0], true)
	require.NoError(t, err)
	require.Equal(t, "keep,alias", ch.Models)
	require.Empty(t, ch.GetOtherSettings().UpstreamModelUpdateLastDetectedModels)
	h.cleanupOK(ops, "preview", cleanupMap{"mode": "manual", "ids": ids})
	require.EqualValues(t, 8, count.Load())
}

func TestChannelCleanupPermissionsStaleAndAtomic(t *testing.T) {
	h, root, ops, own, other := cleanupTest(t)
	reader := h.createUser("no_access", common.RoleCommonUser)
	for _, op := range []string{"preview", "review", "apply", "history", "undo"} {
		require.Equal(t, 403, h.cleanupCall(reader, op, nil).Code)
	}
	for _, ids := range [][]int{{own.Id, other.Id}, {own.Id, own.Id}} {
		require.False(t, h.cleanupCall(ops, "preview", cleanupMap{"ids": ids, "mode": "manual"}).Success)
	}
	a := h.seedDirectChannel("A", ops.Id, "", 1, "safe,other")
	b := h.seedDirectChannel("B", ops.Id, "", 1, "safe,keep")
	require.NoError(t, h.db.Model(a).Update("model_mapping", `{"other":"alias"}`).Error)
	current, err := model.CleanupChannels(context.Background(), []int{a.Id, b.Id}, &ops.Id)
	require.NoError(t, err)
	targets := []model.CleanupTarget{{ID: a.Id, Version: current[0].CleanupVersion(), Models: []string{"safe"}}, {ID: b.Id, Version: current[1].CleanupVersion(), Models: []string{"safe"}}}
	for _, bad := range [][]string{{"other"}, {"SAFE"}, {"safe", "safe"}, {"not-present"}} {
		badTarget := targets[0]
		badTarget.Models = bad
		require.Equal(t, 409, h.cleanupCall(ops, "review", cleanupMap{"mode": "manual", "targets": []model.CleanupTarget{badTarget}}).Code)
	}
	empty := targets[1]
	empty.Models = []string{"safe", "keep"}
	require.Equal(t, 422, h.cleanupCall(ops, "review", cleanupMap{"mode": "manual", "targets": []model.CleanupTarget{empty}}).Code)
	plan := h.cleanupReview(ops, "manual", targets)
	require.NoError(t, h.db.Create(&model.Log{ChannelId: b.Id, ModelName: "safe", CreatedAt: common.GetTimestamp(), Type: model.LogTypeConsume}).Error)
	require.Equal(t, 409, h.cleanupCall(ops, "apply", plan).Code)
	plan = h.cleanupReview(ops, "manual", targets)
	backup := h.seedDirectChannel("backup", root.Id, "", 1, "safe")
	require.Equal(t, 409, h.cleanupCall(ops, "apply", plan).Code)
	require.NoError(t, backup.Delete())
	plan = h.cleanupReview(ops, "manual", targets)
	_, err = model.BatchUpdateChannelOwner([]int{b.Id}, root.Id)
	require.NoError(t, err)
	require.Equal(t, 403, h.cleanupCall(ops, "apply", plan).Code)
	first, err := model.GetChannelById(a.Id, true)
	require.NoError(t, err)
	require.Equal(t, a.Models, first.Models)
	_, err = model.BatchUpdateChannelOwner([]int{b.Id}, ops.Id)
	require.NoError(t, err)
	id := h.cleanupOK(ops, "apply", h.cleanupReview(ops, "manual", targets)).(cleanupMap)["id"]
	require.NoError(t, h.db.Model(b).Update("models", "keep,new").Error)
	require.Equal(t, 409, h.cleanupCall(ops, "undo", cleanupMap{"id": id}).Code)
	first, err = model.GetChannelById(a.Id, true)
	require.NoError(t, err)
	require.Equal(t, "other", first.Models)
	_, err = model.BatchUpdateChannelOwner([]int{b.Id}, root.Id)
	require.NoError(t, err)
	require.Empty(t, h.cleanupOK(ops, "history", nil))
	require.Equal(t, 403, h.cleanupCall(ops, "undo", cleanupMap{"id": id}).Code)
}

func TestChannelCleanupCannotUseManagementAsTestPermission(t *testing.T) {
	h, root, _, _, _ := cleanupTest(t)
	mgr := h.createUser("manage_only", common.RoleCommonUser)
	r, err := model.CreateAdminRole("清理", "cleanup_only", "", []string{constant.PermChannelRead, constant.PermChannelManage}, true)
	require.NoError(t, err)
	_, _, err = model.SetUserAdminRoles(mgr.Id, []int{r.Id}, root.Id, root.Username)
	require.NoError(t, err)
	mgr.Role = common.RoleAdminUser
	ch := h.seedDirectChannel("C", mgr.Id, "", 1, "a,b")
	req := cleanupMap{"ids": []int{ch.Id}, "mode": "smart"}
	require.Equal(t, 403, h.cleanupCall(mgr, "preview", req).Code)
	req["mode"] = "manual"
	require.True(t, h.cleanupCall(mgr, "preview", req).Success)
}
