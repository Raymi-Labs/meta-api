package model

import (
	"context"
	"fmt"
	"net"
	"path/filepath"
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

func TestDedicatedContentLogDBIsolationAndFailSoft(t *testing.T) {
	primaryDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	primarySQL, err := primaryDB.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = primarySQL.Close() })

	oldDB, oldLogDB, oldMaster := DB, LOG_DB, common.IsMasterNode
	DB, LOG_DB, common.IsMasterNode = primaryDB, primaryDB, true
	t.Cleanup(func() {
		_ = CloseContentLogDB()
		DB, LOG_DB, common.IsMasterNode = oldDB, oldLogDB, oldMaster
	})

	// 1. Dedicated CONTENT_LOG_SQL_DSN points to a separate sqlite file:
	//    primaryDB must stay completely untouched while dedicated DB stores rows.
	dedicatedPath := filepath.Join(t.TempDir(), "content_logs.db")
	t.Setenv("CONTENT_LOG_SQL_DSN", "sqlite://"+dedicatedPath)
	require.NoError(t, InitContentLogDB())

	require.False(t, primaryDB.Migrator().HasTable(&RequestContentLog{}), "primary business DB must not get content log table when CONTENT_LOG_SQL_DSN is dedicated")
	status := GetContentLogDBStatus(context.Background())
	require.Equal(t, ContentLogStorageModeDedicated, status.StorageMode)
	require.True(t, status.Connected)

	now := time.Now().Unix()
	require.NoError(t, CreateRequestContentLog(context.Background(), &RequestContentLog{
		RequestId:       "ded-req-1",
		UserId:          7,
		Username:        "alice",
		GroupName:       "default",
		ModelName:       "claude-sonnet-4-6",
		Protocol:        "claude_messages",
		IsSuccess:       true,
		RequestPreview:  "hello",
		ResponsePreview: "hi",
		RequestContent:  `{"messages":[{"role":"user","content":"hello"}]}`,
		ResponseContent: `{"text":"hi"}`,
		CreatedAt:       now - 200,
	}))
	// Duplicate request_id must be idempotent (DoNothing).
	require.NoError(t, CreateRequestContentLog(context.Background(), &RequestContentLog{
		RequestId:       "ded-req-1",
		UserId:          7,
		Username:        "alice",
		RequestContent:  `{"messages":[]}`,
		ResponseContent: `{"text":"overwrite-must-not-happen"}`,
		CreatedAt:       now,
	}))

	got, err := GetRequestContentLogByRequestID(context.Background(), "ded-req-1")
	require.NoError(t, err)
	require.Equal(t, "hi", got.ResponsePreview)

	existing, err := FindExistingContentLogRequestIDs(context.Background(), []string{"ded-req-1", "missing-req"})
	require.NoError(t, err)
	require.True(t, existing["ded-req-1"])
	require.False(t, existing["missing-req"])

	require.NoError(t, CreateRequestContentLog(context.Background(), &RequestContentLog{
		RequestId:       "ded-req-2",
		UserId:          8,
		Username:        "bob",
		GroupName:       "vip",
		ModelName:       "gpt-5",
		Protocol:        "openai_chat",
		IsSuccess:       true,
		RequestContent:  `{}`,
		ResponseContent: `{}`,
		CreatedAt:       now,
	}))

	require.NoError(t, primaryDB.AutoMigrate(&Log{}))
	// Retry duplicates, rows for other users and unrelated requests must not
	// change the export, including across batch boundaries.
	logs := []Log{{RequestId: "ded-req-2", UserId: 8, Group: "vip"}, {RequestId: "ded-req-1", UserId: 8, Group: "vip"}}
	for i := 0; i < 34; i++ {
		logs = append(logs, Log{RequestId: "ded-req-2", UserId: 8, Group: "vip"})
	}
	require.NoError(t, primaryDB.Create(&logs).Error)
	var walked []string
	require.NoError(t, WalkRequestContentLogs(context.Background(), RequestContentLogFilter{AdminLogQueryFilters: AdminLogQueryFilters{Group: "vip"}}, 100, func(row *RequestContentLog) error {
		walked = append(walked, row.RequestId)
		return nil
	}))
	require.Equal(t, []string{"ded-req-2"}, walked)

	deleted, err := DeleteOldRequestContentLogs(context.Background(), now-100, 1)
	require.NoError(t, err)
	require.EqualValues(t, 1, deleted)

	require.NoError(t, CloseContentLogDB())

	// 2. Unreachable dedicated CONTENT_LOG_SQL_DSN must fail soft without crashing startup
	//    and must redact credentials from LastError.
	t.Setenv("CONTENT_LOG_SQL_DSN", "secretuser:supersecretpass@tcp(127.0.0.1:1)/content_logs?timeout=100ms")
	require.NoError(t, InitContentLogDB())
	badStatus := GetContentLogDBStatus(context.Background())
	require.Equal(t, ContentLogStorageModeDedicated, badStatus.StorageMode)
	require.False(t, badStatus.Connected)
	require.NotEmpty(t, badStatus.LastError)
	require.NotContains(t, badStatus.LastError, "supersecretpass")

	// 3. Explicit ForceReconnectContentLogDB bypasses cooldown immediately once DSN/server recovers.
	t.Setenv("CONTENT_LOG_SQL_DSN", "sqlite://"+dedicatedPath)
	ForceReconnectContentLogDB(context.Background())
	recoveredStatus := GetContentLogDBStatus(context.Background())
	require.True(t, recoveredStatus.Connected)
	require.Empty(t, recoveredStatus.LastError)
	require.EqualValues(t, 1, recoveredStatus.TotalRows)
}

