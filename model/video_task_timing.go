package model

import (
	"context"
	"fmt"

	"github.com/QuantumNous/new-api/constant"
)

// Calculated from existing tasks at query time. No per-poll counters are persisted.
type VideoTaskTiming struct {
	WaitSeconds       int64
	WaitCount         int64
	CompletionSeconds int64
	CompletionCount   int64
}

func QueryVideoTaskTimings(ctx context.Context, groups, names []string, start, end, bucketSeconds int64) ([]GroupHealthMetric, error) {
	if len(groups) == 0 || len(names) == 0 {
		return nil, nil
	}
	if bucketSeconds != 1800 && bucketSeconds != 3600 {
		return nil, fmt.Errorf("invalid video timing bucket: %d", bucketSeconds)
	}
	groupCol := DB.Statement.Quote("group")
	modelCol := "json_extract(properties, '$.origin_model_name')"
	switch DB.Dialector.Name() {
	case "mysql":
		modelCol = "BINARY JSON_UNQUOTE(JSON_EXTRACT(properties, '$.origin_model_name'))"
		groupCol = "BINARY " + groupCol
	case "postgres":
		modelCol = "properties->>'origin_model_name'"
	}
	bucket := fmt.Sprintf("finish_time - (finish_time %% %d)", bucketSeconds)
	const started = "start_time BETWEEN submit_time AND finish_time"
	var rows []struct {
		GroupName       string
		ModelName       string
		BucketTs        int64
		UpdatedAt       int64
		VideoTaskTiming `gorm:"embedded"`
	}
	columns := fmt.Sprintf(`%s AS group_name, %s AS model_name, %s AS bucket_ts,
		MAX(finish_time) AS updated_at,
		SUM(CASE WHEN %[4]s THEN start_time - submit_time ELSE 0 END) AS wait_seconds,
		COUNT(CASE WHEN %[4]s THEN 1 END) AS wait_count,
		SUM(finish_time - submit_time) AS completion_seconds, COUNT(*) AS completion_count`,
		groupCol, modelCol, bucket, started)
	err := DB.WithContext(ctx).Model(&Task{}).Select(columns).
		Where("finish_time BETWEEN ? AND ? AND submit_time > 0 AND finish_time >= submit_time AND status = ?", start, end, TaskStatusSuccess).
		Where("action IN ?", []string{constant.TaskActionGenerate, constant.TaskActionTextGenerate, constant.TaskActionFirstTailGenerate, constant.TaskActionReferenceGenerate, constant.TaskActionRemix}).
		Where(groupCol+" IN ? AND "+modelCol+" IN ?", groups, names).
		Group("group_name, model_name, bucket_ts").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	metrics := make([]GroupHealthMetric, 0, len(rows))
	for _, row := range rows {
		metrics = append(metrics, GroupHealthMetric{
			GroupName: row.GroupName, ModelName: row.ModelName, BucketTs: row.BucketTs,
			UpdatedAt: row.UpdatedAt, VideoTiming: row.VideoTaskTiming,
		})
	}
	return metrics, nil
}
