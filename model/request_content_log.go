package model

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	mysqldriver "github.com/go-sql-driver/mysql"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"
)

const (
	ContentLogStorageModeDedicated = "dedicated"
	ContentLogStorageModeLogDB     = "log_db"
	ContentLogStorageModePrimaryDB = "primary_db"

	contentLogReconnectCooldown = 30 * time.Second
	contentLogDefaultMaxOpen    = 16
	contentLogDefaultMaxIdle    = 4
	contentLogMaxOpenCap        = 128
)

var (
	CONTENT_LOG_DB *gorm.DB

	contentLogDBMu       sync.RWMutex
	contentLogConnecting chan struct{}
	contentLogCancel     context.CancelFunc
	contentLogClosed     bool
	contentLogDBDialect  string
	contentLogDBLastErr  string
	contentLogDBLastTry  time.Time

	contentLogDBTestOverride bool
)

var dsnCredentialPattern = regexp.MustCompile(`([a-zA-Z0-9_.-]+):([^@\s/]+)@`)

// Preserve the existing MySQL column type. PostgreSQL needs text rather
// than varchar(1048576) for extracted histories without a character limit.
type ContentLogJSON string

func (ContentLogJSON) GormDBDataType(db *gorm.DB, _ *schema.Field) string {
	if db.Dialector.Name() == "mysql" {
		return "mediumtext"
	}
	return "text"
}

// RequestContentLog stores extracted readable request/response content in an
// isolated table (optionally on a dedicated database server via CONTENT_LOG_SQL_DSN)
// for downstream user profiling and tagging.
type RequestContentLog struct {
	Id                int64          `json:"id" gorm:"primaryKey;autoIncrement"`
	RequestId         string         `json:"request_id" gorm:"type:varchar(64);uniqueIndex:idx_rcl_request_id;not null"`
	UserId            int            `json:"user_id" gorm:"index:idx_rcl_user_time,priority:1;not null;default:0"`
	Username          string         `json:"username" gorm:"type:varchar(128);index:idx_rcl_username;not null;default:''"`
	TokenId           int            `json:"token_id" gorm:"index;not null;default:0"`
	TokenName         string         `json:"token_name" gorm:"type:varchar(128);not null;default:''"`
	ChannelId         int            `json:"channel_id" gorm:"index;not null;default:0"`
	GroupName         string         `json:"group_name" gorm:"type:varchar(64);index:idx_rcl_group_time,priority:1;not null;default:''"`
	ModelName         string         `json:"model_name" gorm:"type:varchar(128);index:idx_rcl_model_time,priority:1;not null;default:''"`
	UpstreamModelName string         `json:"upstream_model_name" gorm:"type:varchar(128);not null;default:''"`
	Protocol          string         `json:"protocol" gorm:"type:varchar(32);index;not null;default:''"`
	Endpoint          string         `json:"endpoint" gorm:"type:varchar(128);not null;default:''"`
	IsStream          bool           `json:"is_stream" gorm:"not null;default:false"`
	StatusCode        int            `json:"status_code" gorm:"not null;default:0"`
	IsSuccess         bool           `json:"is_success" gorm:"index;not null;default:false"`
	PromptTokens      int            `json:"prompt_tokens" gorm:"not null;default:0"`
	CompletionTokens  int            `json:"completion_tokens" gorm:"not null;default:0"`
	MessageCount      int            `json:"message_count" gorm:"not null;default:0"`
	RequestPreview    string         `json:"request_preview" gorm:"type:varchar(512);not null;default:''"`
	ResponsePreview   string         `json:"response_preview" gorm:"type:varchar(512);not null;default:''"`
	RequestContent    ContentLogJSON `json:"request_content" gorm:"not null"`
	ResponseContent   ContentLogJSON `json:"response_content" gorm:"not null"`
	RequestTruncated  bool           `json:"request_truncated" gorm:"not null;default:false"`
	ResponseTruncated bool           `json:"response_truncated" gorm:"not null;default:false"`
	RequestSizeBytes  int            `json:"request_size_bytes" gorm:"not null;default:0"`
	ResponseSizeBytes int            `json:"response_size_bytes" gorm:"not null;default:0"`
	CreatedAt         int64          `json:"created_at" gorm:"bigint;index:idx_rcl_created_at;index:idx_rcl_user_time,priority:2;index:idx_rcl_group_time,priority:2;index:idx_rcl_model_time,priority:2;not null"`
}

