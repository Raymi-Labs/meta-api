package model

import (
	"context"
	"errors"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const (
	PartnerApplicationPending   = "pending"
	PartnerApplicationContacted = "contacted"
	PartnerApplicationApproved  = "approved"
	PartnerApplicationRejected  = "rejected"
)

var (
	ErrPartnerApplicationNotFound        = errors.New("供货商申请不存在")
	ErrPartnerApplicationLimitReached    = errors.New("供货商申请数量已达上限，请稍后再试")
	ErrPartnerApplicationUserUnavailable = errors.New("账号状态无效，无法提交供货商申请")
)

type PartnerApplication struct {
	ID          int64  `gorm:"primaryKey"`
	UserID      int    `gorm:"not null;index"`
	SiteName    string `gorm:"size:100;not null"`
	SiteURL     string `gorm:"size:500;not null"`
	ContactType string `gorm:"size:16;not null"`
	Contact     string `gorm:"size:200;not null"`
	Note        string `gorm:"type:text;not null"`
	GroupsJSON  string `gorm:"column:groups_json;size:131072;not null"`
	Platforms   string `gorm:"size:512;not null;index"`
	Status      string `gorm:"size:16;not null;index"`
	AdminNote   string `gorm:"type:text;not null"`
	ReviewerID  int    `gorm:"not null;default:0"`
	ReviewedAt  int64  `gorm:"not null;default:0"`
	CreatedAt   int64  `gorm:"not null;index"`
	UpdatedAt   int64  `gorm:"not null"`
}

func (PartnerApplication) TableName() string { return "partner_applications" }

func ValidPartnerApplicationStatus(status string) bool {
	switch status {
	case PartnerApplicationPending, PartnerApplicationContacted, PartnerApplicationApproved, PartnerApplicationRejected:
		return true
	default:
		return false
	}
}

func partnerApplicationDB(ctx context.Context) *gorm.DB {
	// Application fields include contact details; never put bound values in SQL logs.
	return DB.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)}).WithContext(ctx)
}

func CreatePartnerApplication(ctx context.Context, row *PartnerApplication, now time.Time) error {
	return partnerApplicationDB(ctx).Transaction(func(tx *gorm.DB) error {
		var user User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "status").First(&user, row.UserID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrPartnerApplicationUserUnavailable
			}
			return err
		}
		if user.Status != common.UserStatusEnabled {
			return ErrPartnerApplicationUserUnavailable
		}

		var pendingCount, dailyCount int64
		if err := tx.Model(&PartnerApplication{}).Where("user_id = ? AND status = ?", row.UserID, PartnerApplicationPending).Count(&pendingCount).Error; err != nil {
			return err
		}
		if pendingCount >= 10 {
			return ErrPartnerApplicationLimitReached
		}
		if err := tx.Model(&PartnerApplication{}).Where("user_id = ? AND created_at > ?", row.UserID, now.Add(-24*time.Hour).Unix()).Count(&dailyCount).Error; err != nil {
			return err
		}
		if dailyCount >= 5 {
			return ErrPartnerApplicationLimitReached
		}
		return tx.Create(row).Error
	})
}

func ListUserPartnerApplications(ctx context.Context, userID, offset, limit int) ([]PartnerApplication, int64, error) {
	var total int64
	rows := make([]PartnerApplication, 0)
	query := partnerApplicationDB(ctx).Model(&PartnerApplication{}).Where("user_id = ?", userID)
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := query.Order("id DESC").Offset(offset).Limit(limit).Find(&rows).Error
	return rows, total, err
}

type PartnerApplicationAdminFilter struct {
	Status   string
	Platform string
	Keyword  string
	UserID   int
}

type PartnerApplicationAdminRecord struct {
	PartnerApplication
	Username string `gorm:"column:username"`
}

