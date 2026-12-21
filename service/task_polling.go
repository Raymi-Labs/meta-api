package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"

	"github.com/samber/lo"
)

// TaskPollingAdaptor 定义轮询所需的最小适配器接口，避免 service -> relay 的循环依赖
type TaskPollingAdaptor interface {
	Init(info *relaycommon.RelayInfo)
	FetchTask(baseURL string, key string, body map[string]any, proxy string) (*http.Response, error)
	ParseTaskResult(body []byte) (*relaycommon.TaskInfo, error)
	// AdjustBillingOnComplete 在任务到达终态（成功/失败）时由轮询循环调用。
	// 返回正数触发差额结算（补扣/退还），返回 0 保持预扣费金额不变。
	AdjustBillingOnComplete(task *model.Task, taskResult *relaycommon.TaskInfo) int
}

// GetTaskAdaptorFunc 由 main 包注入，用于获取指定平台的任务适配器。
// 打破 service -> relay -> relay/channel -> service 的循环依赖。
var GetTaskAdaptorFunc func(platform constant.TaskPlatform) TaskPollingAdaptor

// AcquireTaskPollingChannelCapacityFunc 由 main 包注入，复用渠道容量原子准入器，
// 避免 service -> middleware 的循环依赖。未注入时保持旧行为（直接放行）。
var AcquireTaskPollingChannelCapacityFunc func(channel *model.Channel, requestID string) (release func(), acquired bool)

// TaskPollingRelayInfo only accepts the persisted task owner, never query
// parameters or client headers. A new value is used for each task/batch.
func TaskPollingRelayInfo(ch *model.Channel, userID int, key string) *relaycommon.RelayInfo {
	return &relaycommon.RelayInfo{UserId: userID, ChannelMeta: &relaycommon.ChannelMeta{
		ChannelType: ch.Type, ChannelId: ch.Id, ChannelBaseUrl: ch.GetBaseURL(),
		ApiKey: key, ChannelSetting: ch.GetSetting(), HeadersOverride: ch.GetHeaderOverride(),
	}}
}

func acquireTaskPollingChannelCapacity(ctx context.Context, channel *model.Channel, requestKind string) (func(), bool) {
	if channel == nil || IsChannelRateLimitCoolingDown(channel) {
		return nil, false
	}
	if AcquireTaskPollingChannelCapacityFunc == nil {
		return nil, true
	}
	release, acquired := AcquireTaskPollingChannelCapacityFunc(
		channel,
		fmt.Sprintf("task-poll:%s:%d:%d", requestKind, channel.Id, time.Now().UnixNano()),
	)
	if !acquired {
		logger.LogDebug(ctx, fmt.Sprintf("skip %s polling for channel #%d: capacity unavailable", requestKind, channel.Id))
	}
	return release, acquired
}

func recordTaskPollingRateLimit(ctx context.Context, channel *model.Channel, resp *http.Response) {
	recordPollingLimit(ctx, channel, resp, "")
}

// Keep backoff for an accepted job separate from rejection of new submits.
// A busy generation queue must not prevent collecting a completed result.
func grokPollCircuitKey(channelID int, upstream string) string {
	return "poll:" + channelModelCircuitKey(channelID, upstream)
}

func recordPollingLimit(ctx context.Context, ch *model.Channel, resp *http.Response, upstream string) {
	if ch == nil || resp == nil || resp.StatusCode != http.StatusTooManyRequests {
		return
	}
	retryAfter := ParseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
	if ch.Type == constant.ChannelTypeXai && ch.Id > 0 && upstream != "" && resp.Body != nil {
		const maxErrorBody = 16 << 10
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody+1))
		if err == nil && len(body) <= maxErrorBody && grokMediaLimitModel(string(body)) == upstream {
			cooldown := normalizeRateLimitCooldown(retryAfter)
			extendCircuitDeadline(grokPollCircuitKey(ch.Id, upstream), cooldown)
			extendModelRateLimit(ch.Id, upstream, cooldown)
			logger.LogInfo(ctx, fmt.Sprintf("task polling model rate limit: channel=%d model=%s ttl=%ds", ch.Id, upstream, retryAfterSeconds(cooldown)))
			return
		}
	}
	apiErr := types.NewOpenAIError(fmt.Errorf("task polling upstream rate limited"), types.ErrorCodeBadResponseStatusCode, resp.StatusCode)
	apiErr.UpstreamStatusCode = resp.StatusCode
	apiErr.RetryAfter = retryAfter
	cooldown := RecordChannelRateLimitCooldown(nil, ch, apiErr)
	logger.LogInfo(ctx, fmt.Sprintf("task polling rate limit cooldown set: channel=%d ttl=%ds", ch.Id, retryAfterSeconds(cooldown)))
}