func (RequestContentLog) TableName() string {
	return "request_content_logs"
}

type ContentLogDBStatus struct {
	StorageMode     string `json:"storage_mode"`
	Dialect         string `json:"dialect"`
	Connected       bool   `json:"connected"`
	LastError       string `json:"last_error,omitempty"`
	TotalRows       int64  `json:"total_rows"`
	OldestCreatedAt int64  `json:"oldest_created_at"`
	NewestCreatedAt int64  `json:"newest_created_at"`
}

type RequestContentLogFilter struct {
	AdminLogQueryFilters
	Protocol    string
	OnlySuccess *bool
}

func sanitizeContentLogDBError(err error, dsn string) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if trimmed := strings.TrimSpace(dsn); trimmed != "" {
		msg = strings.ReplaceAll(msg, trimmed, "[REDACTED_DSN]")
		if parsed, parseErr := url.Parse(trimmed); parseErr == nil && parsed.User != nil {
			if pwd, ok := parsed.User.Password(); ok && pwd != "" {
				msg = strings.ReplaceAll(msg, pwd, "[REDACTED]")
			}
		}
	}
	msg = dsnCredentialPattern.ReplaceAllString(msg, "$1:[REDACTED]@")
	if len(msg) > 256 {
		msg = msg[:256]
	}
	return msg
}

func openContentLogDBFromDSN(ctx context.Context, dsn string) (*gorm.DB, string, error) {
	trimmed := strings.TrimSpace(dsn)
	if trimmed == "" {
		return nil, "", errors.New("empty CONTENT_LOG_SQL_DSN")
	}
	var (
		db      *gorm.DB
		dialect string
		err     error
	)
	switch {
	case strings.HasPrefix(trimmed, "postgres://") || strings.HasPrefix(trimmed, "postgresql://"):
		dialect = common.DatabaseTypePostgreSQL
		db, err = gorm.Open(postgresMigrationDialector{postgres.Dialector{Config: &postgres.Config{
			DSN:                  trimmed,
			PreferSimpleProtocol: true,
		}}}, &gorm.Config{
			DisableAutomaticPing: true,
			PrepareStmt:          false,
			Logger:               logger.Default.LogMode(logger.Silent),
		})
	case strings.HasPrefix(trimmed, "sqlite://"):
		dialect = common.DatabaseTypeSQLite
		path := strings.TrimPrefix(trimmed, "sqlite://")
		if path == "" {
			return nil, dialect, errors.New("invalid sqlite CONTENT_LOG_SQL_DSN")
		}
		var sqliteDSN string
		if path == ":memory:" || strings.HasPrefix(path, "file:") {
			sqliteDSN = path
		} else {
			sqliteDSN, err = common.SQLiteDSN(path)
			if err != nil {
				return nil, dialect, err
			}
		}
		db, err = gorm.Open(sqlite.Open(sqliteDSN), &gorm.Config{
			PrepareStmt: true,
			Logger:      logger.Default.LogMode(logger.Silent),
		})
	case trimmed == "local":
		dialect = common.DatabaseTypeSQLite
		sqliteDSN, dsnErr := common.SQLiteDSN(common.SQLitePath)
		if dsnErr != nil {
			return nil, dialect, dsnErr
		}
		db, err = gorm.Open(sqlite.Open(sqliteDSN), &gorm.Config{
			PrepareStmt: true,
			Logger:      logger.Default.LogMode(logger.Silent),
		})
	default:
		dialect = common.DatabaseTypeMySQL
		cfg, parseErr := mysqldriver.ParseDSN(trimmed)
		if parseErr != nil {
			return nil, dialect, errors.New("invalid MySQL CONTENT_LOG_SQL_DSN")
		}
		cfg.ParseTime = true
		// Dial timeouts alone do not cover an accepted TCP connection that
		// never sends the server handshake. Also bound socket reads/writes.
		for _, timeout := range []*time.Duration{&cfg.Timeout, &cfg.ReadTimeout, &cfg.WriteTimeout} {
			if *timeout <= 0 || *timeout > 3*time.Second {
				*timeout = 3 * time.Second
			}
		}
		db, err = gorm.Open(mysqlMigrationDialector{mysql.Dialector{Config: &mysql.Config{
			DSN: cfg.FormatDSN(), DSNConfig: cfg, SkipInitializeWithVersion: true,
			// Use syntax compatible with the oldest supported MySQL (5.7).
			DontSupportRenameColumn: true, DontSupportForShareClause: true, DontSupportDropConstraint: true,
		}}}, &gorm.Config{
			DisableAutomaticPing: true,
			PrepareStmt:          true,
			Logger:               logger.Default.LogMode(logger.Silent),
		})
	}
	if err != nil {
		return nil, dialect, err
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, dialect, err
	}
	if dialect == common.DatabaseTypeSQLite {
		sqlDB.SetMaxOpenConns(1)
		sqlDB.SetMaxIdleConns(1)
	} else {
		maxOpen := common.GetEnvOrDefault("CONTENT_LOG_SQL_MAX_OPEN_CONNS", contentLogDefaultMaxOpen)
		if maxOpen <= 0 {
			maxOpen = contentLogDefaultMaxOpen
		} else if maxOpen > contentLogMaxOpenCap {
			maxOpen = contentLogMaxOpenCap
		}
		maxIdle := common.GetEnvOrDefault("CONTENT_LOG_SQL_MAX_IDLE_CONNS", contentLogDefaultMaxIdle)
		if maxIdle <= 0 {
			maxIdle = contentLogDefaultMaxIdle
		}
		if maxIdle > maxOpen {
			maxIdle = maxOpen
		}
		lifetimeSec := common.GetEnvOrDefault("CONTENT_LOG_SQL_MAX_LIFETIME", 60)
		if lifetimeSec <= 0 {
			lifetimeSec = 60
		}
		sqlDB.SetMaxOpenConns(maxOpen)
		sqlDB.SetMaxIdleConns(maxIdle)
		sqlDB.SetConnMaxLifetime(time.Duration(lifetimeSec) * time.Second)
	}

	pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := sqlDB.PingContext(pingCtx); err != nil {
		_ = sqlDB.Close()
		return nil, dialect, err
	}

	if dialect == common.DatabaseTypeMySQL {
		if err := checkMySQLChineseSupport(db.WithContext(ctx)); err != nil {
			_ = sqlDB.Close()
			return nil, dialect, err
		}
	}

	return db, dialect, nil
}

