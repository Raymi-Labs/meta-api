package model

import (
	"bytes"
	"context"
	"errors"
	"log"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupPartnerApplicationModelTest(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "partner-application.db")+"?_pragma=busy_timeout(5000)"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	oldDB := DB
	DB = db
	t.Cleanup(func() {
		DB = oldDB
		require.NoError(t, sqlDB.Close())
	})
	require.NoError(t, db.AutoMigrate(&User{}, &PartnerApplication{}))
	return db
}

func createPartnerApplicationTestUser(t *testing.T, db *gorm.DB, id, status int) {
	t.Helper()
	require.NoError(t, db.Create(&User{Id: id, Username: "partner-user-" + strconv.Itoa(id), AffCode: "partner-user-" + strconv.Itoa(id), Status: status, Role: common.RoleCommonUser}).Error)
}

func partnerApplicationFixture(userID int, status string, createdAt int64) *PartnerApplication {
	return &PartnerApplication{
		UserID: userID, SiteName: "站点", SiteURL: "https://example.com", ContactType: "wechat",
		Contact: "contact", Note: "", GroupsJSON: "[]", Platforms: ",openai,", Status: status,
		AdminNote: "", CreatedAt: createdAt, UpdatedAt: createdAt,
	}
}

func TestGetStaffTicketCountsIncludesQueuesWhenTicketTableIsEmpty(t *testing.T) {
	db := setupPartnerApplicationModelTest(t)
	require.NoError(t, db.AutoMigrate(&Ticket{}, &DesktopFeedback{}))
	now := time.Now().Unix()
	require.NoError(t, db.Create(partnerApplicationFixture(81, PartnerApplicationPending, now)).Error)
	require.NoError(t, db.Create(&DesktopFeedback{
		UserID: 81, ReportID: "empty-ticket-table-report", Description: "反馈",
		AppVersion: "1.0", Platform: "macOS", View: "home", Tool: "",
		Errors: "[]", Status: DesktopFeedbackPending, CreatedAt: now, UpdatedAt: now,
	}).Error)

	counts, err := GetStaffTicketCounts(context.Background())
	require.NoError(t, err)
	require.EqualValues(t, 0, counts.UnreadCount)
	require.EqualValues(t, 0, counts.PendingCount)
	require.EqualValues(t, 1, counts.PartnerPendingCount)
	require.EqualValues(t, 1, counts.DesktopFeedbackPendingCount)
}

func TestGetStaffTicketCountsQuerySupportsDatabaseDialects(t *testing.T) {
	base, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := base.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })

	for _, dialect := range []gorm.Dialector{
		sqlite.Dialector{Conn: conn},
		mysql.New(mysql.Config{Conn: conn, SkipInitializeWithVersion: true}),
		postgres.New(postgres.Config{Conn: conn}),
	} {
		t.Run(dialect.Name(), func(t *testing.T) {
			db, err := gorm.Open(dialect, &gorm.Config{DryRun: true, DisableAutomaticPing: true, SkipDefaultTransaction: true})
			require.NoError(t, err)
			oldDB := DB
			DB = db
			t.Cleanup(func() { DB = oldDB })
			query := staffTicketCountsQuery(context.Background()).Find(&[]Ticket{})
			require.NoError(t, query.Error)
			sql := query.Statement.SQL.String()
			require.True(t, strings.Contains(sql, "COUNT(CASE WHEN"), sql)
			require.Contains(t, sql, "partner_applications")
			require.Contains(t, sql, "desktop_feedbacks")
		})
	}
}

func TestCreatePartnerApplicationEnforcesSubmissionLimits(t *testing.T) {
	now := time.Unix(1_765_000_000, 0)
	t.Run("pending limit", func(t *testing.T) {
		db := setupPartnerApplicationModelTest(t)
		createPartnerApplicationTestUser(t, db, 77, common.UserStatusEnabled)
		for i := 0; i < 10; i++ {
			require.NoError(t, db.Create(partnerApplicationFixture(77, PartnerApplicationPending, now.Add(-time.Hour).Unix()-int64(i))).Error)
		}
		err := CreatePartnerApplication(context.Background(), partnerApplicationFixture(77, PartnerApplicationPending, now.Unix()), now)
		require.ErrorIs(t, err, ErrPartnerApplicationLimitReached)
	})

	t.Run("daily limit includes reviewed rows", func(t *testing.T) {
		db := setupPartnerApplicationModelTest(t)
		createPartnerApplicationTestUser(t, db, 78, common.UserStatusEnabled)
		for i := 0; i < 5; i++ {
			require.NoError(t, db.Create(partnerApplicationFixture(78, PartnerApplicationRejected, now.Add(-time.Hour).Unix()-int64(i))).Error)
		}
		err := CreatePartnerApplication(context.Background(), partnerApplicationFixture(78, PartnerApplicationPending, now.Unix()), now)
		require.ErrorIs(t, err, ErrPartnerApplicationLimitReached)
	})

	t.Run("disabled account", func(t *testing.T) {
		db := setupPartnerApplicationModelTest(t)
		createPartnerApplicationTestUser(t, db, 79, common.UserStatusDisabled)
		err := CreatePartnerApplication(context.Background(), partnerApplicationFixture(79, PartnerApplicationPending, now.Unix()), now)
		require.ErrorIs(t, err, ErrPartnerApplicationUserUnavailable)
	})
}

