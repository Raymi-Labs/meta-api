package model

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// GroupHealthMetric is an absolute snapshot of one process-local hourly bucket.
// Its random ID makes snapshots idempotent, including a retry after an ambiguous
// database timeout; other replicas have separate IDs and are summed at query time.
// No channel, account, token, user, prompt, or request identifier is stored.
type GroupHealthMetric struct {
	VideoTiming VideoTaskTiming `gorm:"-" json:"-"`

	ID                string `gorm:"type:varchar(36);primaryKey"`
	GroupName         string `gorm:"size:64;index:idx_group_health_window,priority:1"`
	ModelName         string `gorm:"size:255;index:idx_group_health_model,priority:1"`
	BucketTs          int64  `gorm:"index:idx_group_health_window,priority:2;index:idx_group_health_model,priority:2;index"`
	ProbeCount        int64  `gorm:"not null;default:0"`
	ProbeSuccessCount int64  `gorm:"not null;default:0"`
	// Computed only after merging replicas for an exact group/model/hour.
	ProbeBucketCount        int64 `gorm:"-"`
	ProbeSuccessBucketCount int64 `gorm:"-"`
	RequestCount            int64
	SuccessCount            int64
	ServiceFailureCount     int64 `gorm:"not null;default:0"`
	ExcludedUserErrorCount  int64 `gorm:"not null;default:0"`
	ClientCanceledCount     int64 `gorm:"not null;default:0"`
	TTFTSumMs               int64
	TTFTCount               int64
	CompletionSumMs         int64
	CompletionCount         int64
	CacheReadTokens         int64 `gorm:"default:0"`
	CacheInputTokens        int64 `gorm:"default:0"`
	CacheSampleCount        int64 `gorm:"default:0"`
	InputTokens             int64 `gorm:"not null;default:0"`
	OutputTokens            int64 `gorm:"not null;default:0"`
	UsageSampleCount        int64 `gorm:"not null;default:0"`
	ThroughputOutputTokens  int64 `gorm:"not null;default:0"`
	GenerationSumMs         int64 `gorm:"not null;default:0"`
	ThroughputSampleCount   int64 `gorm:"not null;default:0"`
	UpdatedAt               int64 `gorm:"autoUpdateTime:false"`
}

// Separate storage keeps hourly readers and rollback versions compatible.
type GroupHealthHalfHourMetric struct {
	ID                string `gorm:"type:varchar(36);primaryKey"`
	GroupName         string `gorm:"size:64;index:idx_group_health_half_hour_window,priority:1"`
	ModelName         string `gorm:"size:255;index:idx_group_health_half_hour_model,priority:1"`
	BucketTs          int64  `gorm:"index:idx_group_health_half_hour_window,priority:2;index:idx_group_health_half_hour_model,priority:2;index"`
	ProbeCount        int64  `gorm:"not null;default:0"`
	ProbeSuccessCount int64  `gorm:"not null;default:0"`
	// Computed only after merging replicas for an exact group/model/hour.
	ProbeBucketCount        int64 `gorm:"-"`
	ProbeSuccessBucketCount int64 `gorm:"-"`
	RequestCount            int64
	SuccessCount            int64
	ServiceFailureCount     int64 `gorm:"not null;default:0"`
	ExcludedUserErrorCount  int64 `gorm:"not null;default:0"`
	ClientCanceledCount     int64 `gorm:"not null;default:0"`
	TTFTSumMs               int64
	TTFTCount               int64
	CompletionSumMs         int64
	CompletionCount         int64
	CacheReadTokens         int64 `gorm:"default:0"`
	CacheInputTokens        int64 `gorm:"default:0"`
	CacheSampleCount        int64 `gorm:"default:0"`
	InputTokens             int64 `gorm:"not null;default:0"`
	OutputTokens            int64 `gorm:"not null;default:0"`
	UsageSampleCount        int64 `gorm:"not null;default:0"`
	ThroughputOutputTokens  int64 `gorm:"not null;default:0"`
	GenerationSumMs         int64 `gorm:"not null;default:0"`
	ThroughputSampleCount   int64 `gorm:"not null;default:0"`
	UpdatedAt               int64 `gorm:"autoUpdateTime:false"`
}