// Only a shared local pool is needed synchronously. A configured secondary
// store must never block boot or silently fall back to the primary database.
func InitContentLogDB() error {
	if err := CloseContentLogDB(); err != nil {
		return err
	}
	dsn := strings.TrimSpace(os.Getenv("CONTENT_LOG_SQL_DSN"))
	var target *gorm.DB
	if dsn == "" {
		target = LOG_DB
		if target == nil {
			target = DB
		}
		if target != nil && common.IsMasterNode {
			if err := target.AutoMigrate(&RequestContentLog{}); err != nil {
				return fmt.Errorf("failed to migrate request_content_logs: %w", err)
			}
		}
	}
	contentLogDBMu.Lock()
	defer contentLogDBMu.Unlock()
	contentLogClosed = false
	CONTENT_LOG_DB = target
	contentLogDBDialect = detectContentLogDialect(target)
	contentLogDBLastErr = ""
	contentLogDBLastTry = time.Time{}
	if dsn != "" {
		startContentLogConnectLocked(dsn)
	}
	return nil
}

// Caller holds contentLogDBMu. The channel identifies this attempt so a late
// result cannot replace a new pool after closing or re-initializing the store.
func startContentLogConnectLocked(dsn string) {
	if contentLogClosed || contentLogConnecting != nil || CONTENT_LOG_DB != nil ||
		contentLogDBTestOverride || time.Since(contentLogDBLastTry) < contentLogReconnectCooldown {
		return
	}
	master := common.IsMasterNode
	done := make(chan struct{})
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	contentLogConnecting, contentLogCancel = done, cancel
	go func() {
		defer close(done)
		defer cancel()
		db, dialect, err := openContentLogDBFromDSN(ctx, dsn)
		if err == nil && master {
			err = db.WithContext(ctx).AutoMigrate(&RequestContentLog{})
		}
		if err == nil {
			err = ctx.Err()
		}
		contentLogDBMu.Lock()
		if contentLogConnecting == done {
			contentLogConnecting, contentLogCancel = nil, nil
			contentLogDBLastTry = time.Now()
			contentLogDBDialect = dialect
			contentLogDBLastErr = sanitizeContentLogDBError(err, dsn)
			if err == nil {
				CONTENT_LOG_DB = db
				db = nil
			}
		}
		contentLogDBMu.Unlock()
		if db != nil {
			_ = closeDB(db)
		}
	}()
}

