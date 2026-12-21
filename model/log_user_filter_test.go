package model

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestLogUserFilterExactIDAcrossQueries(t *testing.T) {
	db := setupLogQueryTestDB(t)
	now := time.Now().Unix()
	for _, row := range []Log{
		{UserId: 1481, Username: "old-name", Quota: 10},
		{UserId: 1481, Username: "豆豆", Quota: 20},
		{UserId: 14810, Username: "1481", Quota: 300},
		{UserId: 148, Username: "contains1481", Quota: 400},
	} {
		row.Type, row.CreatedAt, row.Group = LogTypeConsume, now-2, "default"
		row.PromptTokens, row.CompletionTokens, row.Other = 100, 10, `{"cache_tokens":50}`
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		input string
		id    int
		count int64
		quota int
	}{
		{" 001481 ", 1481, 2, 30},
		{"999999", 999999, 0, 0},
		{"name:1481", 14810, 1, 300},
		{"豆豆", 1481, 1, 20},
		{"%", 0, 0, 0},
		{"1 OR 1=1", 0, 0, 0},
	} {
		t.Run(tc.input, func(t *testing.T) {
			rows, total, err := GetAllLogs(0, now-20, now, "", tc.input, "", 0, 1, 0, "", "")
			if err != nil || total != tc.count {
				t.Fatalf("list total=%d err=%v", total, err)
			}
			for _, row := range rows {
				if row.UserId != tc.id {
					t.Fatalf("wrong user: %+v", row)
				}
			}
			stat, err := SumUsedQuota(0, now-20, now, "", tc.input, "", 0, "", "", true)
			if err != nil || stat.Quota != tc.quota || int64(stat.Rpm) != tc.count {
				t.Fatalf("stat=%+v err=%v", stat, err)
			}
			if tc.count > 0 && (stat.CacheHitRate != 0.5 || stat.CacheGlobalRate != 0.5) {
				t.Fatalf("cache stats must follow the same user: %+v", stat)
			}
			f := AdminLogQueryFilters{Username: tc.input, StartTimestamp: now - 20, EndTimestamp: now}
			groups, err := GetLogGroupSummary(f)
			if err != nil {
				t.Fatal(err)
			}
			var sum int64
			for _, group := range groups {
				sum += group.Quota
			}
			if sum != int64(tc.quota) {
				t.Fatalf("group quota=%d", sum)
			}
			top, _, err := GetTopUsers(f, 10, "desc", "desc")
			if err != nil {
				t.Fatal(err)
			}
			for _, user := range top {
				if user.UserID != tc.id {
					t.Fatalf("wrong ranked user: %+v", user)
				}
			}
		})
	}
	for _, input := range []string{"0", strings.Repeat("9", 100), "name: "} {
		if _, _, err := GetAllLogs(0, 0, 0, "", input, "", 0, 20, 0, "", ""); err == nil {
			t.Fatalf("invalid input accepted: %q", input)
		}
		if _, err := SumUsedQuota(0, 0, 0, "", input, "", 0, "", "", true); err == nil {
			t.Fatalf("invalid stat input accepted: %q", input)
		}
	}
	// A self-service numeric username remains a username, never an arbitrary ID.
	stat, err := SumUsedQuota(0, now-20, now, "", "1481", "", 0, "", "", false)
	if err != nil || stat.Quota != 300 {
		t.Fatalf("self numeric username changed: %+v %v", stat, err)
	}
	rows, total, err := GetUserLogs(14810, 0, now-20, now, "", "", 0, 20, "", "")
	if err != nil || total != 1 || len(rows) != 1 || rows[0].UserId != 14810 {
		t.Fatalf("self logs changed: %v %d %v", rows, total, err)
	}
}

