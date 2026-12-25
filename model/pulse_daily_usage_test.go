package model

import (
	"context"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/alicebob/miniredis/v2"
	"github.com/glebarez/sqlite"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func resetPulseDailyUsageCache(t *testing.T) {
	t.Helper()
	require.NoError(t, PurgePulseDailyUsageCache())
	t.Cleanup(func() { _ = PurgePulseDailyUsageCache() })
}

func TestPulseYesterdayRecordedUsage(t *testing.T) {
	db := setupLogQueryTestDB(t)
	end := time.Date(2026, 11, 19, 16, 0, 0, 0, time.UTC)
	start := end.Add(-24 * time.Hour).Unix()
	rows := []Log{{UserId: 1, Type: LogTypeConsume, CreatedAt: start, Quota: 7}, {UserId: 1, Type: LogTypeConsume, CreatedAt: end.Unix() - 1, Quota: 8}, {UserId: 1, Type: LogTypeConsume, CreatedAt: start - 1, Quota: 20}, {UserId: 1, Type: LogTypeConsume, CreatedAt: end.Unix(), Quota: 30}, {UserId: 2, Type: LogTypeConsume, CreatedAt: start, Quota: 40}, {UserId: 1, Type: LogTypeRefund, CreatedAt: start, Quota: 4}}
	require.NoError(t, db.Create(&rows).Error)
	d, v, e := PulseYesterdayUsage(t.Context(), 1, end)
	require.NoError(t, e)
	require.Equal(t, "2026-11-19", d)
	require.Equal(t, int64(15), *v)
	_, v, e = PulseYesterdayUsage(t.Context(), 3, end)
	require.NoError(t, e)
	require.Nil(t, v)
}

func TestPulseDailyUsageMatchesYesterdayAndAggregatesModels(t *testing.T) {
	db := setupLogQueryTestDB(t)
	resetPulseDailyUsageCache(t)

	loc := pulseUsageLocation
	ts := func(day, hour, min, sec int) int64 {
		return time.Date(2026, 12, day, hour, min, sec, 0, loc).Unix()
	}
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, loc)

	rows := []Log{
		// Day 2026-12-23: outside 2026-12-24..2026-12-25 boundary by 1s
		{UserId: 1, Type: LogTypeConsume, CreatedAt: ts(23, 23, 59, 59), ModelName: "gpt-4o", Quota: 999, PromptTokens: 1, CompletionTokens: 1},
		// Day 2026-12-24 (yesterday): exact boundaries + multiple models + tie-break + empty/NULL model + refund/other user excluded
		{UserId: 1, Type: LogTypeConsume, CreatedAt: ts(24, 0, 0, 0), ModelName: "claude-sonnet", Quota: 300, PromptTokens: 100, CompletionTokens: 50},
		{UserId: 1, Type: LogTypeConsume, CreatedAt: ts(24, 12, 0, 0), ModelName: "claude-sonnet", Quota: 200, PromptTokens: 60, CompletionTokens: 40},
		{UserId: 1, Type: LogTypeConsume, CreatedAt: ts(24, 15, 0, 0), ModelName: "b-model", Quota: 500, PromptTokens: 10, CompletionTokens: 20},
		{UserId: 1, Type: LogTypeConsume, CreatedAt: ts(24, 16, 0, 0), ModelName: "a-model", Quota: 500, PromptTokens: 5, CompletionTokens: 6},
		{UserId: 1, Type: LogTypeConsume, CreatedAt: ts(24, 23, 59, 59), ModelName: "", Quota: 25, PromptTokens: 3, CompletionTokens: 4},
		{UserId: 1, Type: LogTypeRefund, CreatedAt: ts(24, 10, 0, 0), ModelName: "claude-sonnet", Quota: 100},
		{UserId: 1, Type: LogTypeTopup, CreatedAt: ts(24, 11, 0, 0), ModelName: "", Quota: 5000},
		{UserId: 1, Type: LogTypeError, CreatedAt: ts(24, 11, 30, 0), ModelName: "claude-sonnet", Quota: 77},
		{UserId: 2, Type: LogTypeConsume, CreatedAt: ts(24, 12, 0, 0), ModelName: "claude-sonnet", Quota: 888},
		// Day 2026-12-25 (today): live consume
		{UserId: 1, Type: LogTypeConsume, CreatedAt: ts(25, 0, 0, 0), ModelName: "gemini-2.5", Quota: 70, PromptTokens: 12, CompletionTokens: 8},
		// User 4: zero-quota consume row on yesterday (must return 0, not null)
		{UserId: 4, Type: LogTypeConsume, CreatedAt: ts(24, 9, 0, 0), ModelName: "free-model", Quota: 0, PromptTokens: 10, CompletionTokens: 5},
		// User 3: only refund on yesterday (must return null, matching yesterday)
		{UserId: 3, Type: LogTypeRefund, CreatedAt: ts(24, 9, 0, 0), ModelName: "claude-sonnet", Quota: 50},
	}
	require.NoError(t, db.Create(&rows).Error)
	// Also insert a legacy row with SQL NULL model_name on 2026-12-24 for user 1.
	require.NoError(t, db.Exec("INSERT INTO logs (user_id, type, created_at, model_name, quota, prompt_tokens, completion_tokens) VALUES (?, ?, ?, NULL, ?, ?, ?)", 1, LogTypeConsume, ts(24, 20, 0, 0), 15, 2, 1).Error)

	// Parity with PulseYesterdayUsage for user 1 (has records), user 4 (zero quota), user 3 (no consume records).
	for _, uid := range []int{1, 3, 4} {
		yDate, yQuota, err := PulseYesterdayUsage(t.Context(), uid, now)
		require.NoError(t, err)
		daily, err := PulseDailyUsage(t.Context(), uid, yDate, yDate, now)
		require.NoError(t, err)
		require.Len(t, daily.Days, 1)
		require.Equal(t, yDate, daily.Days[0].Date)
		require.Equal(t, yQuota, daily.Days[0].RecordedConsumeQuota)
		require.Equal(t, yQuota, daily.RecordedConsumeQuota)
	}

	// Range query across empty day (22), settled day (23, 24), and today (25).
	report, err := PulseDailyUsage(t.Context(), 1, "2026-12-22", "2026-12-25", now)
	require.NoError(t, err)
	require.Equal(t, "2026-12-22", report.StartDate)
	require.Equal(t, "2026-12-25", report.EndDate)
	require.Equal(t, "UTC+8", report.Timezone)
	require.Equal(t, "unknown", report.Completeness)
	require.NotNil(t, report.RecordedConsumeQuota)
	require.Equal(t, int64(999+1540+70), *report.RecordedConsumeQuota)
	require.Len(t, report.Days, 4)

	// Day 22: empty -> nil quota, empty non-nil models slice
	require.Equal(t, "2026-12-22", report.Days[0].Date)
	require.True(t, report.Days[0].IsFinal)
	require.Nil(t, report.Days[0].RecordedConsumeQuota)
	require.NotNil(t, report.Days[0].Models)
	require.Empty(t, report.Days[0].Models)

	// Day 24: sorted by quota DESC, model_name ASC; empty and NULL model_name merged.
	day24 := report.Days[2]
	require.Equal(t, "2026-12-24", day24.Date)
	require.True(t, day24.IsFinal)
	require.NotNil(t, day24.RecordedConsumeQuota)
	require.Equal(t, int64(1540), *day24.RecordedConsumeQuota)
	require.Equal(t, []PulseDailyUsageModel{
		{ModelName: "a-model", RecordedConsumeQuota: 500, RecordCount: 1, PromptTokens: 5, CompletionTokens: 6},
		{ModelName: "b-model", RecordedConsumeQuota: 500, RecordCount: 1, PromptTokens: 10, CompletionTokens: 20},
		{ModelName: "claude-sonnet", RecordedConsumeQuota: 500, RecordCount: 2, PromptTokens: 160, CompletionTokens: 90},
		{ModelName: "", RecordedConsumeQuota: 40, RecordCount: 2, PromptTokens: 5, CompletionTokens: 5},
	}, day24.Models)

	// Day 25: today is live (is_final = false)
	day25 := report.Days[3]
	require.Equal(t, "2026-12-25", day25.Date)
	require.False(t, day25.IsFinal)
	require.NotNil(t, day25.RecordedConsumeQuota)
	require.Equal(t, int64(70), *day25.RecordedConsumeQuota)
	require.Equal(t, []PulseDailyUsageModel{
		{ModelName: "gemini-2.5", RecordedConsumeQuota: 70, RecordCount: 1, PromptTokens: 12, CompletionTokens: 8},
	}, day25.Models)

	// User 4 zero-quota consume record is non-nil 0.
	report4, err := PulseDailyUsage(t.Context(), 4, "2026-12-24", "2026-12-24", now)
	require.NoError(t, err)
	require.NotNil(t, report4.RecordedConsumeQuota)
	require.Equal(t, int64(0), *report4.RecordedConsumeQuota)
	require.NotNil(t, report4.Days[0].RecordedConsumeQuota)
	require.Equal(t, int64(0), *report4.Days[0].RecordedConsumeQuota)
	require.Len(t, report4.Days[0].Models, 1)

	// User 3 only refund -> nil overall and nil day quota, empty models slice.
	report3, err := PulseDailyUsage(t.Context(), 3, "2026-12-24", "2026-12-24", now)
	require.NoError(t, err)
	require.Nil(t, report3.RecordedConsumeQuota)
	require.Nil(t, report3.Days[0].RecordedConsumeQuota)
	require.NotNil(t, report3.Days[0].Models)
	require.Empty(t, report3.Days[0].Models)
}