func detectContentLogDialect(db *gorm.DB) string {
	if db == nil || db.Dialector == nil {
		return ""
	}
	switch db.Dialector.Name() {
	case "mysql":
		return common.DatabaseTypeMySQL
	case "postgres":
		return common.DatabaseTypePostgreSQL
	case "sqlite":
		return common.DatabaseTypeSQLite
	default:
		return db.Dialector.Name()
	}
}

// Callers on the list and write paths never wait for handshake or migration.
func GetContentLogDB() (*gorm.DB, error) {
	contentLogDBMu.Lock()
	defer contentLogDBMu.Unlock()
	if CONTENT_LOG_DB != nil {
		return CONTENT_LOG_DB, nil
	}
	if contentLogClosed || contentLogDBTestOverride {
		return nil, errors.New("content log database is not initialized")
	}
	dsn := strings.TrimSpace(os.Getenv("CONTENT_LOG_SQL_DSN"))
	if dsn != "" {
		startContentLogConnectLocked(dsn)
		if contentLogDBLastErr != "" {
			return nil, errors.New(contentLogDBLastErr)
		}
		return nil, errors.New("content log database is connecting")
	}
	if LOG_DB != nil {
		return LOG_DB, nil
	}
	if DB != nil {
		return DB, nil
	}
	return nil, errors.New("content log database is not initialized")
}

func SetContentLogDBForTest(db *gorm.DB) func() {
	contentLogDBMu.Lock()
	prevDB, prevOverride := CONTENT_LOG_DB, contentLogDBTestOverride
	CONTENT_LOG_DB, contentLogDBTestOverride = db, true
	contentLogDBMu.Unlock()
	return func() {
		contentLogDBMu.Lock()
		CONTENT_LOG_DB, contentLogDBTestOverride = prevDB, prevOverride
		contentLogDBMu.Unlock()
	}
}

func CloseContentLogDB() error {
	contentLogDBMu.Lock()
	db, cancel := CONTENT_LOG_DB, contentLogCancel
	contentLogConnecting, contentLogCancel, CONTENT_LOG_DB = nil, nil, nil
	contentLogClosed = true
	contentLogDBMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if db != nil && db != DB && db != LOG_DB {
		return closeDB(db)
	}
	return nil
}

func contentLogStorageMode() string {
	if strings.TrimSpace(os.Getenv("CONTENT_LOG_SQL_DSN")) != "" {
		return ContentLogStorageModeDedicated
	}
	if strings.TrimSpace(os.Getenv("LOG_SQL_DSN")) != "" {
		return ContentLogStorageModeLogDB
	}
	return ContentLogStorageModePrimaryDB
}

func contentLogSilentDB(ctx context.Context, db *gorm.DB) *gorm.DB {
	// Keep user prompts and model outputs out of GORM slow-query and error logs.
	return db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)}).WithContext(ctx)
}

// Explicit Root checks may bypass the cooldown. No network work holds the
// state lock, even while a previously healthy pool is being retired.
func ForceReconnectContentLogDB(ctx context.Context) {
	dsn := strings.TrimSpace(os.Getenv("CONTENT_LOG_SQL_DSN"))
	contentLogDBMu.RLock()
	existing, skip := CONTENT_LOG_DB, contentLogDBTestOverride || contentLogClosed || dsn == ""
	contentLogDBMu.RUnlock()
	if skip {
		return
	}
	if existing != nil {
		pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		sqlDB, err := existing.DB()
		if (err == nil && sqlDB.PingContext(pingCtx) == nil) || ctx.Err() != nil {
			return
		}
	}
	contentLogDBMu.Lock()
	if CONTENT_LOG_DB != existing || contentLogDBTestOverride || contentLogClosed {
		contentLogDBMu.Unlock()
		return
	}
	CONTENT_LOG_DB = nil
	contentLogDBLastTry = time.Time{}
	startContentLogConnectLocked(dsn)
	contentLogDBMu.Unlock()
	if existing != nil {
		_ = closeDB(existing)
	}
}

