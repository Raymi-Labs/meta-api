package model

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

var (
	ErrDesktopFeedbackUserNotFound = errors.New("反馈所属用户不存在，无法生成工单")
	ErrDesktopFeedbackUserDisabled = errors.New("反馈所属用户账号已被封禁，无法生成工单")
)

const (
	DesktopFeedbackPending    = "pending"
	DesktopFeedbackInProgress = "in_progress"
	DesktopFeedbackResolved   = "resolved"
)

type DesktopFeedback struct {
	ID          int64  `gorm:"primaryKey"`
	UserID      int    `gorm:"not null;uniqueIndex:idx_desktop_feedback_owner_report;index"`
	ReportID    string `gorm:"size:36;not null;uniqueIndex:idx_desktop_feedback_owner_report"`
	Description string `gorm:"type:text;not null"`
	AppVersion  string `gorm:"size:32;not null;index"`
	Platform    string `gorm:"size:16;not null;index"`
	View        string `gorm:"size:64;not null"`
	Tool        string `gorm:"size:64;not null"`
	Errors      string `gorm:"size:131072;not null"`
	Status      string `gorm:"size:16;not null;index"`
	TicketID    int    `gorm:"not null;default:0;index"`
	CreatedAt   int64  `gorm:"not null;index"`
	UpdatedAt   int64  `gorm:"not null"`
	UpdatedBy   int    `gorm:"not null;default:0"`
}

func ValidDesktopFeedbackStatus(status string) bool {
	return status == DesktopFeedbackPending || status == DesktopFeedbackInProgress || status == DesktopFeedbackResolved
}

func desktopFeedbackDB(ctx context.Context) *gorm.DB {
	// Even redacted prose can contain private information. Keep bound INSERT
	// values out of GORM error/slow-query logs as well as controller logs.
	return DB.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)}).WithContext(ctx)
}

// The unique pair is the idempotency boundary. A retry never overwrites the original report.
func CreateDesktopFeedback(ctx context.Context, row *DesktopFeedback) (*DesktopFeedback, error) {
	if err := desktopFeedbackDB(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "user_id"}, {Name: "report_id"}}, DoNothing: true,
	}).Create(row).Error; err != nil {
		return nil, err
	}
	var stored DesktopFeedback
	err := desktopFeedbackDB(ctx).Where("user_id = ? AND report_id = ?", row.UserID, row.ReportID).First(&stored).Error
	return &stored, err
}

type DesktopFeedbackFilter struct {
	Status     string
	Platform   string
	AppVersion string
	UserID     int
}

func desktopFeedbackQuery(ctx context.Context, filter DesktopFeedbackFilter) *gorm.DB {
	query := desktopFeedbackDB(ctx).Model(&DesktopFeedback{})
	if filter.Status != "" {
		query = query.Where("status = ?", filter.Status)
	}
	if filter.Platform != "" {
		query = query.Where("platform = ?", filter.Platform)
	}
	if filter.AppVersion != "" {
		query = query.Where("app_version = ?", filter.AppVersion)
	}
	if filter.UserID > 0 {
		query = query.Where("user_id = ?", filter.UserID)
	}
	return query
}

func ListDesktopFeedback(ctx context.Context, filter DesktopFeedbackFilter, offset, limit int) ([]DesktopFeedback, int64, error) {
	var total int64
	rows := make([]DesktopFeedback, 0)
	query := desktopFeedbackQuery(ctx, filter)
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := query.Order("id DESC").Offset(offset).Limit(limit).Find(&rows).Error
	return rows, total, err
}

func GetDesktopFeedback(ctx context.Context, id int64) (*DesktopFeedback, error) {
	var row DesktopFeedback
	err := desktopFeedbackDB(ctx).First(&row, id).Error
	return &row, err
}

func UpdateDesktopFeedbackStatus(ctx context.Context, id int64, status string, actor int) (*DesktopFeedback, error) {
	if !ValidDesktopFeedbackStatus(status) {
		return nil, gorm.ErrInvalidData
	}
	result := desktopFeedbackDB(ctx).Model(&DesktopFeedback{}).Where("id = ?", id).Updates(map[string]interface{}{
		"status": status, "updated_at": time.Now().Unix(), "updated_by": actor,
	})
	if result.Error != nil {
		return nil, result.Error
	}
	// MySQL may report no changed rows for a repeated update; read by ID to distinguish absence.
	return GetDesktopFeedback(ctx, id)
}