func TestResolveAdminLogUserIDsAndSafety(t *testing.T) {
	db := setupLogQueryTestDB(t)
	originDB := DB
	DB = db
	t.Cleanup(func() { DB = originDB })
	if err := db.AutoMigrate(&User{}); err != nil {
		t.Fatalf("migrate users: %v", err)
	}
	seed := []User{
		{Id: 301, Username: "google_301", DisplayName: "Sample Person", Email: "fixture-user@example.com", AffCode: "aff-301"},
		{Id: 302, Username: "google_3010", DisplayName: "Other Person", Email: "other@example.com", AffCode: "aff-302"},
		{Id: 303, Username: "deleted_acct", DisplayName: "Gone User", Email: "deleted@example.com", AffCode: "aff-303"},
		{Id: 304, Username: "dup_one", DisplayName: "Shared Name", Email: "dup@example.com", AffCode: "aff-304"},
		{Id: 305, Username: "dup_two", DisplayName: "shared name", Email: "DUP@example.com", AffCode: "aff-305"},
		{Id: 306, Username: "mix@example.com", DisplayName: "Mix One", Email: "", AffCode: "aff-306"},
		{Id: 307, Username: "mix_other", DisplayName: "Mix Two", Email: "mix@example.com", AffCode: "aff-307"},
	}
	for i := range seed {
		if err := db.Create(&seed[i]).Error; err != nil {
			t.Fatalf("seed user %d: %v", seed[i].Id, err)
		}
	}
	if err := db.Delete(&User{}, 303).Error; err != nil {
		t.Fatalf("soft delete user: %v", err)
	}

	for _, tc := range []struct {
		keyword string
		want    []int
	}{
		{"", nil},
		{"   ", nil},
		{"301", nil},
		{" 00301 ", nil},
		{"name:google_301", nil},
		{"google_301", []int{301}},
		{"fixture-user@example.com", []int{301}},
		{"  Fixture-User@EXAMPLE.COM ", []int{301}},
		{"Sample Person", []int{301}},
		{"sample person", []int{301}},
		{"deleted@example.com", []int{303}},
		{"deleted_acct", []int{303}},
		{"Gone User", []int{303}},
		{"dup@example.com", []int{304, 305}},
		{"Shared Name", []int{304, 305}},
		{"mix@example.com", []int{307}},
		{"google_121", nil},
		{"nonexistent@example.com", nil},
	} {
		got, err := ResolveAdminLogUserIDs(context.Background(), tc.keyword, "")
		if err != nil {
			t.Fatalf("keyword=%q unexpected err: %v", tc.keyword, err)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("keyword=%q got=%v want=%v", tc.keyword, got, tc.want)
		}
	}

	// Self-service filtering must never honor admin UserIDs.
	now := time.Now().Unix()
	for _, row := range []Log{
		{UserId: 301, Username: "google_301", Type: LogTypeConsume, Quota: 100, CreatedAt: now},
		{UserId: 302, Username: "google_3010", Type: LogTypeConsume, Quota: 200, CreatedAt: now},
	} {
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	selfRows, selfTotal, err := GetUserLogsFilteredContext(context.Background(), 302, AdminLogQueryFilters{
		UserIDs: []int{301}, Username: "google_301",
	}, 0, 10)
	if err != nil || selfTotal != 1 || len(selfRows) != 1 || selfRows[0].UserId != 302 {
		t.Fatalf("self query leaked admin UserIDs: total=%d rows=%+v err=%v", selfTotal, selfRows, err)
	}

	// Exceeding the 200-user cap fails closed.
	crowded := make([]User, logMaxMatchedUsers+1)
	for i := range crowded {
		crowded[i] = User{
			Id:          20000 + i,
			Username:    fmt.Sprintf("crowd_%d", i),
			DisplayName: "Crowded Display",
			AffCode:     fmt.Sprintf("aff-crowd-%d", i),
		}
	}
	if err := db.CreateInBatches(crowded, 100).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveAdminLogUserIDs(context.Background(), "Crowded Display", ""); err == nil {
		t.Fatalf("expected error when > %d users match", logMaxMatchedUsers)
	}

	// Canceled context fails closed rather than silently falling back to LIKE.
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ResolveAdminLogUserIDs(canceledCtx, "google_301", ""); err == nil {
		t.Fatalf("expected error on canceled context")
	}
}

func TestLogListOrderingAndShortCircuit(t *testing.T) {
	db := setupLogQueryTestDB(t)
	now := time.Now().Unix()
	for _, row := range []Log{
		{UserId: 1, Username: "alice", Type: LogTypeConsume, Quota: 10, CreatedAt: now - 10},
		{UserId: 1, Username: "alice", Type: LogTypeError, Quota: 0, CreatedAt: now - 10},
		{UserId: 2, Username: "bob", Type: LogTypeConsume, Quota: 20, CreatedAt: now - 5},
	} {
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}

	// Verify ordering decision across filter shapes.
	for _, tc := range []struct {
		name      string
		filters   AdminLogQueryFilters
		self      bool
		wantOrder string
	}{
		{"no time range", AdminLogQueryFilters{Username: "alice"}, false, "logs.id desc"},
		{"self with range", AdminLogQueryFilters{StartTimestamp: now - 20, EndTimestamp: now}, true, "logs.id desc"},
		{"request_id with range", AdminLogQueryFilters{StartTimestamp: now - 20, EndTimestamp: now, RequestID: "req-1"}, false, "logs.id desc"},
		{"single resolved user", AdminLogQueryFilters{StartTimestamp: now - 20, EndTimestamp: now, UserIDs: []int{1}}, false, "logs.id desc"},
		{"multi resolved users", AdminLogQueryFilters{StartTimestamp: now - 20, EndTimestamp: now, UserIDs: []int{1, 2}}, false, "logs.created_at desc, logs.type desc, logs.id desc"},
		{"pure numeric id", AdminLogQueryFilters{StartTimestamp: now - 20, EndTimestamp: now, Username: "1"}, false, "logs.id desc"},
		{"explicit name:", AdminLogQueryFilters{StartTimestamp: now - 20, EndTimestamp: now, Username: "name:alice"}, false, "logs.id desc"},
		{"fuzzy username with range", AdminLogQueryFilters{StartTimestamp: now - 20, EndTimestamp: now, Username: "ali"}, false, "logs.created_at desc, logs.type desc, logs.id desc"},
		{"unfiltered admin with range", AdminLogQueryFilters{StartTimestamp: now - 20, EndTimestamp: now}, false, "logs.created_at desc, logs.type desc, logs.id desc"},
	} {
		if got := logListOrderBy(tc.filters, tc.self); got != tc.wantOrder {
			t.Fatalf("%s: order=%q want=%q", tc.name, got, tc.wantOrder)
		}
	}

	// Verify total == 0 and offset >= total short-circuit before running SELECT *.
	var queryCount int
	if err := db.Callback().Query().Before("gorm:query").Register("test:count_queries", func(*gorm.DB) {
		queryCount++
	}); err != nil {
		t.Fatal(err)
	}
	queryCount = 0
	rows, total, err := GetAllLogsFiltered(context.Background(), AdminLogQueryFilters{
		StartTimestamp: now - 20, EndTimestamp: now, Username: "no-such-user",
	}, 0, 100)
	if err != nil || total != 0 || len(rows) != 0 {
		t.Fatalf("empty search failed: rows=%d total=%d err=%v", len(rows), total, err)
	}
	if queryCount != 1 {
		t.Fatalf("expected 1 COUNT query on empty result, got %d queries", queryCount)
	}

	queryCount = 0
	rows, total, err = GetAllLogsFiltered(context.Background(), AdminLogQueryFilters{
		StartTimestamp: now - 20, EndTimestamp: now, Username: "ali",
	}, 100, 100)
	if err != nil || total != 2 || len(rows) != 0 {
		t.Fatalf("out-of-range page failed: rows=%d total=%d err=%v", len(rows), total, err)
	}
	if queryCount != 1 {
		t.Fatalf("expected 1 COUNT query on offset >= total, got %d queries", queryCount)
	}

	queryCount = 0
	rows, total, err = GetUserLogsFilteredContext(context.Background(), 9999, AdminLogQueryFilters{
		StartTimestamp: now - 20, EndTimestamp: now,
	}, 0, 100)
	if err != nil || total != 0 || len(rows) != 0 {
		t.Fatalf("empty self search failed: rows=%d total=%d err=%v", len(rows), total, err)
	}
	if queryCount != 1 {
		t.Fatalf("expected 1 COUNT query on empty self result, got %d queries", queryCount)
	}
}

func TestWalkExportLogsTimeOrderNoGapsOrDuplicates(t *testing.T) {
	db := setupLogQueryTestDB(t)
	// Seed 520 rows spanning 3 export batches (250 + 250 + 20) with ties on
	// created_at and across multiple log types.
	batch := make([]Log, 0, 520)
	typesCycle := []int{LogTypeConsume, LogTypeError, LogTypeRefund}
	for i := 0; i < 520; i++ {
		batch = append(batch, Log{
			UserId:    1 + (i % 2),
			Username:  "cursor-user",
			Type:      typesCycle[i%len(typesCycle)],
			CreatedAt: 1000 + int64(i/40), // 40 rows per second across 3 types
			Quota:     i + 1,
		})
	}
	if err := db.CreateInBatches(batch, 100).Error; err != nil {
		t.Fatal(err)
	}

	seen := make(map[int]bool, 520)
	var prev *Log
	err := WalkExportLogs(context.Background(), AdminLogQueryFilters{
		StartTimestamp: 1000,
		EndTimestamp:   2000,
		UserIDs:        []int{1, 2},
	}, 9, true, func(row *Log) error {
		if seen[row.Id] {
			t.Fatalf("duplicate exported row id=%d", row.Id)
		}
		seen[row.Id] = true
		if prev != nil {
			if row.CreatedAt > prev.CreatedAt ||
				(row.CreatedAt == prev.CreatedAt && row.Type > prev.Type) ||
				(row.CreatedAt == prev.CreatedAt && row.Type == prev.Type && row.Id >= prev.Id) {
				t.Fatalf("order violation: prev=(%d,%d,%d) cur=(%d,%d,%d)",
					prev.CreatedAt, prev.Type, prev.Id, row.CreatedAt, row.Type, row.Id)
			}
		}
		cp := *row
		prev = &cp
		return nil
	})
	if err != nil {
		t.Fatalf("WalkExportLogs: %v", err)
	}
	if len(seen) != 520 {
		t.Fatalf("expected 520 unique rows, got %d", len(seen))
	}
}

// Exercise actual SQL and collation behaviour on the configured drivers. Both
// tables shadow the real ones for the lifetime of this pinned connection.
func TestLogUserFilterAcrossDialects(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			db := openUsageLogTestDB(t, dialect)
			err := db.Connection(func(conn *gorm.DB) error {
				conn = conn.Session(&gorm.Session{NewDB: true})
				oldDB, oldLogDB := DB, LOG_DB
				DB, LOG_DB = conn, conn
				defer func() { DB, LOG_DB = oldDB, oldLogDB }()
				collation := ""
				if dialect == "mysql" {
					collation = " CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"
				}
				require.NoError(t, conn.Exec("CREATE TEMPORARY TABLE users (id INTEGER PRIMARY KEY, username VARCHAR(191), email VARCHAR(191), display_name VARCHAR(191))"+collation).Error)
				require.NoError(t, conn.Exec("CREATE TEMPORARY TABLE logs (id INTEGER PRIMARY KEY, user_id INTEGER, username VARCHAR(191), created_at BIGINT, type INTEGER)").Error)
				testLogIdentityPriority(t, conn)
				testLogExportSnapshot(t, conn)
				return nil
			})
			require.NoError(t, err)
		})
	}
}