func GetContentLogDBStatus(ctx context.Context) ContentLogDBStatus {
	status := ContentLogDBStatus{
		StorageMode: contentLogStorageMode(),
	}
	db, err := GetContentLogDB()
	if err != nil {
		// The status endpoint alone may briefly wait for a pending attempt.
		contentLogDBMu.RLock()
		done := contentLogConnecting
		contentLogDBMu.RUnlock()
		if done != nil {
			wait, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			select {
			case <-done:
			case <-wait.Done():
			}
		}
		db, err = GetContentLogDB()
	}
	if err != nil {
		contentLogDBMu.RLock()
		status.Dialect = contentLogDBDialect
		status.LastError = contentLogDBLastErr
		contentLogDBMu.RUnlock()
		if status.LastError == "" {
			status.LastError = err.Error()
		}
		return status
	}
	status.Dialect = detectContentLogDialect(db)

	pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	sqlDB, err := db.DB()
	if err != nil {
		status.LastError = sanitizeContentLogDBError(err, os.Getenv("CONTENT_LOG_SQL_DSN"))
		return status
	}
	if err := sqlDB.PingContext(pingCtx); err != nil {
		status.LastError = sanitizeContentLogDBError(err, os.Getenv("CONTENT_LOG_SQL_DSN"))
		return status
	}
	status.Connected = true

	statCtx, statCancel := context.WithTimeout(ctx, 3*time.Second)
	defer statCancel()
	var agg struct {
		TotalRows int64 `gorm:"column:total_rows"`
		Oldest    int64 `gorm:"column:oldest"`
		Newest    int64 `gorm:"column:newest"`
	}
	if err := contentLogSilentDB(statCtx, db).
		Model(&RequestContentLog{}).
		Select("COUNT(*) AS total_rows, COALESCE(MIN(created_at), 0) AS oldest, COALESCE(MAX(created_at), 0) AS newest").
		Scan(&agg).Error; err != nil {
		status.LastError = sanitizeContentLogDBError(err, os.Getenv("CONTENT_LOG_SQL_DSN"))
		return status
	}
	status.TotalRows = agg.TotalRows
	status.OldestCreatedAt = agg.Oldest
	status.NewestCreatedAt = agg.Newest
	return status
}

func CreateRequestContentLog(ctx context.Context, row *RequestContentLog) error {
	if row == nil || strings.TrimSpace(row.RequestId) == "" {
		return errors.New("invalid request content log")
	}
	if row.RequestContent == "" {
		row.RequestContent = "{}"
	}
	if row.ResponseContent == "" {
		row.ResponseContent = "{}"
	}
	db, err := GetContentLogDB()
	if err != nil {
		return err
	}
	return contentLogSilentDB(ctx, db).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "request_id"}},
			DoNothing: true,
		}).
		Create(row).Error
}

func GetRequestContentLogByRequestID(ctx context.Context, requestID string) (*RequestContentLog, error) {
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return nil, gorm.ErrRecordNotFound
	}
	db, err := GetContentLogDB()
	if err != nil {
		return nil, err
	}
	var row RequestContentLog
	err = contentLogSilentDB(ctx, db).Where("request_id = ?", requestID).First(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// FindExistingContentLogRequestIDs returns the subset of requestIDs that have a
// recorded row in request_content_logs. Only reads indexed request_id strings.
func FindExistingContentLogRequestIDs(ctx context.Context, requestIDs []string) (map[string]bool, error) {
	result := make(map[string]bool)
	if len(requestIDs) == 0 {
		return result, nil
	}
	unique := make([]string, 0, len(requestIDs))
	seen := make(map[string]struct{}, len(requestIDs))
	for _, raw := range requestIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return result, nil
	}
	db, err := GetContentLogDB()
	if err != nil {
		return result, err
	}
	var found []string
	if err := contentLogSilentDB(ctx, db).
		Model(&RequestContentLog{}).
		Where("request_id IN ?", unique).
		Pluck("request_id", &found).Error; err != nil {
		return result, err
	}
	for _, id := range found {
		result[id] = true
	}
	return result, nil
}

