package model

import (
	"bytes"
	"context"
	"fmt"
	"log"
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

func TestDesktopFeedbackConcurrentIdempotencyAndLogging(t *testing.T) {
	var output bytes.Buffer
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.New(log.New(&output, "", 0), logger.Config{LogLevel: logger.Info})})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	old := DB
	DB = db
	t.Cleanup(func() { DB = old; require.NoError(t, conn.Close()) })
	require.NoError(t, db.AutoMigrate(&DesktopFeedback{}))
	output.Reset()
	ctx := context.Background()
	var group sync.WaitGroup
	results := make(chan error, 20)
	for i := 0; i < 20; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			_, err := CreateDesktopFeedback(ctx, &DesktopFeedback{UserID: 7, ReportID: "a7149591-4139-4c52-a0a2-1fa4ae45958b", Description: "private-description", Errors: "[]", Status: DesktopFeedbackPending})
			results <- err
		}()
	}
	group.Wait()
	close(results)
	for err := range results {
		require.NoError(t, err)
	}
	rows, total, err := ListDesktopFeedback(ctx, DesktopFeedbackFilter{UserID: 7}, 0, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, rows, 1)
	_, err = CreateDesktopFeedback(ctx, &DesktopFeedback{UserID: 8, ReportID: rows[0].ReportID, Description: "another-private-description", Errors: "[]", Status: DesktopFeedbackPending})
	require.NoError(t, err)
	require.Empty(t, output.String())
	require.NoError(t, db.Migrator().DropTable(&DesktopFeedback{}))
	output.Reset()
	_, err = CreateDesktopFeedback(ctx, &DesktopFeedback{UserID: 7, ReportID: "failure", Description: "must-not-log"})
	require.Error(t, err)
	require.Empty(t, output.String())
}

func TestDesktopFeedbackUpsertDialects(t *testing.T) {
	base, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := base.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	for _, dialect := range []gorm.Dialector{
		mysql.New(mysql.Config{Conn: conn, SkipInitializeWithVersion: true}),
		postgres.New(postgres.Config{Conn: conn}),
	} {
		t.Run(dialect.Name(), func(t *testing.T) {
			db, err := gorm.Open(dialect, &gorm.Config{DryRun: true, DisableAutomaticPing: true, SkipDefaultTransaction: true})
			require.NoError(t, err)
			statementSchema := &gorm.Statement{DB: db}
			require.NoError(t, statementSchema.Parse(&DesktopFeedback{}))
			errorField := statementSchema.Schema.LookUpField("Errors")
			ticketField := statementSchema.Schema.LookUpField("TicketID")
			require.NotNil(t, ticketField)
			require.Equal(t, "0", ticketField.DefaultValue)
			if dialect.Name() == "mysql" {
				require.Equal(t, "mediumtext", dialect.DataTypeOf(errorField))
			} else {
				require.Equal(t, "varchar(131072)", dialect.DataTypeOf(errorField))
			}
			var statement string
			require.NoError(t, db.Callback().Create().After("gorm:create").Register("capture-feedback", func(tx *gorm.DB) { statement = tx.Statement.SQL.String() }))
			old := DB
			DB = db
			defer func() { DB = old }()
			_, _ = CreateDesktopFeedback(context.Background(), &DesktopFeedback{UserID: 7, ReportID: "report", CreatedAt: time.Now().Unix()})
			if dialect.Name() == "mysql" {
				require.Contains(t, statement, "ON DUPLICATE KEY UPDATE")
			} else {
				require.Contains(t, statement, `ON CONFLICT ("user_id","report_id") DO NOTHING`)
			}
		})
	}
}