// GroupHealthMinuteMetric keeps only the per-group counters used by the
// admin overview. Model-level charts and probe sampling use the older tables.
type GroupHealthMinuteMetric struct {
	ID                     string `gorm:"type:varchar(36);primaryKey"`
	GroupName              string `gorm:"size:64"`
	BucketTs               int64  `gorm:"index"`
	RequestCount           int64
	SuccessCount           int64
	ServiceFailureCount    int64
	ExcludedUserErrorCount int64
	ClientCanceledCount    int64
	TTFTSumMs              int64
	TTFTCount              int64
	CompletionSumMs        int64
	CompletionCount        int64
	UpdatedAt              int64 `gorm:"autoUpdateTime:false"`
}

func SaveGroupHealthMinuteSnapshots(ctx context.Context, rows []GroupHealthMetric) error {
	if len(rows) == 0 {
		return nil
	}
	snapshots := make([]GroupHealthMinuteMetric, len(rows))
	for i, row := range rows {
		snapshots[i] = GroupHealthMinuteMetric{
			ID: row.ID, GroupName: row.GroupName, BucketTs: row.BucketTs, UpdatedAt: row.UpdatedAt,
			RequestCount: row.RequestCount, SuccessCount: row.SuccessCount, ServiceFailureCount: row.ServiceFailureCount,
			ExcludedUserErrorCount: row.ExcludedUserErrorCount, ClientCanceledCount: row.ClientCanceledCount,
			TTFTSumMs: row.TTFTSumMs, TTFTCount: row.TTFTCount,
			CompletionSumMs: row.CompletionSumMs, CompletionCount: row.CompletionCount,
		}
	}
	return DB.WithContext(ctx).Clauses(clause.OnConflict{UpdateAll: true}).CreateInBatches(&snapshots, 100).Error
}

func SaveGroupHealthSnapshots(ctx context.Context, rows []GroupHealthMetric) error {
	return saveGroupHealthSnapshots(ctx, rows, DB)
}

func SaveGroupHealthHalfHourSnapshots(ctx context.Context, rows []GroupHealthMetric) error {
	return saveGroupHealthSnapshots(ctx, rows, DB.Table(DB.NamingStrategy.TableName("GroupHealthHalfHourMetric")))
}

func saveGroupHealthSnapshots(ctx context.Context, rows []GroupHealthMetric, db *gorm.DB) error {
	if len(rows) == 0 {
		return nil
	}
	return db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"probe_count", "probe_success_count", "request_count", "success_count", "service_failure_count", "excluded_user_error_count", "client_canceled_count", "ttft_sum_ms", "ttft_count",
			"completion_sum_ms", "completion_count", "cache_read_tokens", "cache_input_tokens", "cache_sample_count", "updated_at",
			"input_tokens", "output_tokens", "usage_sample_count", "throughput_output_tokens", "generation_sum_ms", "throughput_sample_count",
		}),
	}).CreateInBatches(&rows, 100).Error
}

func QueryGroupHealthMetrics(ctx context.Context, groups []string, modelName string, start, end int64, bucketSeconds ...int64) ([]GroupHealthMetric, error) {
	var models []string
	if modelName != "" {
		models = []string{modelName}
	}
	return QueryGroupHealthMetricsForModels(ctx, groups, models, start, end, bucketSeconds...)
}

// nil modelNames means the authorized all-model view; an empty non-nil list
// denies all. Batch callers must supply their permission-filtered model list.
func QueryGroupHealthMetricsForModels(ctx context.Context, groups, modelNames []string, start, end int64, bucketSeconds ...int64) ([]GroupHealthMetric, error) {
	rows := make([]GroupHealthMetric, 0)
	if len(groups) == 0 || (modelNames != nil && len(modelNames) == 0) {
		return rows, nil
	}
	db := DB
	if len(bucketSeconds) > 0 && bucketSeconds[0] == 1800 {
		db = db.Table(DB.NamingStrategy.TableName("GroupHealthHalfHourMetric"))
	}
	query := db.WithContext(ctx).Model(&GroupHealthMetric{}).
		Select("group_name, model_name, bucket_ts, SUM(probe_count) AS probe_count, SUM(probe_success_count) AS probe_success_count, SUM(request_count) AS request_count, SUM(success_count) AS success_count, SUM(service_failure_count) AS service_failure_count, SUM(excluded_user_error_count) AS excluded_user_error_count, SUM(client_canceled_count) AS client_canceled_count, SUM(ttft_sum_ms) AS ttft_sum_ms, SUM(ttft_count) AS ttft_count, SUM(completion_sum_ms) AS completion_sum_ms, SUM(completion_count) AS completion_count, SUM(cache_read_tokens) AS cache_read_tokens, SUM(cache_input_tokens) AS cache_input_tokens, SUM(cache_sample_count) AS cache_sample_count, SUM(input_tokens) AS input_tokens, SUM(output_tokens) AS output_tokens, SUM(usage_sample_count) AS usage_sample_count, SUM(throughput_output_tokens) AS throughput_output_tokens, SUM(generation_sum_ms) AS generation_sum_ms, SUM(throughput_sample_count) AS throughput_sample_count, MAX(updated_at) AS updated_at").
		Where("group_name IN ? AND bucket_ts >= ? AND bucket_ts <= ?", groups, start, end)
	if modelNames != nil {
		query = query.Where("model_name IN ?", modelNames)
	}
	err := query.Group("group_name, model_name, bucket_ts").Scan(&rows).Error
	return rows, err
}