// sweepTimedOutTasks 在主轮询之前独立清理超时任务。
// 每次最多处理 100 条，剩余的下个周期继续处理。
// 使用 per-task CAS (UpdateWithStatus) 防止覆盖被正常轮询已推进的任务。
func sweepTimedOutTasks(ctx context.Context) {
	if constant.TaskTimeoutMinutes <= 0 {
		return
	}
	cutoff := time.Now().Unix() - int64(constant.TaskTimeoutMinutes)*60
	tasks := model.GetTimedOutUnfinishedTasks(cutoff, 100)
	if len(tasks) == 0 {
		return
	}

	const legacyTaskCutoff int64 = 1740182400 // 2026-02-22 00:00:00 UTC
	reason := fmt.Sprintf("任务超时（%d分钟）", constant.TaskTimeoutMinutes)
	legacyReason := "任务超时（旧系统遗留任务，不进行退款，请联系管理员）"
	now := time.Now().Unix()
	timedOutCount := 0

	for _, task := range tasks {
		isLegacy := task.SubmitTime > 0 && task.SubmitTime < legacyTaskCutoff

		oldStatus := task.Status
		task.Status = model.TaskStatusFailure
		task.Progress = "100%"
		task.FinishTime = now
		if isLegacy {
			task.FailReason = legacyReason
		} else {
			task.FailReason = reason
		}

		won, err := task.UpdateWithStatus(oldStatus)
		if err != nil {
			logger.LogError(ctx, fmt.Sprintf("sweepTimedOutTasks CAS update error for task %s: %v", task.TaskID, err))
			continue
		}
		if !won {
			logger.LogInfo(ctx, fmt.Sprintf("sweepTimedOutTasks: task %s already transitioned, skip", task.TaskID))
			continue
		}
		timedOutCount++
		if !isLegacy && task.Quota != 0 {
			RefundTaskQuota(ctx, task, reason)
		}
	}

	if timedOutCount > 0 {
		logger.LogInfo(ctx, fmt.Sprintf("sweepTimedOutTasks: timed out %d tasks", timedOutCount))
	}
}