func TestCreateTicketFromDesktopFeedbackConcurrencyAndLogging(t *testing.T) {
	var output bytes.Buffer
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.New(log.New(&output, "", 0), logger.Config{LogLevel: logger.Info})})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	oldDB := DB
	oldSQLite := common.UsingSQLite
	DB = db
	common.UsingSQLite = true
	t.Cleanup(func() {
		DB = oldDB
		common.UsingSQLite = oldSQLite
		require.NoError(t, conn.Close())
	})
	require.NoError(t, db.AutoMigrate(&User{}, &DesktopFeedback{}, &Ticket{}, &TicketMessage{}))

	activeUser := &User{Username: "fb_user", AffCode: "fbuser1", Status: common.UserStatusEnabled, Role: common.RoleCommonUser}
	bannedUser := &User{Username: "fb_banned", AffCode: "fbban1", Status: common.UserStatusDisabled, Role: common.RoleCommonUser}
	require.NoError(t, db.Create(activeUser).Error)
	require.NoError(t, db.Create(bannedUser).Error)

	ctx := context.Background()
	pendingRow, err := CreateDesktopFeedback(ctx, &DesktopFeedback{
		UserID: activeUser.Id, ReportID: "11111111-1111-4111-8111-111111111111",
		Description: "must-stay-silent-in-sql-logs", AppVersion: "0.1.108", Platform: "macos", Errors: "[]",
		Status: DesktopFeedbackPending, CreatedAt: time.Now().Unix(), UpdatedAt: time.Now().Unix(),
	})
	require.NoError(t, err)
	resolvedRow, err := CreateDesktopFeedback(ctx, &DesktopFeedback{
		UserID: activeUser.Id, ReportID: "22222222-2222-4222-8222-222222222222",
		Description: "already-resolved", AppVersion: "0.1.108", Platform: "macos", Errors: "[]",
		Status: DesktopFeedbackResolved, CreatedAt: time.Now().Unix(), UpdatedAt: time.Now().Unix(),
	})
	require.NoError(t, err)
	bannedRow, err := CreateDesktopFeedback(ctx, &DesktopFeedback{
		UserID: bannedUser.Id, ReportID: "33333333-3333-4333-8333-333333333333",
		Description: "banned-user-feedback", AppVersion: "0.1.108", Platform: "macos", Errors: "[]",
		Status: DesktopFeedbackPending, CreatedAt: time.Now().Unix(), UpdatedAt: time.Now().Unix(),
	})
	require.NoError(t, err)
	missingUserRow, err := CreateDesktopFeedback(ctx, &DesktopFeedback{
		UserID: 999999, ReportID: "44444444-4444-4444-8444-444444444444",
		Description: "missing-user-feedback", AppVersion: "0.1.108", Platform: "macos", Errors: "[]",
		Status: DesktopFeedbackPending, CreatedAt: time.Now().Unix(), UpdatedAt: time.Now().Unix(),
	})
	require.NoError(t, err)

	output.Reset()
	draft := func(f *DesktopFeedback) (string, string, error) {
		return fmt.Sprintf("[客户端反馈 #%d] %s", f.ID, f.Description), "详情：" + f.Description, nil
	}

	type outcome struct {
		ticketID int
		created  bool
		err      error
	}
	var wg sync.WaitGroup
	outcomes := make(chan outcome, 12)
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ticket, _, created, err := CreateTicketFromDesktopFeedback(ctx, pendingRow.ID, 50, draft)
			id := 0
			if ticket != nil {
				id = ticket.ID
			}
			outcomes <- outcome{ticketID: id, created: created, err: err}
		}()
	}
	wg.Wait()
	close(outcomes)

	createdCount := 0
	var linkedTicketID int
	for item := range outcomes {
		require.NoError(t, item.err)
		require.Greater(t, item.ticketID, 0)
		if linkedTicketID == 0 {
			linkedTicketID = item.ticketID
		}
		require.Equal(t, linkedTicketID, item.ticketID)
		if item.created {
			createdCount++
		}
	}
	require.Equal(t, 1, createdCount)
	require.Empty(t, output.String(), "silent GORM session must never log feedback or ticket bodies")

	updatedPending, err := GetDesktopFeedback(ctx, pendingRow.ID)
	require.NoError(t, err)
	require.Equal(t, linkedTicketID, updatedPending.TicketID)
	require.Equal(t, DesktopFeedbackInProgress, updatedPending.Status)
	require.Equal(t, 50, updatedPending.UpdatedBy)

	backID, err := GetDesktopFeedbackIDByTicketID(ctx, linkedTicketID)
	require.NoError(t, err)
	require.Equal(t, pendingRow.ID, backID)
	unlinkedID, err := GetDesktopFeedbackIDByTicketID(ctx, 99999)
	require.NoError(t, err)
	require.Zero(t, unlinkedID)

	// Resolved feedback stays resolved while getting linked to its ticket.
	resolvedTicket, updatedResolved, created, err := CreateTicketFromDesktopFeedback(ctx, resolvedRow.ID, 50, draft)
	require.NoError(t, err)
	require.True(t, created)
	require.Greater(t, resolvedTicket.ID, 0)
	require.Equal(t, DesktopFeedbackResolved, updatedResolved.Status)
	require.Equal(t, resolvedTicket.ID, updatedResolved.TicketID)

	// Disabled or missing owner users are rejected cleanly.
	_, _, _, err = CreateTicketFromDesktopFeedback(ctx, bannedRow.ID, 50, draft)
	require.ErrorIs(t, err, ErrDesktopFeedbackUserDisabled)
	_, _, _, err = CreateTicketFromDesktopFeedback(ctx, missingUserRow.ID, 50, draft)
	require.ErrorIs(t, err, ErrDesktopFeedbackUserNotFound)
	_, _, _, err = CreateTicketFromDesktopFeedback(ctx, 999999, 50, draft)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
}

func TestEnsureDesktopFeedbackColumnsSQLiteLegacyUpgrade(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	oldDB, oldSQLite := DB, common.UsingSQLite
	DB, common.UsingSQLite = db, true
	t.Cleanup(func() {
		DB, common.UsingSQLite = oldDB, oldSQLite
		require.NoError(t, conn.Close())
	})

	// Simulate pre-feature schema without ticket_id.
	require.NoError(t, db.Exec(`CREATE TABLE desktop_feedbacks (
		id integer PRIMARY KEY AUTOINCREMENT,
		user_id integer NOT NULL,
		report_id varchar(36) NOT NULL,
		description text NOT NULL,
		app_version varchar(32) NOT NULL,
		platform varchar(16) NOT NULL,
		view varchar(64) NOT NULL,
		tool varchar(64) NOT NULL,
		errors text NOT NULL,
		status varchar(16) NOT NULL,
		created_at integer NOT NULL,
		updated_at integer NOT NULL,
		updated_by integer NOT NULL DEFAULT 0
	)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO desktop_feedbacks (user_id, report_id, description, app_version, platform, view, tool, errors, status, created_at, updated_at, updated_by)
		VALUES (7, 'legacy-report', 'legacy desc', '0.1.100', 'macos', 'home', 'dsh', '[]', 'pending', 1, 1, 0)`).Error)

	require.NoError(t, ensureDesktopFeedbackColumnsSQLite())
	// Re-running is idempotent.
	require.NoError(t, ensureDesktopFeedbackColumnsSQLite())

	row, err := GetDesktopFeedback(context.Background(), 1)
	require.NoError(t, err)
	require.Equal(t, 0, row.TicketID)
	require.Equal(t, "legacy desc", row.Description)
}