func TestPulseDailyUsageRangeValidation(t *testing.T) {
	setupLogQueryTestDB(t)
	resetPulseDailyUsageCache(t)

	now := time.Date(2026, 12, 25, 15, 0, 0, 0, pulseUsageLocation)

	// Valid boundaries: single day today, 31-day span, 365-day lookback edge.
	for _, tc := range [][2]string{
		{"2026-12-25", "2026-12-25"},
		{"2026-11-25", "2026-12-25"}, // 31 days inclusive
		{"2025-12-25", "2025-12-25"}, // 365 days ago (366-day window inclusive)
	} {
		rep, err := PulseDailyUsage(t.Context(), 1, tc[0], tc[1], now)
		require.NoError(t, err, "expected valid range %v", tc)
		require.Equal(t, tc[0], rep.StartDate)
		require.Equal(t, tc[1], rep.EndDate)
	}

	// Invalid ranges must return ErrInvalidPulseRange.
	for _, tc := range [][2]string{
		{"", "2026-12-25"},
		{"2026-12-25", ""},
		{"2026-12-1", "2026-12-25"},
		{"2026-02-29", "2026-03-01"},
		{"2026-12-20T00:00:00Z", "2026-12-21"},
		{" 2026-12-20", "2026-12-21"},
		{"2026-12-20", "2026-12-21 "},
		{"2026-12-25", "2026-12-24"}, // reversed
		{"2026-12-25", "2026-12-26"}, // future
		{"2026-11-24", "2026-12-25"}, // 32 days
		{"2025-12-24", "2025-12-25"}, // 366 days before today
	} {
		_, err := PulseDailyUsage(t.Context(), 1, tc[0], tc[1], now)
		require.ErrorIs(t, err, ErrInvalidPulseRange, "expected invalid range %v", tc)
	}

	_, err := PulseDailyUsage(t.Context(), 0, "2026-12-25", "2026-12-25", now)
	require.Error(t, err)
}