// TaskPollingLoop 主轮询循环，每 15 秒检查一次未完成的任务
func TaskPollingLoop() {
	for {
		time.Sleep(time.Duration(15) * time.Second)
		common.SysLog("任务进度轮询开始")
		ctx := context.TODO()
		sweepTimedOutTasks(ctx)
		allTasks := model.GetAllUnFinishSyncTasks(constant.TaskQueryLimit)
		platformTask := make(map[constant.TaskPlatform][]*model.Task)
		for _, t := range allTasks {
			platformTask[t.Platform] = append(platformTask[t.Platform], t)
		}
		for platform, tasks := range platformTask {
			if len(tasks) == 0 {
				continue
			}
			taskChannelM := make(map[int][]string)
			taskM := make(map[string]*model.Task)
			nullTaskIds := make([]int64, 0)
			for _, task := range tasks {
				upstreamID := task.GetUpstreamTaskID()
				if upstreamID == "" {
					if task.EnterpriseId > 0 {
						logger.LogError(ctx, fmt.Sprintf("enterprise task %d missing upstream ID; keep billing evidence for reconciliation", task.ID))
						continue
					}
					// 统计失败的未完成任务
					nullTaskIds = append(nullTaskIds, task.ID)
					continue
				}
				if task.EnterpriseId > 0 {
					// Upstream task IDs are only unique within a provider account.
					// Do not let a personal/other-company row overwrite this payer.
					DispatchPlatformUpdate(platform, map[int][]string{task.ChannelId: {upstreamID}}, map[string]*model.Task{upstreamID: task})
					continue
				}
				taskM[upstreamID] = task
				taskChannelM[task.ChannelId] = append(taskChannelM[task.ChannelId], upstreamID)
			}
			if len(nullTaskIds) > 0 {
				err := model.TaskBulkUpdateByID(nullTaskIds, map[string]any{
					"status":   "FAILURE",
					"progress": "100%",
				})
				if err != nil {
					logger.LogError(ctx, fmt.Sprintf("Fix null task_id task error: %v", err))
				} else {
					logger.LogInfo(ctx, fmt.Sprintf("Fix null task_id task success: %v", nullTaskIds))
				}
			}
			if len(taskChannelM) == 0 {
				continue
			}

			DispatchPlatformUpdate(platform, taskChannelM, taskM)
		}
		common.SysLog("任务进度轮询完成")
	}
}

// DispatchPlatformUpdate 按平台分发轮询更新
func DispatchPlatformUpdate(platform constant.TaskPlatform, taskChannelM map[int][]string, taskM map[string]*model.Task) {
	switch platform {
	case constant.TaskPlatformMidjourney:
		// MJ 轮询由其自身处理，这里预留入口
	case constant.TaskPlatformSuno:
		_ = UpdateSunoTasks(context.Background(), taskChannelM, taskM)
	default:
		if err := UpdateVideoTasks(context.Background(), platform, taskChannelM, taskM); err != nil {
			common.SysLog(fmt.Sprintf("UpdateVideoTasks fail: %s", err))
		}
	}
}

// UpdateSunoTasks 按渠道更新所有 Suno 任务
func UpdateSunoTasks(ctx context.Context, taskChannelM map[int][]string, taskM map[string]*model.Task) error {
	for channelId, taskIds := range taskChannelM {
		err := updateSunoTasks(ctx, channelId, taskIds, taskM)
		if err != nil {
			logger.LogError(ctx, fmt.Sprintf("渠道 #%d 更新异步任务失败: %s", channelId, err.Error()))
		}
	}
	return nil
}

func updateSunoTasks(ctx context.Context, channelId int, taskIds []string, taskM map[string]*model.Task) error {
	logger.LogInfo(ctx, fmt.Sprintf("渠道 #%d 未完成的任务有: %d", channelId, len(taskIds)))
	if len(taskIds) == 0 {
		return nil
	}
	ch, err := model.CacheGetChannel(channelId)
	if err != nil {
		common.SysLog(fmt.Sprintf("CacheGetChannel: %v", err))
		// Collect DB primary key IDs for bulk update (taskIds are upstream IDs, not task_id column values)
		var failedIDs []int64
		for _, upstreamID := range taskIds {
			if t, ok := taskM[upstreamID]; ok {
				if t.EnterpriseId > 0 {
					logger.LogError(ctx, fmt.Sprintf("enterprise task %s channel unavailable; preserving pending outcome", t.TaskID))
					continue
				}
				failedIDs = append(failedIDs, t.ID)
			}
		}
		err = model.TaskBulkUpdateByID(failedIDs, map[string]any{
			"fail_reason": fmt.Sprintf("获取渠道信息失败，请联系管理员，渠道ID：%d", channelId),
			"status":      "FAILURE",
			"progress":    "100%",
		})
		if err != nil {
			common.SysLog(fmt.Sprintf("UpdateSunoTask error: %v", err))
		}
		return err
	}
	// One batch must not combine owners or credentials: both may be used by
	// channel header overrides, and saved keys survive channel key rotation.
	type batchIdentity struct {
		userID  int
		baseURL string
		key     string
	}
	batches := make(map[batchIdentity][]string)
	for _, id := range taskIds {
		task := taskM[id]
		if task == nil {
			continue
		}
		key := ch.Key
		if task.PrivateData.Key != "" {
			key = task.PrivateData.Key
		}
		identity := batchIdentity{userID: task.UserId, key: key, baseURL: EnterpriseTaskChannel(ch, task).GetBaseURL()}
		batches[identity] = append(batches[identity], id)
	}
	var batchErr error
	for identity, ids := range batches {
		batchChannel := *ch
		batchChannel.BaseURL = &identity.baseURL
		if err := updateSunoBatch(ctx, &batchChannel, ids, taskM, identity.userID, identity.key); err != nil {
			batchErr = err
		}
	}
	return batchErr
}