func testLogIdentityPriority(t *testing.T, db *gorm.DB) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, db.Exec(`INSERT INTO users VALUES
		(1, 'alice', ' A@example.test ', ' ÉLODIE '),
		(2, 'a@example.test', '', 'alice'),
		(3, 'other', '', 'a@example.test'),
		(4, 'dave', '', ' David Jones ')`).Error)
	for keyword, want := range map[string]int{
		"a@example.test": 1, "alice": 1, "élodie": 1, "ÉLODIE": 1, " DAVID jones ": 4,
	} {
		ids, err := ResolveAdminLogUserIDs(ctx, keyword, "")
		require.NoError(t, err)
		require.Equal(t, []int{want}, ids, keyword)
	}
	// The SQL collation may put 201 near matches ahead of the genuine rows.
	// The cap applies to normalized identities, even when the first 201 differ.
	insert := func(first, count int, name string) {
		t.Helper()
		var args []any
		for i := first; i < first+count; i++ {
			args = append(args, i, fmt.Sprintf("u%d", i), name)
		}
		values := strings.TrimSuffix(strings.Repeat("(?,?,'',?),", count), ",")
		require.NoError(t, db.Exec("INSERT INTO users VALUES "+values, args...).Error)
	}
	insert(100, 201, "Zoë")
	insert(400, 200, "Zoe")
	ids, err := ResolveAdminLogUserIDs(ctx, "Zoe", "")
	require.NoError(t, err)
	require.Len(t, ids, 200)
	require.Equal(t, 400, ids[0])
	require.Equal(t, 599, ids[199])
	replayed, err := ResolveAdminLogUserIDs(ctx, "Zoe", AdminLogQueryFilters{Username: "Zoe", UserIDs: ids}.UserMatch())
	require.NoError(t, err)
	require.Equal(t, ids, replayed)
	insert(600, 1, "Zoe")
	_, err = ResolveAdminLogUserIDs(ctx, "Zoe", "")
	require.ErrorContains(t, err, "200")
}