func TestPulseDailyUsageCachingAndSettleWindow(t *testing.T) {
	db := setupLogQueryTestDB(t)
	resetPulseDailyUsageCache(t)

	loc := pulseUsageLocation
	at := func(day, hour, min int) int64 {
		return time.Date(2026, 12, day, hour, min, 0, 0, loc).Unix()
	}
	require.NoError(t, db.Create(&[]Log{
		{UserId: 1, Type: LogTypeConsume, CreatedAt: at(23, 12, 0), ModelName: "m1", Quota: 100},
		{UserId: 1, Type: LogTypeConsume, CreatedAt: at(24, 23, 59), ModelName: "m1", Quota: 200},
		{UserId: 1, Type: LogTypeConsume, CreatedAt: at(25, 0, 1), ModelName: "m1", Quota: 300},
	}).Error)

	// 00:05 UTC+8: day 22 (empty) and day 23 are settled; day 24 is within 10m settle window; day 25 is today.
	early := time.Date(2026, 12, 25, 0, 5, 0, 0, loc)
	first, err := PulseDailyUsage(t.Context(), 1, "2026-12-22", "2026-12-25", early)
	require.NoError(t, err)
	require.True(t, first.Days[0].IsFinal)  // 22 (empty)
	require.True(t, first.Days[1].IsFinal)  // 23
	require.False(t, first.Days[2].IsFinal) // 24 (settle window)
	require.False(t, first.Days[3].IsFinal) // 25 (today)

	// Mutate returned pointers/slices to prove cache holds independent copies.
	*first.Days[1].RecordedConsumeQuota = 999999
	first.Days[1].Models[0].RecordedConsumeQuota = 999999

	// Insert late rows into every day; settled days (22, 23) stay cached while unsettled (24, 25) update live.
	require.NoError(t, db.Create(&[]Log{
		{UserId: 1, Type: LogTypeConsume, CreatedAt: at(22, 12, 0), ModelName: "late", Quota: 50},
		{UserId: 1, Type: LogTypeConsume, CreatedAt: at(23, 13, 0), ModelName: "late", Quota: 60},
		{UserId: 1, Type: LogTypeConsume, CreatedAt: at(24, 23, 59), ModelName: "late", Quota: 70},
		{UserId: 1, Type: LogTypeConsume, CreatedAt: at(25, 0, 4), ModelName: "late", Quota: 80},
	}).Error)

	second, err := PulseDailyUsage(t.Context(), 1, "2026-12-22", "2026-12-25", early)
	require.NoError(t, err)
	require.Nil(t, second.Days[0].RecordedConsumeQuota)                // 22 cached as empty
	require.Equal(t, int64(100), *second.Days[1].RecordedConsumeQuota) // 23 cached & uncorrupted
	require.Equal(t, int64(270), *second.Days[2].RecordedConsumeQuota) // 24 read live
	require.Equal(t, int64(380), *second.Days[3].RecordedConsumeQuota) // 25 read live

	// At 00:10 UTC+8, day 24 crosses settle threshold and becomes cached.
	settled := time.Date(2026, 12, 25, 0, 10, 0, 0, loc)
	third, err := PulseDailyUsage(t.Context(), 1, "2026-12-24", "2026-12-24", settled)
	require.NoError(t, err)
	require.True(t, third.Days[0].IsFinal)
	require.Equal(t, int64(270), *third.Days[0].RecordedConsumeQuota)

	// Fully cached settled range succeeds without touching LOG_DB.
	prevLogDB := LOG_DB
	LOG_DB = nil
	t.Cleanup(func() { LOG_DB = prevLogDB })
	cachedOnly, err := PulseDailyUsage(t.Context(), 1, "2026-12-22", "2026-12-24", settled)
	require.NoError(t, err)
	require.Equal(t, int64(370), *cachedOnly.RecordedConsumeQuota)
}