func updateSunoBatch(ctx context.Context, ch *model.Channel, taskIds []string, taskM map[string]*model.Task, userID int, key string) error {
	adaptor := GetTaskAdaptorFunc(constant.TaskPlatformSuno)
	if adaptor == nil {
		return errors.New("adaptor not found")
	}
	adaptor.Init(TaskPollingRelayInfo(ch, userID, key))
	releaseSlot, acquired := acquireTaskPollingChannelCapacity(ctx, ch, "suno")
	if !acquired {
		return nil
	}
	if releaseSlot != nil {
		defer releaseSlot()
	}

	proxy := ch.GetSetting().Proxy
	resp, err := adaptor.FetchTask(ch.GetBaseURL(), key, map[string]any{
		"ids": taskIds,
	}, proxy)
	if err != nil {
		common.SysLog(fmt.Sprintf("Get Task Do req error: %v", err))
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		recordTaskPollingRateLimit(ctx, ch, resp)
		logger.LogError(ctx, fmt.Sprintf("Get Task status code: %d", resp.StatusCode))
		return fmt.Errorf("Get Task status code: %d", resp.StatusCode)
	}
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		common.SysLog(fmt.Sprintf("Get Suno Task parse body error: %v", err))
		return err
	}
	var responseItems dto.TaskResponse[[]dto.SunoDataResponse]
	err = common.Unmarshal(responseBody, &responseItems)
	if err != nil {
		logger.LogError(ctx, fmt.Sprintf("Get Suno Task parse body error2: %v, body: %s", err, string(responseBody)))
		return err
	}
	if !responseItems.IsSuccess() {
		common.SysLog(fmt.Sprintf("渠道 #%d 未完成的任务有: %d, 成功获取到任务数: %s", ch.Id, len(taskIds), string(responseBody)))
		return err
	}

	batchTaskIDs := make(map[string]struct{}, len(taskIds))
	for _, id := range taskIds {
		batchTaskIDs[id] = struct{}{}
	}
	for _, responseItem := range responseItems.Data {
		if _, requested := batchTaskIDs[responseItem.TaskID]; !requested {
			continue
		}
		task := taskM[responseItem.TaskID]
		if task == nil || task.Status == model.TaskStatusFailure || task.Status == model.TaskStatusSuccess || !taskNeedsUpdate(task, responseItem) {
			continue
		}

		previousStatus := task.Status
		task.Status = lo.If(model.TaskStatus(responseItem.Status) != "", model.TaskStatus(responseItem.Status)).Else(task.Status)
		task.FailReason = lo.If(responseItem.FailReason != "", responseItem.FailReason).Else(task.FailReason)
		task.SubmitTime = lo.If(responseItem.SubmitTime != 0, responseItem.SubmitTime).Else(task.SubmitTime)
		task.StartTime = lo.If(responseItem.StartTime != 0, responseItem.StartTime).Else(task.StartTime)
		task.FinishTime = lo.If(responseItem.FinishTime != 0, responseItem.FinishTime).Else(task.FinishTime)
		if responseItem.FailReason != "" || task.Status == model.TaskStatusFailure {
			logger.LogInfo(ctx, task.TaskID+" 构建失败，"+task.FailReason)
			task.Progress = "100%"
			task.Status = model.TaskStatusFailure
		}
		if responseItem.Status == model.TaskStatusSuccess {
			task.Progress = "100%"
		}
		task.Data = responseItem.Data

		won, updateErr := task.UpdateWithStatus(previousStatus)
		if updateErr != nil {
			return updateErr
		}
		if !won {
			continue
		}
		if task.EnterpriseId > 0 && (task.Status == model.TaskStatusSuccess || task.Status == model.TaskStatusFailure) {
			if err := finalizeEnterpriseTask(ctx, task); err != nil {
				return err
			}
		} else if task.EnterpriseId <= 0 && task.Status == model.TaskStatusFailure {
			RefundTaskQuota(ctx, task, task.FailReason)
		}
	}
	return nil
}