func partnerApplicationAdminQuery(ctx context.Context, filter PartnerApplicationAdminFilter) *gorm.DB {
	query := partnerApplicationDB(ctx).Table("partner_applications").
		Select("partner_applications.*, users.username AS username").
		Joins("LEFT JOIN users ON users.id = partner_applications.user_id")
	if filter.Status != "" {
		query = query.Where("partner_applications.status = ?", filter.Status)
	}
	if filter.Platform != "" {
		query = query.Where("partner_applications.platforms LIKE ? ESCAPE '!'", buildContainsLikePattern(","+filter.Platform+","))
	}
	if filter.Keyword != "" {
		pattern := buildContainsLikePattern(filter.Keyword)
		query = query.Where("(partner_applications.site_name LIKE ? ESCAPE '!' OR partner_applications.contact LIKE ? ESCAPE '!')", pattern, pattern)
	}
	if filter.UserID > 0 {
		query = query.Where("partner_applications.user_id = ?", filter.UserID)
	}
	return query
}

func ListAdminPartnerApplications(ctx context.Context, filter PartnerApplicationAdminFilter, offset, limit int) ([]PartnerApplicationAdminRecord, int64, error) {
	var total int64
	rows := make([]PartnerApplicationAdminRecord, 0)
	query := partnerApplicationAdminQuery(ctx, filter)
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := query.Order("partner_applications.id DESC").Offset(offset).Limit(limit).Scan(&rows).Error
	return rows, total, err
}

func GetPartnerApplication(ctx context.Context, id int64) (*PartnerApplication, error) {
	var row PartnerApplication
	err := partnerApplicationDB(ctx).First(&row, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrPartnerApplicationNotFound
	}
	return &row, err
}

func GetAdminPartnerApplication(ctx context.Context, id int64) (*PartnerApplicationAdminRecord, error) {
	var row PartnerApplicationAdminRecord
	err := partnerApplicationAdminQuery(ctx, PartnerApplicationAdminFilter{}).Where("partner_applications.id = ?", id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrPartnerApplicationNotFound
	}
	return &row, err
}

func UpdatePartnerApplicationReview(ctx context.Context, id int64, status string, adminNote *string, reviewerID int, now time.Time) (*PartnerApplicationAdminRecord, error) {
	if !ValidPartnerApplicationStatus(status) {
		return nil, gorm.ErrInvalidData
	}
	updates := map[string]interface{}{
		"status": status, "reviewer_id": reviewerID, "reviewed_at": now.Unix(), "updated_at": now.Unix(),
	}
	if adminNote != nil {
		updates["admin_note"] = *adminNote
	}
	result := partnerApplicationDB(ctx).Model(&PartnerApplication{}).Where("id = ?", id).Updates(updates)
	if result.Error != nil {
		return nil, result.Error
	}
	// MySQL may report zero changed rows for an idempotent repeated review.
	return GetAdminPartnerApplication(ctx, id)
}

func PartnerApplicationUserView(row *PartnerApplication) (dto.PartnerApplicationUserView, error) {
	groups := make([]dto.PartnerApplicationGroup, 0)
	if err := common.UnmarshalJsonStr(row.GroupsJSON, &groups); err != nil {
		return dto.PartnerApplicationUserView{}, err
	}
	if groups == nil {
		groups = make([]dto.PartnerApplicationGroup, 0)
	}
	return dto.PartnerApplicationUserView{
		ID: row.ID, SiteName: row.SiteName, SiteURL: row.SiteURL, ContactType: row.ContactType,
		Contact: row.Contact, Note: row.Note, Groups: groups, Status: row.Status,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}, nil
}

func PartnerApplicationAdminView(row *PartnerApplicationAdminRecord) (dto.PartnerApplicationAdminView, error) {
	userView, err := PartnerApplicationUserView(&row.PartnerApplication)
	if err != nil {
		return dto.PartnerApplicationAdminView{}, err
	}
	return dto.PartnerApplicationAdminView{
		PartnerApplicationUserView: userView, UserID: row.UserID, Username: row.Username,
		AdminNote: row.AdminNote, ReviewerID: row.ReviewerID, ReviewedAt: row.ReviewedAt,
	}, nil
}