type pulseRedisCommandCounter struct{ n atomic.Int64 }

func (h *pulseRedisCommandCounter) BeforeProcess(ctx context.Context, _ redis.Cmder) (context.Context, error) {
	h.n.Add(1)
	return ctx, nil
}
func (h *pulseRedisCommandCounter) AfterProcess(context.Context, redis.Cmder) error { return nil }
func (h *pulseRedisCommandCounter) BeforeProcessPipeline(ctx context.Context, cmds []redis.Cmder) (context.Context, error) {
	h.n.Add(int64(len(cmds)))
	return ctx, nil
}
func (h *pulseRedisCommandCounter) AfterProcessPipeline(context.Context, []redis.Cmder) error {
	return nil
}

func TestPulseDailyUsageRedisCacheAndFailureShortCircuit(t *testing.T) {
	db := setupLogQueryTestDB(t)
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr(), MaxRetries: -1})
	counter := &pulseRedisCommandCounter{}
	client.AddHook(counter)
	t.Cleanup(func() { _ = client.Close() })

	oldRDB, oldEnabled := common.RDB, common.RedisEnabled
	common.RDB, common.RedisEnabled = client, true
	pulseDailyUsageCacheOnce, pulseDailyUsageCache = sync.Once{}, nil
	t.Cleanup(func() {
		common.RDB, common.RedisEnabled = oldRDB, oldEnabled
		pulseDailyUsageCacheOnce, pulseDailyUsageCache = sync.Once{}, nil
	})

	loc := pulseUsageLocation
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, loc)
	require.NoError(t, db.Create(&[]Log{
		{UserId: 1, Type: LogTypeConsume, CreatedAt: time.Date(2026, 12, 20, 10, 0, 0, 0, loc).Unix(), ModelName: "m", Quota: 11},
		{UserId: 1, Type: LogTypeConsume, CreatedAt: time.Date(2026, 12, 23, 10, 0, 0, 0, loc).Unix(), ModelName: "m", Quota: 22},
	}).Error)

	// Settled days round-trip through Redis JSON, including empty days.
	first, err := PulseDailyUsage(t.Context(), 1, "2026-12-20", "2026-12-24", now)
	require.NoError(t, err)
	require.Equal(t, int64(33), *first.RecordedConsumeQuota)
	require.Len(t, mr.Keys(), 5)
	prevLogDB := LOG_DB
	LOG_DB = nil
	cached, err := PulseDailyUsage(t.Context(), 1, "2026-12-20", "2026-12-24", now)
	LOG_DB = prevLogDB
	require.NoError(t, err)
	require.Equal(t, first, cached)
	require.Nil(t, cached.Days[1].RecordedConsumeQuota)
	require.NotNil(t, cached.Days[1].Models)
	require.Empty(t, cached.Days[1].Models)

	// A failing Redis is consulted once, then the request falls back to the
	// log database instead of paying a Redis round trip per day.
	mr.SetError("boom")
	before := counter.n.Load()
	fallback, err := PulseDailyUsage(t.Context(), 1, "2026-12-01", "2026-12-24", now)
	require.NoError(t, err)
	require.Equal(t, int64(33), *fallback.RecordedConsumeQuota)
	require.Len(t, fallback.Days, 24)
	require.Equal(t, int64(1), counter.n.Load()-before)
}