// taskNeedsUpdate 检查 Suno 任务是否需要更新
func taskNeedsUpdate(oldTask *model.Task, newTask dto.SunoDataResponse) bool {
	if oldTask.SubmitTime != newTask.SubmitTime {
		return true
	}
	if oldTask.StartTime != newTask.StartTime {
		return true
	}
	if oldTask.FinishTime != newTask.FinishTime {
		return true
	}
	if string(oldTask.Status) != newTask.Status {
		return true
	}
	if oldTask.FailReason != newTask.FailReason {
		return true
	}

	if (oldTask.Status == model.TaskStatusFailure || oldTask.Status == model.TaskStatusSuccess) && oldTask.Progress != "100%" {
		return true
	}

	oldData, _ := common.Marshal(oldTask.Data)
	newData, _ := common.Marshal(newTask.Data)

	sort.Slice(oldData, func(i, j int) bool {
		return oldData[i] < oldData[j]
	})
	sort.Slice(newData, func(i, j int) bool {
		return newData[i] < newData[j]
	})

	if string(oldData) != string(newData) {
		return true
	}
	return false
}

// UpdateVideoTasks 按渠道更新所有视频任务
func UpdateVideoTasks(ctx context.Context, platform constant.TaskPlatform, taskChannelM map[int][]string, taskM map[string]*model.Task) error {
	for channelId, taskIds := range taskChannelM {
		if err := updateVideoTasks(ctx, platform, channelId, taskIds, taskM); err != nil {
			logger.LogError(ctx, fmt.Sprintf("Channel #%d failed to update video async tasks: %s", channelId, err.Error()))
		}
	}
	return nil
}

func updateVideoTasks(ctx context.Context, platform constant.TaskPlatform, channelId int, taskIds []string, taskM map[string]*model.Task) error {
	logger.LogInfo(ctx, fmt.Sprintf("Channel #%d pending video tasks: %d", channelId, len(taskIds)))
	if len(taskIds) == 0 {
		return nil
	}
	cacheGetChannel, err := model.CacheGetChannel(channelId)
	if err != nil {
		// Collect DB primary key IDs for bulk update (taskIds are upstream IDs, not task_id column values)
		var failedIDs []int64
		for _, upstreamID := range taskIds {
			if t, ok := taskM[upstreamID]; ok {
				if t.EnterpriseId > 0 {
					logger.LogError(ctx, fmt.Sprintf("enterprise task %s channel unavailable; preserving pending outcome", t.TaskID))
					continue
				}
				failedIDs = append(failedIDs, t.ID)
			}
		}
		errUpdate := model.TaskBulkUpdateByID(failedIDs, map[string]any{
			"fail_reason": fmt.Sprintf("Failed to get channel info, channel ID: %d", channelId),
			"status":      "FAILURE",
			"progress":    "100%",
		})
		if errUpdate != nil {
			common.SysLog(fmt.Sprintf("UpdateVideoTask error: %v", errUpdate))
		}
		return fmt.Errorf("CacheGetChannel failed: %w", err)
	}
	adaptor := GetTaskAdaptorFunc(platform)
	if adaptor == nil {
		return fmt.Errorf("video adaptor not found")
	}
	for _, taskId := range taskIds {
		if err := updateVideoSingleTask(ctx, adaptor, cacheGetChannel, taskId, taskM); err != nil {
			logger.LogError(ctx, fmt.Sprintf("Failed to update video task %s: %s", taskId, err.Error()))
		}
	}
	return nil
}

