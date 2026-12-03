package model

import (
	"errors"
	"fmt"
	"time"

	"github.com/QuantumNous/new-api/common"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// A receipt exists before any quota reservation. Only a ready submission may
// cross the provider boundary. A crashed sender must never be replayed.
const (
	VideoRefundPending = "refund_pending"

	VideoPreparing                   = "preparing"
	VideoFunding                     = "funding"
	VideoReady                       = "ready"
	VideoSending                     = "sending"
	VideoUncertain                   = "uncertain"
	VideoDelivered                   = "delivered"
	TaskStatusLocalVideo  TaskStatus = "LOCAL_VIDEO"
	TaskStatusVideoReview TaskStatus = "VIDEO_REVIEW"
)

type VideoSubmission struct {
	ID          string `gorm:"primaryKey;size:64"`
	TaskID      string `gorm:"size:64;not null;uniqueIndex"`
	Fingerprint string `gorm:"size:64;not null"`
	RequestID   string `gorm:"size:64"`
	State       string `gorm:"size:24;index:idx_video_ready,priority:1"`
	UpdatedAt   int64  `gorm:"index:idx_video_ready,priority:2"`
	CreatedAt   int64
}

type VideoSubmissionPart struct {
	TaskID  string `gorm:"primaryKey;size:64"`
	Part    int    `gorm:"primaryKey;autoIncrement:false"`
	Payload []byte
}

func ClaimVideoSubmission(r *VideoSubmission) (bool, error) {
	result := DB.Clauses(clause.OnConflict{DoNothing: true}).Create(r)
	if result.Error != nil {
		return false, result.Error
	}
	// Some MySQL connection modes count a no-op duplicate update as affected.
	var stored VideoSubmission
	if err := DB.First(&stored, "id = ?", r.ID).Error; err != nil {
		return false, err
	}
	won := stored.TaskID == r.TaskID
	*r = stored
	return won, nil
}

func GetVideoSubmission(id string) (*VideoSubmission, error) {
	var r VideoSubmission
	err := DB.First(&r, "id = ?", id).Error
	return &r, err
}

func transitionVideoSubmission(tx *gorm.DB, id, from, to string) error {
	r := tx.Model(&VideoSubmission{}).Where("task_id = ? AND state = ?", id, from).Updates(map[string]any{"state": to, "updated_at": time.Now().Unix()})
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return errors.New("video submission phase changed")
	}
	return nil
}

func TransitionVideoSubmission(id, from, to string) error {
	return transitionVideoSubmission(DB, id, from, to)
}

func StoreVideoSubmission(task *Task, payload []byte) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := transitionVideoSubmission(tx, task.TaskID, VideoPreparing, VideoFunding); err != nil {
			return err
		}
		if err := task.insertTx(tx); err != nil {
			return err
		}
		// Bound each SQL packet even for a large inline reference image.
		const partSize = 256 * 1024
		for i := 0; len(payload) > 0; i++ {
			n := min(len(payload), partSize)
			if err := tx.Create(&VideoSubmissionPart{TaskID: task.TaskID, Part: i, Payload: payload[:n]}).Error; err != nil {
				return err
			}
			payload = payload[n:]
		}
		return nil
	})
}

func ReadVideoSubmissionPayload(id string) ([]byte, error) {
	var parts []VideoSubmissionPart
	if err := DB.Where("task_id = ?", id).Order("part").Find(&parts).Error; err != nil {
		return nil, err
	}
	var data []byte
	for i, p := range parts {
		if i != p.Part {
			return nil, fmt.Errorf("missing video payload part %d", i)
		}
		data = append(data, p.Payload...)
	}
	return data, nil
}

func FinishVideoSubmission(task *Task, state string) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := transitionVideoSubmission(tx, task.TaskID, VideoSending, state); err != nil {
			return err
		}
		updates := map[string]any{"status": task.Status, "private_data": task.PrivateData, "data": task.Data, "fail_reason": task.FailReason, "finish_time": task.FinishTime, "progress": task.Progress}
		if task.EnterpriseId > 0 && task.Status == TaskStatusFailure {
			updates["enterprise_final_quota"] = 0
			updates["enterprise_billing_pending"] = true
		}
		r := tx.Model(&Task{}).Where("id = ? AND status = ?", task.ID, TaskStatusLocalVideo).Updates(updates)
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return errors.New("video task phase changed")
		}
		return tx.Where("task_id = ?", task.TaskID).Delete(&VideoSubmissionPart{}).Error
	})
}

// A rejected paid dispatch has a durable refund intent. Commit the original
// payer, token and receipt together so a restart cannot drop or duplicate it.
func RefundRejectedVideo(t *Task) (bool, error) {
	var tokenKey string
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := transitionVideoSubmission(tx, t.TaskID, VideoRefundPending, VideoDelivered); err != nil {
			return err
		}
		if t.EnterpriseId > 0 || t.Quota == 0 {
			return nil
		}
		switch t.PrivateData.BillingSource {
		case "subscription":
			if err := postConsumeUserSubscriptionDeltaTx(tx, t.PrivateData.SubscriptionId, -int64(t.Quota)); err != nil {
				return err
			}
		case "token":
		case "wallet":
			if err := adjustUnattributedWalletQuotaTx(tx, t.UserId, t.Quota, "unattributed_credit"); err != nil {
				return err
			}
		default:
			return errors.New("unrecognized video funding source")
		}
		if t.PrivateData.TokenId <= 0 {
			return nil
		}
		var token Token
		if err := tx.Unscoped().Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND user_id = ?", t.PrivateData.TokenId, t.UserId).First(&token).Error; err != nil {
			return err
		}
		tokenKey = token.Key
		if token.PackageEnabled {
			return refundTokenPackageTx(tx.Unscoped(), &token, t.Quota)
		}
		return tx.Unscoped().Model(&token).Updates(map[string]any{"remain_quota": gorm.Expr("remain_quota + ?", t.Quota), "used_quota": gorm.Expr("used_quota - ?", t.Quota), "accessed_time": time.Now().Unix()}).Error
	})
	if err != nil {
		return false, err
	}
	if common.RedisEnabled {
		if err := invalidateUserCache(t.UserId); err != nil {
			common.SysError(err.Error())
		}
		if tokenKey != "" {
			if err := cacheDeleteToken(tokenKey); err != nil {
				common.SysError(err.Error())
			}
		}
	}
	return true, nil
}

// Move a blocked channel behind other ready work in the next recovery batch.
func DeferVideoDispatch(taskID string) {
	if err := DB.Model(&VideoSubmission{}).Where("task_id = ? AND state = ?", taskID, VideoReady).Update("updated_at", time.Now().Unix()).Error; err != nil {
		common.SysError("defer video dispatch: " + err.Error())
	}
}
