package controller

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

var videoOperationKey = regexp.MustCompile(`^[A-Za-z0-9_.:-]{8,128}$`)

func receiptID(c *gin.Context, key string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("video/%d/%d/%d/%d/%s", c.GetInt("id"), c.GetInt("token_id"), common.GetContextKeyInt(c, constant.ContextKeyEnterpriseId), common.GetContextKeyInt(c, constant.ContextKeyEnterpriseMemberId), key))))
}

func videoReceiptError(c *gin.Context, status int, code string, message string) {
	c.JSON(status, gin.H{"error": gin.H{"code": code, "message": message}})
}

func GetVideoSubmission(c *gin.Context) {
	k := c.Param("operation_id")
	if !videoOperationKey.MatchString(k) {
		videoReceiptError(c, 400, "invalid_operation_id", "Invalid business operation ID")
		return
	}
	r, err := model.GetVideoSubmission(receiptID(c, k))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		videoReceiptError(c, 404, "receipt_not_found", "No receipt for this operation and API key")
		return
	}
	if err != nil {
		videoReceiptError(c, 503, "receipt_unavailable", "Receipt temporarily unavailable")
		return
	}
	writeVideoReceipt(c, r)
}

func writeVideoReceipt(c *gin.Context, r *model.VideoSubmission) {
	if r.State == model.VideoPreparing || r.State == model.VideoFunding {
		c.Header("Retry-After", "2")
		code := "submission_preparing"
		if time.Since(time.Unix(r.UpdatedAt, 0)) > 15*time.Minute {
			code = "submission_reconciling"
		}
		videoReceiptError(c, 409, code, "Check this operation again with the same key")
		return
	}
	task, ok, err := model.GetByTaskId(c.GetInt("id"), r.TaskID)
	if err != nil {
		videoReceiptError(c, 503, "receipt_unavailable", "Receipt temporarily unavailable")
		return
	}
	if !ok || !service.TaskPayerAllowed(c, task) || task.PrivateData.TokenId != c.GetInt("token_id") {
		videoReceiptError(c, 404, "receipt_not_found", "No accessible task for this operation")
		return
	}
	raw, _ := c.Get("token_model_limit")
	limits, _ := raw.(map[string]bool)
	if c.GetBool("token_model_limit_enabled") && !limits[task.Properties.OriginModelName] {
		videoReceiptError(c, 403, "model_denied", "Model access denied")
		return
	}
	sendVideoReceipt(c, task)
}

func sendVideoReceipt(c *gin.Context, task *model.Task) {
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, service.VideoReceipt(task))
}

// Called after token authentication, before channel selection. Only the
// request that inserted the scoped unique operation can enter billing.
func VideoSubmissionAdmission(c *gin.Context) {
	// Stop the remaining route handlers on every response except the winning claim.
	k := c.GetHeader("Idempotency-Key")
	if !videoOperationKey.MatchString(k) {
		c.Abort()
		videoReceiptError(c, 400, "invalid_operation_id", "Supply an 8-128 character Idempotency-Key")
		return
	}
	if c.ContentType() != gin.MIMEJSON {
		c.Abort()
		videoReceiptError(c, 415, "json_required", "Send an application/json video request")
		return
	}
	body, err := common.GetBodyStorage(c)
	if err != nil {
		c.Abort()
		videoReceiptError(c, 400, "invalid_body", "Cannot read video request")
		return
	}
	b, err := body.Bytes()
	if err != nil {
		c.Abort()
		videoReceiptError(c, 400, "invalid_body", "Cannot read video request")
		return
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(b))
	r := model.VideoSubmission{ID: receiptID(c, k), TaskID: model.GenerateTaskID(), Fingerprint: hash, State: model.VideoPreparing, RequestID: c.GetString(common.RequestIdKey)}
	won, err := model.ClaimVideoSubmission(&r)
	if err != nil {
		c.Abort()
		videoReceiptError(c, 503, "receipt_unavailable", "Unable to reserve video operation")
		return
	}
	if !won {
		if r.Fingerprint != hash {
			c.Abort()
			videoReceiptError(c, 409, "idempotency_conflict", "This operation was already used with a different request")
			return
		}
		c.Abort()
		writeVideoReceipt(c, &r)
		return
	}
	c.Set("video_receipt_task", r.TaskID)
	c.Next()
	// Ordinary validation/funding rejections are safe to try again. An
	// interrupted admission stays reserved for reconciliation instead.
	if c.Writer.Status() >= 400 && !c.GetBool("video_admission_ambiguous") {
		model.DB.Where("id = ? AND state = ?", r.ID, model.VideoPreparing).Delete(&model.VideoSubmission{})
	}
}