func updateVideoSingleTask(ctx context.Context, adaptor TaskPollingAdaptor, ch *model.Channel, taskId string, taskM map[string]*model.Task) error {

	task := taskM[taskId]
	if task == nil {
		logger.LogError(ctx, fmt.Sprintf("Task %s not found in taskM", taskId))
		return fmt.Errorf("task %s not found", taskId)
	}
	ch = EnterpriseTaskChannel(ch, task)
	upstream := task.Properties.UpstreamModelName
	if ch.Type == constant.ChannelTypeXai {
		if upstream == "" {
			upstream = ResolveChannelUpstreamModel(ch, task.Properties.OriginModelName)
		}
		if upstream != "" && isChannelModelCircuitKeyOpen(grokPollCircuitKey(ch.Id, upstream)) {
			return nil
		}
	}
	baseURL := constant.ChannelBaseURLs[ch.Type]
	if ch.GetBaseURL() != "" {
		baseURL = ch.GetBaseURL()
	}
	proxy := ch.GetSetting().Proxy

	key := ch.Key

	privateData := task.PrivateData
	if privateData.Key != "" {
		key = privateData.Key
	}
	adaptor.Init(TaskPollingRelayInfo(ch, task.UserId, key))
	releaseSlot, acquired := acquireTaskPollingChannelCapacity(ctx, ch, "video")
	if !acquired {
		return nil
	}
	if releaseSlot != nil {
		defer releaseSlot()
	}

	resp, err := adaptor.FetchTask(baseURL, key, map[string]any{
		"task_id":        task.GetUpstreamTaskID(),
		"action":         task.Action,
		"upstream_model": task.Properties.UpstreamModelName,
	}, proxy)
	if err != nil {
		return fmt.Errorf("fetchTask failed for task %s: %w", taskId, err)
	}
	if resp == nil {
		return fmt.Errorf("empty query response for task %s", taskId)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		recordPollingLimit(ctx, ch, resp, upstream)
		return fmt.Errorf("fetchTask returned status %d for task %s", resp.StatusCode, taskId)
	}
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("readAll failed for task %s: %w", taskId, err)
	}

	logger.LogDebug(ctx, fmt.Sprintf("updateVideoSingleTask response: %s", string(responseBody)))

	taskResult := &relaycommon.TaskInfo{}
	var taskData []byte
	// try parse as New API response format
	var responseItems dto.TaskResponse[model.Task]
	if err = common.Unmarshal(responseBody, &responseItems); err == nil && responseItems.IsSuccess() {
		logger.LogDebug(ctx, fmt.Sprintf("updateVideoSingleTask parsed as new api response format: %+v", responseItems))
		t := responseItems.Data
		taskResult.TaskID = t.TaskID
		taskResult.Status = string(t.Status)
		taskResult.Url = t.GetResultURL()
		taskResult.Progress = t.Progress
		taskResult.Reason = t.FailReason
		taskData = t.Data
	} else if taskResult, err = adaptor.ParseTaskResult(responseBody); err != nil {
		return fmt.Errorf("parseTaskResult failed for task %s: %w", taskId, err)
	} else {
		taskData = redactVideoResponseBody(responseBody)
	}
	return ApplyVideoTaskResult(ctx, adaptor, task, taskResult, taskData)
}