func TestPulseDailyUsageChunkingAndPartialCache(t *testing.T) {
	db := setupLogQueryTestDB(t)
	resetPulseDailyUsageCache(t)

	loc := pulseUsageLocation
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, loc)
	var rows []Log
	for d := 1; d <= 16; d++ {
		rows = append(rows, Log{
			UserId:           1,
			Type:             LogTypeConsume,
			CreatedAt:        time.Date(2026, 12, d, 10, 0, 0, 0, loc).Unix(),
			ModelName:        "gpt-5",
			Quota:            int(d * 10),
			PromptTokens:     d,
			CompletionTokens: d * 2,
		})
	}
	require.NoError(t, db.Create(&rows).Error)

	// Pre-populate cache for middle days 6..8, then query 1..16 (exercises chunking + split uncached spans).
	mid, err := PulseDailyUsage(t.Context(), 1, "2026-12-06", "2026-12-08", now)
	require.NoError(t, err)
	require.Equal(t, int64(60+70+80), *mid.RecordedConsumeQuota)

	full, err := PulseDailyUsage(t.Context(), 1, "2026-12-01", "2026-12-16", now)
	require.NoError(t, err)
	require.Len(t, full.Days, 16)
	var expected int64
	for d := 1; d <= 16; d++ {
		want := int64(d * 10)
		expected += want
		require.NotNil(t, full.Days[d-1].RecordedConsumeQuota)
		require.Equal(t, want, *full.Days[d-1].RecordedConsumeQuota)
	}
	require.Equal(t, expected, *full.RecordedConsumeQuota)
}

