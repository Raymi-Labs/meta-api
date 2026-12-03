package model

import (
	"bytes"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Each configured database is disposable. The same race exercises the actual
// dialect's unique constraint, conflict result and transaction isolation.
func TestVideoSubmissionDatabaseMatrix(t *testing.T) {
	for _, kind := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(kind, func(t *testing.T) {
			var driver gorm.Dialector = sqlite.Open(":memory:")
			if kind != "sqlite" {
				dsn := os.Getenv("H3_TEST_MYSQL_DSN")
				if kind == "postgres" {
					dsn = os.Getenv("H3_TEST_POSTGRES_DSN")
				}
				if dsn == "" {
					t.Skip("isolated DSN not configured")
				}
				if kind == "postgres" {
					driver = postgres.Open(dsn)
				} else {
					driver = mysql.Open(dsn)
				}
			}
			db, err := gorm.Open(driver)
			require.NoError(t, err)
			conn, err := db.DB()
			require.NoError(t, err)
			if kind == "sqlite" {
				conn.SetMaxOpenConns(1)
			}
			old := DB
			DB = db
			t.Cleanup(func() { DB = old; conn.Close() })
			require.NoError(t, db.AutoMigrate(&VideoSubmission{}, &VideoSubmissionPart{}, &Task{}))
			op := GenerateTaskID()
			var won atomic.Int32
			var wg sync.WaitGroup
			for i := 0; i < 8; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					r := VideoSubmission{ID: op, State: VideoPreparing, TaskID: GenerateTaskID()}
					ok, e := ClaimVideoSubmission(&r)
					if e != nil {
						t.Errorf("claim: %v", e)
					}
					if ok {
						won.Add(1)
					}
				}()
			}
			wg.Wait()
			require.EqualValues(t, 1, won.Load())
			r, err := GetVideoSubmission(op)
			require.NoError(t, err)
			data := bytes.Repeat([]byte("test"), 200000)
			task := &Task{TaskID: r.TaskID, Status: TaskStatusLocalVideo, Properties: Properties{OriginModelName: "MiniMax-H3"}}
			require.NoError(t, StoreVideoSubmission(task, data))
			v, err := ReadVideoSubmissionPayload(task.TaskID)
			require.NoError(t, err)
			require.Equal(t, data, v)
			require.NoError(t, TransitionVideoSubmission(task.TaskID, VideoFunding, VideoReady))
			require.NoError(t, TransitionVideoSubmission(task.TaskID, VideoReady, VideoSending))
			require.Error(t, TransitionVideoSubmission(task.TaskID, VideoReady, VideoSending))
			task.Status = TaskStatusVideoReview
			require.NoError(t, FinishVideoSubmission(task, VideoUncertain))
			require.Error(t, FinishVideoSubmission(task, VideoUncertain))
			rest, err := ReadVideoSubmissionPayload(task.TaskID)
			require.NoError(t, err)
			require.Empty(t, rest)
		})
	}
}