// ApplyVideoTaskResult is shared by background polling and realtime fetch.
// It consumes an already fetched result, so callers keep their existing capacity
// lease and never need a second upstream request to settle a terminal status.
func ApplyVideoTaskResult(ctx context.Context, adaptor TaskPollingAdaptor, task *model.Task, taskResult *relaycommon.TaskInfo, taskData []byte) error {
	if task == nil || taskResult == nil {
		return errors.New("missing task result")
	}
	if task.Status == model.TaskStatusSuccess || task.Status == model.TaskStatusFailure {
		if task.EnterpriseId > 0 {
			return finalizeEnterpriseTask(ctx, task)
		}
		return nil
	}
	original := *task
	snap := task.Snapshot()
	task.Data = taskData

	now := time.Now().Unix()
	if taskResult.Status == "" {
		taskResult = relaycommon.FailTaskInfo("upstream returned empty status")
	}

	shouldRefund := false
	shouldSettle := false
	quota := task.Quota

	task.Status = model.TaskStatus(taskResult.Status)
	switch taskResult.Status {
	case model.TaskStatusSubmitted:
		task.Progress = taskcommon.ProgressSubmitted
	case model.TaskStatusQueued:
		task.Progress = taskcommon.ProgressQueued
	case model.TaskStatusInProgress:
		task.Progress = taskcommon.ProgressInProgress
		if task.StartTime == 0 {
			task.StartTime = now
		}
	case model.TaskStatusSuccess:
		task.Progress = taskcommon.ProgressComplete
		if task.FinishTime == 0 {
			task.FinishTime = now
		}
		if strings.HasPrefix(taskResult.Url, "data:") {
			// The response body is redacted before persistence. Fetch the bytes again via the content proxy.
			task.PrivateData.ResultURL = taskcommon.BuildProxyURL(task.TaskID)
		} else if taskResult.Url != "" {
			// Direct upstream URL (e.g. Kling, Ali, Doubao, etc.)
			task.PrivateData.ResultURL = taskResult.Url
		} else {
			// No URL from adaptor — construct proxy URL using public task ID
			task.PrivateData.ResultURL = taskcommon.BuildProxyURL(task.TaskID)
		}
		shouldSettle = true
	case model.TaskStatusFailure:
		logger.LogJson(ctx, fmt.Sprintf("Task %s failed", task.TaskID), task)
		task.Status = model.TaskStatusFailure
		task.Progress = taskcommon.ProgressComplete
		if task.FinishTime == 0 {
			task.FinishTime = now
		}
		task.FailReason = taskResult.Reason
		logger.LogInfo(ctx, fmt.Sprintf("Task %s failed: %s", task.TaskID, task.FailReason))
		taskResult.Progress = taskcommon.ProgressComplete
		if quota != 0 {
			shouldRefund = true
		}
	default:
		*task = original
		return fmt.Errorf("unknown task status %s for task %s", taskResult.Status, task.TaskID)
	}
	if taskResult.Progress != "" {
		task.Progress = taskResult.Progress
	}

	if task.EnterpriseId > 0 && (shouldSettle || shouldRefund || task.Status == model.TaskStatusFailure) {
		task.EnterpriseBillingPending = true
		task.EnterpriseFinalQuota = int64(task.Quota)
		if task.Status == model.TaskStatusFailure {
			task.EnterpriseFinalQuota = 0
		} else {
			settleTaskBillingOnComplete(ctx, adaptor, task, taskResult)
		}
	}
	isDone := task.Status == model.TaskStatusSuccess || task.Status == model.TaskStatusFailure
	if isDone && snap.Status != task.Status {
		won, err := task.UpdateWithStatus(snap.Status)
		if err != nil {
			*task = original
			return fmt.Errorf("update task %s: %w", task.TaskID, err)
		} else if !won {
			logger.LogWarn(ctx, fmt.Sprintf("Task %s already transitioned by another process, skip billing", task.TaskID))
			*task = original
			return nil
		}
	} else if !snap.Equal(task.Snapshot()) {
		if won, err := task.UpdateWithStatus(snap.Status); err != nil {
			*task = original
			return fmt.Errorf("update task %s: %w", task.TaskID, err)
		} else if !won {
			*task = original
		}
	} else {
		// No changes, skip update
		logger.LogDebug(ctx, fmt.Sprintf("No update needed for task %s", task.TaskID))
	}

	if task.EnterpriseId > 0 && isDone {
		return finalizeEnterpriseTask(ctx, task)
	}
	if shouldSettle {
		settleTaskBillingOnComplete(ctx, adaptor, task, taskResult)
		if task.Quota != quota {
			// Settlement runs only for the terminal CAS winner. Persist only its
			// amount, without replacing the status/result written by that CAS.
			if err := model.DB.Model(&model.Task{}).Where("id = ? AND status = ?", task.ID, model.TaskStatusSuccess).Update("quota", task.Quota).Error; err != nil {
				logger.LogError(ctx, fmt.Sprintf("Task %s funding settled but quota persistence failed; manual reconciliation required: %s", task.TaskID, err))
				return fmt.Errorf("save settled quota for task %s: %w", task.TaskID, err)
			}
		}
	}
	if shouldRefund {
		RefundTaskQuota(ctx, task, task.FailReason)
	}

	return nil
}