func TestCreatePartnerApplicationConcurrentDailyLimit(t *testing.T) {
	db := setupPartnerApplicationModelTest(t)
	createPartnerApplicationTestUser(t, db, 80, common.UserStatusEnabled)
	now := time.Unix(1_765_000_000, 0)
	var group sync.WaitGroup
	results := make(chan error, 10)
	for i := 0; i < 10; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			results <- CreatePartnerApplication(context.Background(), partnerApplicationFixture(80, PartnerApplicationPending, now.Unix()), now)
		}()
	}
	group.Wait()
	close(results)
	succeeded, limited := 0, 0
	for err := range results {
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, ErrPartnerApplicationLimitReached):
			limited++
		default:
			require.NoError(t, err)
		}
	}
	require.Equal(t, 5, succeeded)
	require.Equal(t, 5, limited)
	var count int64
	require.NoError(t, db.Model(&PartnerApplication{}).Where("user_id = ?", 80).Count(&count).Error)
	require.EqualValues(t, 5, count)
}

func TestPartnerApplicationQueriesAndIdempotentReview(t *testing.T) {
	db := setupPartnerApplicationModelTest(t)
	createPartnerApplicationTestUser(t, db, 81, common.UserStatusEnabled)
	createPartnerApplicationTestUser(t, db, 82, common.UserStatusEnabled)
	now := time.Now()
	first := partnerApplicationFixture(81, PartnerApplicationPending, now.Unix())
	first.SiteName = "百分比%_!站点"
	require.NoError(t, db.Create(first).Error)
	second := partnerApplicationFixture(82, PartnerApplicationPending, now.Unix()+1)
	second.SiteName = "其他站点"
	require.NoError(t, db.Create(second).Error)

	userRows, total, err := ListUserPartnerApplications(context.Background(), 81, 0, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, userRows, 1)
	require.Equal(t, first.ID, userRows[0].ID)

	adminRows, total, err := ListAdminPartnerApplications(context.Background(), PartnerApplicationAdminFilter{Keyword: "%"}, 0, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, adminRows, 1)
	require.Equal(t, first.ID, adminRows[0].ID)
	require.Equal(t, "partner-user-81", adminRows[0].Username)

	byPlatform, total, err := ListAdminPartnerApplications(context.Background(), PartnerApplicationAdminFilter{Platform: "openai"}, 0, 20)
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Len(t, byPlatform, 2)

	adminNote := "已联系"
	updated, err := UpdatePartnerApplicationReview(context.Background(), first.ID, PartnerApplicationContacted, &adminNote, 900, now)
	require.NoError(t, err)
	require.Equal(t, PartnerApplicationContacted, updated.Status)
	require.Equal(t, adminNote, updated.AdminNote)
	updatedAgain, err := UpdatePartnerApplicationReview(context.Background(), first.ID, PartnerApplicationContacted, &adminNote, 900, now)
	require.NoError(t, err)
	require.Equal(t, first.ID, updatedAgain.ID)
	_, err = UpdatePartnerApplicationReview(context.Background(), 999999, PartnerApplicationContacted, nil, 900, now)
	require.ErrorIs(t, err, ErrPartnerApplicationNotFound)
}

func TestPartnerApplicationSensitiveDataIsNotSQLLogged(t *testing.T) {
	var output bytes.Buffer
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "partner-application-log.db")), &gorm.Config{Logger: logger.New(log.New(&output, "", 0), logger.Config{LogLevel: logger.Info})})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	oldDB := DB
	DB = db
	t.Cleanup(func() { DB = oldDB; require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.AutoMigrate(&User{}, &PartnerApplication{}))
	createPartnerApplicationTestUser(t, db, 83, common.UserStatusEnabled)
	output.Reset()
	row := partnerApplicationFixture(83, PartnerApplicationPending, time.Now().Unix())
	row.Contact = "private-contact-value"
	row.Note = "private-note-value"
	require.NoError(t, CreatePartnerApplication(context.Background(), row, time.Now()))
	require.NotContains(t, output.String(), row.Contact)
	require.NotContains(t, output.String(), row.Note)
}

func TestPartnerApplicationColumnTypesAcrossSupportedDialects(t *testing.T) {
	base, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := base.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	for _, dialector := range []gorm.Dialector{
		mysql.New(mysql.Config{Conn: conn, SkipInitializeWithVersion: true}),
		postgres.New(postgres.Config{Conn: conn}),
	} {
		t.Run(dialector.Name(), func(t *testing.T) {
			db, err := gorm.Open(dialector, &gorm.Config{DryRun: true, DisableAutomaticPing: true, SkipDefaultTransaction: true})
			require.NoError(t, err)
			statement := &gorm.Statement{DB: db}
			require.NoError(t, statement.Parse(&PartnerApplication{}))
			for _, name := range []string{"Note", "AdminNote"} {
				field := statement.Schema.LookUpField(name)
				require.Equal(t, "text", dialector.DataTypeOf(field))
				require.False(t, field.HasDefaultValue)
			}
			groups := statement.Schema.LookUpField("GroupsJSON")
			if dialector.Name() == "mysql" {
				require.Equal(t, "mediumtext", dialector.DataTypeOf(groups))
			} else {
				require.Equal(t, "varchar(131072)", dialector.DataTypeOf(groups))
			}
			require.False(t, groups.HasDefaultValue)
		})
	}
}