// WalkRequestContentLogs resolves the admin list scope on LOG_DB, then fetches
// only the matching content from the (possibly remote) content store. Finish
// each query before starting the next so a shared, single-connection SQLite
// pool also works. A request can have multiple usage rows after retries.
func WalkRequestContentLogs(ctx context.Context, filter RequestContentLogFilter, maxRows int, emit func(*RequestContentLog) error) error {
	if maxRows <= 0 {
		maxRows = 10000
	}
	db, err := GetContentLogDB()
	if err != nil {
		return err
	}
	base, err := applyAdminLogFilters(LOG_DB.WithContext(ctx).Model(&Log{}), filter.AdminLogQueryFilters, true)
	if err != nil {
		return err
	}
	base = base.Select("logs.id, logs.request_id, logs.user_id").Where("logs.request_id <> ?", "")
	contents := contentLogSilentDB(ctx, db).Model(&RequestContentLog{})
	if filter.Protocol != "" {
		contents = contents.Where("protocol = ?", filter.Protocol)
	}
	if filter.OnlySuccess != nil {
		contents = contents.Where("is_success = ?", *filter.OnlySuccess)
	}

	const batchSize = 32
	var lastID int
	emitted := make(map[string]bool)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		q := base.Session(&gorm.Session{})
		if lastID > 0 {
			q = q.Where("logs.id < ?", lastID)
		}
		var logs []Log
		if err := q.Order("logs.id DESC").Limit(batchSize).Find(&logs).Error; err != nil {
			return err
		}
		if len(logs) == 0 {
			return nil
		}
		lastID = logs[len(logs)-1].Id
		ids := make([]string, 0, len(logs))
		for _, log := range logs {
			if !emitted[log.RequestId] {
				ids = append(ids, log.RequestId)
			}
		}
		if len(ids) > 0 {
			var rows []*RequestContentLog
			if err := contents.Session(&gorm.Session{}).Where("request_id IN ?", ids).Find(&rows).Error; err != nil {
				return err
			}
			byID := make(map[string]*RequestContentLog, len(rows))
			for _, row := range rows {
				byID[row.RequestId] = row
			}
			for _, log := range logs {
				row := byID[log.RequestId]
				if row == nil || row.UserId != log.UserId || emitted[log.RequestId] {
					continue
				}
				if len(emitted) >= maxRows {
					return fmt.Errorf("导出超过 %d 条记录，请缩小筛选范围", maxRows)
				}
				if err := emit(row); err != nil {
					return err
				}
				emitted[row.RequestId] = true
			}
		}
		if len(logs) < batchSize {
			return nil
		}
	}
}

// DeleteOldRequestContentLogs deletes rows older than targetTimestamp in batches
// using a cross-DB compatible SELECT-ID + DELETE-IN loop (SQLite, MySQL, PostgreSQL).
func DeleteOldRequestContentLogs(ctx context.Context, targetTimestamp int64, batchSize int) (int64, error) {
	if batchSize <= 0 {
		batchSize = 1000
	}
	db, err := GetContentLogDB()
	if err != nil {
		return 0, err
	}
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		var ids []int64
		if err := contentLogSilentDB(ctx, db).
			Model(&RequestContentLog{}).
			Where("created_at < ?", targetTimestamp).
			Order("id ASC").
			Limit(batchSize).
			Pluck("id", &ids).Error; err != nil {
			return total, err
		}
		if len(ids) == 0 {
			return total, nil
		}
		res := contentLogSilentDB(ctx, db).Where("id IN ?", ids).Delete(&RequestContentLog{})
		if res.Error != nil {
			return total, res.Error
		}
		total += res.RowsAffected
		if len(ids) < batchSize {
			return total, nil
		}
	}
}