func TestRequestContentLogDialects(t *testing.T) {
	base, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := base.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })

	for _, dialect := range []gorm.Dialector{
		mysql.New(mysql.Config{Conn: conn, SkipInitializeWithVersion: true}),
		postgres.New(postgres.Config{Conn: conn}),
	} {
		t.Run(dialect.Name(), func(t *testing.T) {
			db, err := gorm.Open(dialect, &gorm.Config{DryRun: true, DisableAutomaticPing: true, SkipDefaultTransaction: true})
			require.NoError(t, err)
			stmt := &gorm.Statement{DB: db}
			require.NoError(t, stmt.Parse(&RequestContentLog{}))

			reqField := stmt.Schema.LookUpField("RequestContent")
			respField := stmt.Schema.LookUpField("ResponseContent")
			if dialect.Name() == "mysql" {
				require.Equal(t, "mediumtext NOT NULL", db.Migrator().FullDataTypeOf(reqField).SQL)
				require.Equal(t, "mediumtext NOT NULL", db.Migrator().FullDataTypeOf(respField).SQL)
			} else {
				require.Equal(t, "text NOT NULL", db.Migrator().FullDataTypeOf(reqField).SQL)
				require.Equal(t, "text NOT NULL", db.Migrator().FullDataTypeOf(respField).SQL)
			}

			var sqlText string
			require.NoError(t, db.Callback().Create().After("gorm:create").Register("capture-content-log", func(tx *gorm.DB) {
				sqlText = tx.Statement.SQL.String()
			}))
			restore := SetContentLogDBForTest(db)
			defer restore()

			_ = CreateRequestContentLog(context.Background(), &RequestContentLog{
				RequestId:       "dialect-req-1",
				UserId:          1,
				RequestContent:  "{}",
				ResponseContent: "{}",
				CreatedAt:       time.Now().Unix(),
			})
			if dialect.Name() == "mysql" {
				require.Contains(t, sqlText, "ON DUPLICATE KEY UPDATE")
			} else {
				require.Contains(t, sqlText, `ON CONFLICT ("request_id") DO NOTHING`)
			}
		})
	}
}

func TestContentLogDedicatedMySQLPrefix(t *testing.T) {
	old := common.SQLitePath
	common.SQLitePath = filepath.Join(t.TempDir(), "local-check.db")
	defer func() { common.SQLitePath = old }()
	t.Setenv("CONTENT_LOG_SQL_DSN", "local_logs:fixture@tcp(127.0.0.1:1)/content_logs?timeout=250ms")
	require.NoError(t, InitContentLogDB())
	defer CloseContentLogDB()
	status := GetContentLogDBStatus(context.Background())
	require.Equal(t, common.DatabaseTypeMySQL, status.Dialect)
	require.False(t, status.Connected)
	require.NoFileExists(t, common.SQLitePath)
}

func TestContentLogStalledHandshakeDoesNotBlockBootOrList(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer listener.Close()
	t.Setenv("CONTENT_LOG_SQL_DSN", fmt.Sprintf("contentlog:fixture@tcp(%s)/content_logs?timeout=250ms&readTimeout=6s", listener.Addr()))
	start := time.Now()
	require.NoError(t, InitContentLogDB())
	defer CloseContentLogDB()
	require.Less(t, time.Since(start), time.Second)
	require.NoError(t, listener.(*net.TCPListener).SetDeadline(time.Now().Add(2*time.Second)))
	conn, err := listener.Accept()
	require.NoError(t, err)
	defer conn.Close()
	contentLogDBMu.RLock()
	done := contentLogConnecting
	contentLogDBMu.RUnlock()
	require.NotNil(t, done)
	ForceReconnectContentLogDB(context.Background())
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	start = time.Now()
	_, err = FindExistingContentLogRequestIDs(ctx, []string{"test-id"})
	require.Error(t, err)
	require.Less(t, time.Since(start), time.Second)
	select {
	case <-done:
	case <-time.After(4500 * time.Millisecond):
		t.Fatal("handshake deadline not enforced")
	}
	require.Error(t, CreateRequestContentLog(ctx, &RequestContentLog{RequestId: "no-fallback"}))
}