func acceptH3Dispatch(c *gin.Context, info *relaycommon.RelayInfo, t *model.Task, payload []byte, release func()) {
	t.Status = model.TaskStatusLocalVideo
	t.PrivateData.SubmissionBaseURL = info.ChannelBaseUrl
	if t.PrivateData.SubmissionBaseURL == "" {
		t.PrivateData.SubmissionBaseURL = constant.ChannelBaseURLs[info.ChannelType]
	}
	if err := model.StoreVideoSubmission(t, payload); err != nil {
		// A transaction can have committed even if the client lost its ACK.
		var receipt model.VideoSubmission
		readErr := model.DB.Where("task_id = ?", t.TaskID).First(&receipt).Error
		if readErr == nil && receipt.State == model.VideoPreparing && info.Billing != nil {
			info.Billing.Refund(c)
		} else {
			c.Set("video_admission_ambiguous", true)
		}
		videoReceiptError(c, 503, "receipt_unavailable", "Check the operation using the same key")
		return
	}
	err := service.SettleBilling(c, info, t.Quota)
	if err == nil {
		service.LogTaskConsumption(c, info)
		if t.EnterpriseId > 0 {
			_, err = model.FinalizeEnterpriseTask(t.ID)
		}
	}
	if err == nil {
		err = model.TransitionVideoSubmission(t.TaskID, model.VideoFunding, model.VideoReady)
	}
	if err != nil {
		common.SysError("video admission needs reconciliation: " + t.TaskID)
		videoReceiptError(c, 503, "submission_reconciling", "Check this operation using the same key")
		return
	}
	// Copy the task value so HTTP serialization and worker updates cannot race.
	copyTask := *t
	if startH3Dispatch(&copyTask, release) {
		c.Set("video_slot_transferred", true)
	}
	sendVideoReceipt(c, t)
}

// Queued work stays in the database when all local senders are busy.
var h3DispatchSlots = make(chan struct{}, 16)

func startH3Dispatch(t *model.Task, release func()) bool {
	select {
	case h3DispatchSlots <- struct{}{}:
		go func() {
			defer func() { <-h3DispatchSlots }()
			runH3Dispatch(t, release)
		}()
		return true
	default:
		return false
	}
}

func runH3Dispatch(t *model.Task, release func()) {
	if release != nil {
		defer release()
	}
	defer func() {
		if recover() != nil {
			common.SysError("video dispatch interrupted: " + t.TaskID)
		}
	}()
	if err := relay.DispatchH3Task(t); err != nil {
		common.SysError("video dispatch " + t.TaskID + ": " + err.Error())
	}
}

func RecoverH3Submissions() {
	for {
		recoverH3Batch()
		time.Sleep(10 * time.Second)
	}
}

func recoverH3Batch() {
	now := time.Now()
	var ready []model.VideoSubmission
	if err := model.DB.Where("state = ? AND updated_at < ?", model.VideoReady, now.Add(-30*time.Second).Unix()).Order("updated_at").Limit(16).Find(&ready).Error; err != nil {
		return
	}
	for _, r := range ready {
		t, ok, err := model.GetByOnlyTaskId(r.TaskID)
		if err != nil || !ok {
			continue
		}
		ch, err := model.GetChannelById(t.ChannelId, false)
		if err != nil {
			model.DeferVideoDispatch(t.TaskID)
			continue
		}
		slot := middleware.AcquireChannelCapacityForChannel(ch, "video-recovery-"+t.TaskID)
		if !slot.Acquired {
			model.DeferVideoDispatch(t.TaskID)
			continue
		}
		if !startH3Dispatch(t, slot.Release) {
			slot.Release()
			break
		}
	}
	var refunds []model.VideoSubmission
	if err := model.DB.Where("state = ? AND updated_at < ?", model.VideoRefundPending, now.Add(-15*time.Second).Unix()).Limit(100).Find(&refunds).Error; err == nil {
		for _, r := range refunds {
			t, ok, err := model.GetByOnlyTaskId(r.TaskID)
			if err == nil && ok {
				if err := service.CompleteRejectedVideoRefund(t); err != nil {
					common.SysError("video refund reconciliation: " + t.TaskID)
				}
			}
		}
	}
	var lost []model.VideoSubmission
	if err := model.DB.Where("state = ? AND updated_at < ?", model.VideoSending, now.Add(-15*time.Minute).Unix()).Limit(100).Find(&lost).Error; err != nil {
		return
	}
	for _, r := range lost {
		t, ok, err := model.GetByOnlyTaskId(r.TaskID)
		if err != nil || !ok {
			continue
		}
		t.Status = model.TaskStatusVideoReview
		if err = model.FinishVideoSubmission(t, model.VideoUncertain); err == nil {
			common.SysError("video provider acknowledgement needs reconciliation: " + t.TaskID)
		}
	}
}