func RedactVideoTaskResponse(body []byte) []byte {
	return redactVideoResponseBody(body)
}

func redactVideoResponseBody(body []byte) []byte {
	var m map[string]any
	if err := common.Unmarshal(body, &m); err != nil {
		return body
	}
	resp, _ := m["response"].(map[string]any)
	if resp != nil {
		delete(resp, "bytesBase64Encoded")
		if v, ok := resp["video"].(string); ok {
			resp["video"] = truncateBase64(v)
		}
		if vs, ok := resp["videos"].([]any); ok {
			for i := range vs {
				if vm, ok := vs[i].(map[string]any); ok {
					delete(vm, "bytesBase64Encoded")
				}
			}
		}
	}
	b, err := common.Marshal(m)
	if err != nil {
		return body
	}
	return b
}

func truncateBase64(s string) string {
	const maxKeep = 256
	if len(s) <= maxKeep {
		return s
	}
	return s[:maxKeep] + "..."
}

// settleTaskBillingOnComplete 任务完成时的统一计费调整。
// 优先级：1. adaptor.AdjustBillingOnComplete 返回正数 → 使用 adaptor 计算的额度
//
//  2. taskResult.TotalTokens > 0 → 按 token 重算
//  3. 都不满足 → 保持预扣额度不变
func settleTaskBillingOnComplete(ctx context.Context, adaptor TaskPollingAdaptor, task *model.Task, taskResult *relaycommon.TaskInfo) {
	if bc := task.PrivateData.BillingContext; bc != nil && bc.H3VideoHold != nil {
		hold := bc.H3VideoHold
		seconds := 0
		if n := taskResult.InputVideoSeconds; n != nil && *n >= 0 && *n <= relaycommon.H3MaxInputSeconds {
			seconds = *n
		} else {
			logger.LogWarn(ctx, fmt.Sprintf("H3 task %s has no valid input_seconds; releasing the unverified input-video charge", task.TaskID))
		}
		actual, err := billingexpr.QuotaRoundChecked(float64(hold.BaseQuota) + float64(seconds)*hold.QuotaPerSecond)
		if err != nil || actual > task.Quota {
			logger.LogError(ctx, fmt.Sprintf("invalid H3 input hold on task %s", task.TaskID))
			return
		}
		RecalculateTaskQuota(ctx, task, actual, "H3参考视频实际输入秒数")
		return
	}
	// 0. 按次计费的任务不做差额结算
	if bc := task.PrivateData.BillingContext; bc != nil && bc.PerCallBilling {
		logger.LogInfo(ctx, fmt.Sprintf("任务 %s 按次计费，跳过差额结算", task.TaskID))
		return
	}
	// 1. 优先让 adaptor 决定最终额度
	if actualQuota := adaptor.AdjustBillingOnComplete(task, taskResult); actualQuota > 0 {
		RecalculateTaskQuota(ctx, task, actualQuota, "adaptor计费调整")
		return
	}
	// 2. 回退到 token 重算
	if taskResult.TotalTokens > 0 {
		RecalculateTaskQuotaByTokens(ctx, task, taskResult.TotalTokens)
		return
	}
	// 3. 无调整，保持预扣额度
}