// SumGroupHealthMetricsByGroup totals every group across all models and
// replicas in [start, end]. Admin overview only: no group or model filter.
func SumGroupHealthMetricsByGroup(ctx context.Context, start, end, bucketSeconds int64) ([]GroupHealthMetric, error) {
	rows := make([]GroupHealthMetric, 0)
	var source any = &GroupHealthMetric{}
	switch bucketSeconds {
	case 60:
		source = &GroupHealthMinuteMetric{}
	case 1800:
		source = &GroupHealthHalfHourMetric{}
	}
	err := DB.WithContext(ctx).Model(source).
		Select("group_name, SUM(request_count) AS request_count, SUM(success_count) AS success_count, SUM(service_failure_count) AS service_failure_count, SUM(excluded_user_error_count) AS excluded_user_error_count, SUM(client_canceled_count) AS client_canceled_count, SUM(ttft_sum_ms) AS ttft_sum_ms, SUM(ttft_count) AS ttft_count, SUM(completion_sum_ms) AS completion_sum_ms, SUM(completion_count) AS completion_count, MAX(updated_at) AS updated_at").
		Where("bucket_ts >= ? AND bucket_ts <= ?", start, end).
		Group("group_name").
		Scan(&rows).Error
	return rows, err
}

func DeleteExpiredGroupHealthMinuteMetrics(ctx context.Context, now time.Time) error {
	return DB.WithContext(ctx).Where("bucket_ts < ?", now.Add(-2*time.Hour).Unix()).Delete(&GroupHealthMinuteMetric{}).Error
}

func DeleteExpiredGroupHealthHalfHourMetrics(ctx context.Context, now time.Time) error {
	return DB.WithContext(ctx).Where("bucket_ts < ?", now.Add(-7*24*time.Hour).Unix()).Delete(&GroupHealthHalfHourMetric{}).Error
}

func DeleteExpiredGroupHealthMetrics(ctx context.Context, now time.Time) error {
	return DB.WithContext(ctx).Where("bucket_ts < ?", now.Add(-7*24*time.Hour).Unix()).Delete(&GroupHealthMetric{}).Error
}

// HasConfiguredGroupModel includes disabled abilities: a configured model whose
// channels are all down is an availability failure, while a typo is not a sample.
func HasConfiguredGroupModel(group, modelName string, allowedChannels []int) bool {
	if DB == nil || group == "" || group == "auto" || modelName == "" {
		return false
	}
	if allowedChannels != nil && len(allowedChannels) == 0 {
		return false
	}
	var count int64
	query := DB.Model(&Ability{}).Where(commonGroupCol+" = ? AND model = ?", group, modelName)
	if len(allowedChannels) > 0 {
		query = query.Where("channel_id IN ?", allowedChannels)
	}
	return query.Limit(1).Count(&count).Error == nil && count > 0
}

// ChannelHealthProbeTargets represents upstream availability, including the
// channel's other configured models and disabled routes, never the tester's group.
func ChannelHealthProbeTargets(ctx context.Context, channelID int) ([]Ability, error) {
	var targets []Ability
	err := DB.WithContext(ctx).Model(&Ability{}).Where("channel_id = ?", channelID).
		Select(commonGroupCol + ", model, channel_id").Find(&targets).Error
	return targets, err
}