func TestPulseDailyUsageSlotIsolationAndBusy(t *testing.T) {
	db := setupLogQueryTestDB(t)
	resetPulseDailyUsageCache(t)

	loc := pulseUsageLocation
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, loc)
	require.NoError(t, db.Create(&Log{
		UserId:    1,
		Type:      LogTypeConsume,
		CreatedAt: time.Date(2026, 12, 24, 12, 0, 0, 0, loc).Unix(),
		ModelName: "m1",
		Quota:     42,
	}).Error)

	oldWait := usageSlotWait
	usageSlotWait = 30 * time.Millisecond
	t.Cleanup(func() { usageSlotWait = oldWait })

	// Filling personalUsageSlots must not block PulseDailyUsage.
	for i := 0; i < cap(personalUsageSlots); i++ {
		personalUsageSlots <- struct{}{}
	}
	t.Cleanup(func() {
		for len(personalUsageSlots) > 0 {
			<-personalUsageSlots
		}
	})
	rep, err := PulseDailyUsage(t.Context(), 1, "2026-12-24", "2026-12-24", now)
	require.NoError(t, err)
	require.Equal(t, int64(42), *rep.RecordedConsumeQuota)

	// Filling pulseDailyUsageSlots blocks uncached queries with errUsageQueryBusy,
	// while fully cached settled queries still succeed without acquiring a slot.
	for i := 0; i < cap(pulseDailyUsageSlots); i++ {
		pulseDailyUsageSlots <- struct{}{}
	}
	t.Cleanup(func() {
		for len(pulseDailyUsageSlots) > 0 {
			<-pulseDailyUsageSlots
		}
	})
	cachedRep, err := PulseDailyUsage(t.Context(), 1, "2026-12-24", "2026-12-24", now)
	require.NoError(t, err)
	require.Equal(t, int64(42), *cachedRep.RecordedConsumeQuota)

	_, err = PulseDailyUsage(t.Context(), 1, "2026-12-25", "2026-12-25", now)
	require.ErrorIs(t, err, errUsageQueryBusy)
}

func TestPulseDailyUsageAcrossDatabases(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			var driver gorm.Dialector = sqlite.Open(":memory:")
			if dialect == "mysql" {
				if os.Getenv("TEST_MYSQL_DSN") == "" {
					t.Skip("no disposable MySQL")
				}
				driver = mysql.Open(os.Getenv("TEST_MYSQL_DSN"))
			}
			if dialect == "postgres" {
				if os.Getenv("TEST_POSTGRES_DSN") == "" {
					t.Skip("no disposable PostgreSQL")
				}
				driver = postgres.Open(os.Getenv("TEST_POSTGRES_DSN"))
			}
			db, err := gorm.Open(driver, &gorm.Config{})
			require.NoError(t, err)
			prevDB, prevLogDB := DB, LOG_DB
			DB, LOG_DB = db, db
			t.Cleanup(func() { DB, LOG_DB = prevDB, prevLogDB })
			require.NoError(t, db.Migrator().DropTable(&Log{}))
			require.NoError(t, db.AutoMigrate(&Log{}))
			resetPulseDailyUsageCache(t)

			loc := pulseUsageLocation
			now := time.Date(2026, 12, 25, 12, 0, 0, 0, loc)
			require.NoError(t, db.Create(&[]Log{
				{UserId: 7, Type: LogTypeConsume, CreatedAt: time.Date(2026, 12, 23, 0, 0, 0, 0, loc).Unix(), ModelName: "claude", Quota: 120, PromptTokens: 30, CompletionTokens: 10},
				{UserId: 7, Type: LogTypeConsume, CreatedAt: time.Date(2026, 12, 23, 23, 59, 59, 0, loc).Unix(), ModelName: "claude", Quota: 80, PromptTokens: 20, CompletionTokens: 5},
				{UserId: 7, Type: LogTypeConsume, CreatedAt: time.Date(2026, 12, 24, 0, 0, 0, 0, loc).Unix(), ModelName: "gpt-4o", Quota: 50, PromptTokens: 10, CompletionTokens: 4},
				{UserId: 7, Type: LogTypeRefund, CreatedAt: time.Date(2026, 12, 24, 1, 0, 0, 0, loc).Unix(), ModelName: "gpt-4o", Quota: 50},
			}).Error)

			report, err := PulseDailyUsage(t.Context(), 7, "2026-12-23", "2026-12-24", now)
			require.NoError(t, err)
			require.NotNil(t, report.RecordedConsumeQuota)
			require.Equal(t, int64(250), *report.RecordedConsumeQuota)
			require.Len(t, report.Days, 2)
			require.Equal(t, int64(200), *report.Days[0].RecordedConsumeQuota)
			require.Equal(t, []PulseDailyUsageModel{
				{ModelName: "claude", RecordedConsumeQuota: 200, RecordCount: 2, PromptTokens: 50, CompletionTokens: 15},
			}, report.Days[0].Models)
			require.Equal(t, int64(50), *report.Days[1].RecordedConsumeQuota)
			require.Equal(t, []PulseDailyUsageModel{
				{ModelName: "gpt-4o", RecordedConsumeQuota: 50, RecordCount: 1, PromptTokens: 10, CompletionTokens: 4},
			}, report.Days[1].Models)
		})
	}
}