func testLogExportSnapshot(t *testing.T, db *gorm.DB) {
	t.Helper()
	ctx := context.Background()
	// The NULL block crosses a batch boundary whether it sorts first or last.
	for start := 1; start <= 521; start += 100 {
		var args []any
		size := min(100, 522-start)
		for i := start; i < start+size; i++ {
			var kind any = LogTypeError
			if i <= 260 {
				kind = nil
			}
			args = append(args, i, i%2+1, kind)
		}
		values := strings.TrimSuffix(strings.Repeat("(?,?,'old_user',100,?),", size), ",")
		require.NoError(t, db.Exec("INSERT INTO logs VALUES "+values, args...).Error)
	}
	require.NoError(t, db.Exec("INSERT INTO logs VALUES (522,3,'oldXuser',100,2)").Error)
	f := AdminLogQueryFilters{StartTimestamp: 90, EndTimestamp: 110, UserIDs: []int{1, 2}}
	var want []int
	for offset := 0; offset < 521; offset += 100 {
		rows, total, err := GetAllLogsFiltered(ctx, f, offset, 100)
		require.NoError(t, err)
		require.EqualValues(t, 521, total)
		for _, row := range rows {
			want = append(want, row.Id)
		}
	}
	require.Len(t, want, 521)
	for _, tc := range []struct {
		username string
		total    int64
	}{{"1", 260}, {"name:old_user", 521}, {"old_", 521}} {
		_, total, err := GetAllLogsFiltered(ctx, AdminLogQueryFilters{Username: tc.username, StartTimestamp: 90, EndTimestamp: 110}, 0, 10)
		require.NoError(t, err)
		require.Equal(t, tc.total, total, tc.username)
	}
	var got []int
	err := WalkExportLogs(ctx, f, 9, true, func(row *Log) error {
		got = append(got, row.Id)
		if len(got) == 1 {
			return db.Exec("INSERT INTO logs VALUES (523,1,'old_user',100,2), (524,2,'old_user',99,5)").Error
		}
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, want, got)
}

func TestLogUserFilterParameterized(t *testing.T) {
	db := setupLogQueryTestDB(t).Session(&gorm.Session{DryRun: true})
	tx, err := applyLogUserFilter(db.Model(&Log{}), "1481", true)
	require.NoError(t, err)
	var logs []Log
	tx = tx.Find(&logs)
	require.Contains(t, tx.Statement.SQL.String(), "logs.user_id = ?")
	require.NotContains(t, tx.Statement.SQL.String(), "1481")
	require.Equal(t, []any{1481}, tx.Statement.Vars)
}