func GetDesktopFeedbackIDByTicketID(ctx context.Context, ticketID int) (int64, error) {
	if ticketID <= 0 {
		return 0, nil
	}
	var row DesktopFeedback
	err := desktopFeedbackDB(ctx).Select("id").Where("ticket_id = ?", ticketID).Order("id ASC").First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return row.ID, nil
}

// CreateTicketFromDesktopFeedback atomically converts a feedback report into at
// most one support ticket under a row lock on desktop_feedbacks. Repeated or
// concurrent calls return the already-linked ticket with created=false.
func CreateTicketFromDesktopFeedback(
	ctx context.Context,
	feedbackID int64,
	actorID int,
	buildDraft func(*DesktopFeedback) (subject, body string, err error),
) (*Ticket, *DesktopFeedback, bool, error) {
	if actorID < 0 {
		actorID = 0
	}
	var (
		ticket          *Ticket
		updatedFeedback *DesktopFeedback
		created         bool
	)
	err := desktopFeedbackDB(ctx).Transaction(func(tx *gorm.DB) error {
		var feedback DesktopFeedback
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&feedback, feedbackID).Error; err != nil {
			return err
		}
		if feedback.TicketID > 0 {
			var existing Ticket
			err := tx.First(&existing, feedback.TicketID).Error
			if err == nil {
				ticket = &existing
				updatedFeedback = &feedback
				created = false
				return nil
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
		}

		var user User
		if err := tx.Select("id", "status").First(&user, feedback.UserID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrDesktopFeedbackUserNotFound
			}
			return err
		}
		if user.Status != 1 {
			return ErrDesktopFeedbackUserDisabled
		}

		subject, body, err := buildDraft(&feedback)
		if err != nil {
			return err
		}
		subject = strings.TrimSpace(subject)
		body = strings.TrimSpace(body)
		if !ValidTicketSubject(subject) {
			return ErrTicketSubjectTooLong
		}
		if !ValidTicketMessageBody(body) {
			return ErrTicketMessageTooLong
		}
		if strings.IndexFunc(subject, unicode.IsControl) >= 0 || strings.IndexFunc(body, invalidTicketBodyRune) >= 0 {
			return errors.New("标题或内容包含无效字符")
		}

		now := time.Now().Unix()
		newTicket := &Ticket{
			UserID:          feedback.UserID,
			Subject:         subject,
			Category:        TicketCategoryOther,
			Status:          TicketStatusInProgress,
			Assignee:        actorID,
			RequestID:       "",
			UserUnread:      true,
			StaffUnread:     false,
			LastMessageAt:   now,
			StatusUpdatedAt: now,
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		if err := tx.Create(newTicket).Error; err != nil {
			return err
		}
		if err := tx.Create(&TicketMessage{
			TicketID:   newTicket.ID,
			SenderID:   feedback.UserID,
			SenderRole: TicketSenderUser,
			Body:       body,
			IsInternal: false,
			CreatedAt:  now,
		}).Error; err != nil {
			return err
		}
		if err := tx.Create(&TicketMessage{
			TicketID:   newTicket.ID,
			SenderID:   0,
			SenderRole: TicketSenderSystem,
			Event:      "created_from_desktop_feedback",
			Body:       fmt.Sprintf("管理员 #%d 从客户端反馈 #%d 生成了工单", actorID, feedback.ID),
			IsInternal: false,
			CreatedAt:  now,
		}).Error; err != nil {
			return err
		}

		nextStatus := feedback.Status
		if nextStatus == DesktopFeedbackPending {
			nextStatus = DesktopFeedbackInProgress
		}
		if err := tx.Model(&DesktopFeedback{}).Where("id = ?", feedback.ID).Updates(map[string]interface{}{
			"ticket_id":  newTicket.ID,
			"status":     nextStatus,
			"updated_at": now,
			"updated_by": actorID,
		}).Error; err != nil {
			return err
		}

		feedback.TicketID = newTicket.ID
		feedback.Status = nextStatus
		feedback.UpdatedAt = now
		feedback.UpdatedBy = actorID
		ticket = newTicket
		updatedFeedback = &feedback
		created = true
		return nil
	})
	return ticket, updatedFeedback, created, err
}
