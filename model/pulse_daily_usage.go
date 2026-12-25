package model

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/cachex"
	"github.com/samber/hot"
)

const (
	PulseDailyUsageMaxDays       = 31
	PulseDailyUsageMaxLookback   = 365
	pulseDailyUsageChunkDays     = 7
	pulseDailyUsageOffsetSeconds = 8 * 3600
	pulseDailyUsageDaySeconds    = 24 * 3600
	pulseDailyUsageSettleSeconds = 10 * 60
	pulseDailyUsageCacheTTL      = 7 * 24 * time.Hour
	pulseDailyUsageQueryTimeout  = 15 * time.Second
)

var (
	pulseUsageLocation   = time.FixedZone("UTC+8", pulseDailyUsageOffsetSeconds)
	ErrInvalidPulseRange = errors.New("invalid pulse usage date range")

	// Separate from dashboardUsageSlots and personalUsageSlots so Pulse batch
	// queries cannot starve console views and vice versa.
	pulseDailyUsageSlots = make(chan struct{}, 4)

	pulseDailyUsageCacheOnce sync.Once
	pulseDailyUsageCache     *cachex.HybridCache[PulseDailyUsageDay]
)

type PulseDailyUsageModel struct {
	ModelName            string `json:"model_name"`
	RecordedConsumeQuota int64  `json:"recorded_consume_quota"`
	RecordCount          int64  `json:"record_count"`
	PromptTokens         int64  `json:"prompt_tokens"`
	CompletionTokens     int64  `json:"completion_tokens"`
}

type PulseDailyUsageDay struct {
	Date                 string                 `json:"date"`
	IsFinal              bool                   `json:"is_final"`
	RecordedConsumeQuota *int64                 `json:"recorded_consume_quota"`
	Models               []PulseDailyUsageModel `json:"models"`
}

type PulseDailyUsageReport struct {
	StartDate            string               `json:"start_date"`
	EndDate              string               `json:"end_date"`
	Timezone             string               `json:"timezone"`
	Completeness         string               `json:"completeness"`
	RecordedConsumeQuota *int64               `json:"recorded_consume_quota"`
	Days                 []PulseDailyUsageDay `json:"days"`
}

func getPulseDailyUsageCache() *cachex.HybridCache[PulseDailyUsageDay] {
	pulseDailyUsageCacheOnce.Do(func() {
		pulseDailyUsageCache = cachex.NewHybridCache[PulseDailyUsageDay](cachex.HybridCacheConfig[PulseDailyUsageDay]{
			Namespace: cachex.Namespace("pulse_daily_usage:v1"),
			Redis:     common.RDB,
			RedisEnabled: func() bool {
				return common.RedisEnabled && common.RDB != nil
			},
			RedisCodec: cachex.JSONCodec[PulseDailyUsageDay]{},
			Memory: func() *hot.HotCache[string, PulseDailyUsageDay] {
				return hot.NewHotCache[string, PulseDailyUsageDay](hot.LRU, 4096).WithTTL(pulseDailyUsageCacheTTL).WithJanitor().Build()
			},
		})
	})
	return pulseDailyUsageCache
}

func pulseDailyUsageCacheKey(userID int, date string) string {
	return fmt.Sprintf("%d:%s", userID, date)
}

func PurgePulseDailyUsageCache() error {
	return getPulseDailyUsageCache().Purge()
}

func clonePulseDailyUsageDay(day PulseDailyUsageDay) PulseDailyUsageDay {
	cloned := PulseDailyUsageDay{
		Date:    day.Date,
		IsFinal: day.IsFinal,
		Models:  make([]PulseDailyUsageModel, len(day.Models)),
	}
	if day.RecordedConsumeQuota != nil {
		v := *day.RecordedConsumeQuota
		cloned.RecordedConsumeQuota = &v
	}
	copy(cloned.Models, day.Models)
	return cloned
}

func parsePulseUsageDate(raw string) (time.Time, error) {
	if len(raw) != 10 {
		return time.Time{}, ErrInvalidPulseRange
	}
	parsed, err := time.ParseInLocation("2006-01-02", raw, pulseUsageLocation)
	if err != nil || parsed.Format("2006-01-02") != raw {
		return time.Time{}, ErrInvalidPulseRange
	}
	return parsed, nil
}

// ValidatePulseDailyUsageRange checks strict YYYY-MM-DD bounds in UTC+8.
func ValidatePulseDailyUsageRange(startDate, endDate string, now time.Time) (time.Time, time.Time, int, error) {
	start, err := parsePulseUsageDate(startDate)
	if err != nil {
		return time.Time{}, time.Time{}, 0, ErrInvalidPulseRange
	}
	end, err := parsePulseUsageDate(endDate)
	if err != nil {
		return time.Time{}, time.Time{}, 0, ErrInvalidPulseRange
	}
	if end.Before(start) {
		return time.Time{}, time.Time{}, 0, ErrInvalidPulseRange
	}
	localNow := now.In(pulseUsageLocation)
	today := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, pulseUsageLocation)
	if end.After(today) {
		return time.Time{}, time.Time{}, 0, ErrInvalidPulseRange
	}
	earliest := today.AddDate(0, 0, -PulseDailyUsageMaxLookback)
	if start.Before(earliest) {
		return time.Time{}, time.Time{}, 0, ErrInvalidPulseRange
	}
	days := int((end.Unix()-start.Unix())/pulseDailyUsageDaySeconds) + 1
	if days < 1 || days > PulseDailyUsageMaxDays {
		return time.Time{}, time.Time{}, 0, ErrInvalidPulseRange
	}
	return start, end, days, nil
}

func PulseYesterdayUsage(ctx context.Context, userID int, now time.Time) (string, *int64, error) {
	day := now.In(pulseUsageLocation)
	end := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, pulseUsageLocation)
	start := end.AddDate(0, 0, -1)
	var sum *int64
	err := LOG_DB.WithContext(ctx).Model(&Log{}).Select("SUM(quota)").Where("user_id = ? AND type = ? AND created_at >= ? AND created_at < ?", userID, LogTypeConsume, start.Unix(), end.Unix()).Row().Scan(&sum)
	return start.Format("2006-01-02"), sum, err
}

// PulseDailyUsage aggregates recorded consume logs per UTC+8 calendar day and
// model for a bounded date range, keeping the exact quota-only semantics of
// PulseYesterdayUsage.
func PulseDailyUsage(ctx context.Context, userID int, startDate, endDate string, now time.Time) (PulseDailyUsageReport, error) {
	if userID <= 0 {
		return PulseDailyUsageReport{}, errors.New("invalid user scope")
	}
	start, end, dayCount, err := ValidatePulseDailyUsageRange(startDate, endDate, now)
	if err != nil {
		return PulseDailyUsageReport{}, err
	}

	days := make([]PulseDailyUsageDay, dayCount)
	dayStarts := make([]time.Time, dayCount)
	resolved := make([]bool, dayCount)
	cache := getPulseDailyUsageCache()
	// Each Redis call may block up to its own timeout; after the first cache
	// error, stop consulting the cache for this request so an unhealthy Redis
	// cannot multiply latency across up to 31 days.
	cacheOK := true
	hasUncached := false

	for i := 0; i < dayCount; i++ {
		dayStart := start.AddDate(0, 0, i)
		nextStart := dayStart.AddDate(0, 0, 1)
		dateStr := dayStart.Format("2006-01-02")
		isFinal := nextStart.Unix()+pulseDailyUsageSettleSeconds <= now.Unix()
		dayStarts[i] = dayStart
		days[i] = PulseDailyUsageDay{
			Date:    dateStr,
			IsFinal: isFinal,
			Models:  []PulseDailyUsageModel{},
		}
		if isFinal && cacheOK {
			key := pulseDailyUsageCacheKey(userID, dateStr)
			cached, found, cacheErr := cache.Get(key)
			if cacheErr != nil {
				cacheOK = false
			} else if found && cached.Date == dateStr {
				cloned := clonePulseDailyUsageDay(cached)
				cloned.Date = dateStr
				cloned.IsFinal = true
				days[i] = cloned
				resolved[i] = true
				continue
			}
		}
		hasUncached = true
	}

	if hasUncached {
		if LOG_DB == nil {
			return PulseDailyUsageReport{}, errors.New("log database unavailable")
		}
		release, err := acquireUsageSlot(ctx, pulseDailyUsageSlots)
		if err != nil {
			return PulseDailyUsageReport{}, err
		}
		defer release()

		queryCtx, cancel := context.WithTimeout(ctx, pulseDailyUsageQueryTimeout)
		defer cancel()

		for i := 0; i < dayCount; {
			if resolved[i] {
				i++
				continue
			}
			runEnd := i
			for runEnd < dayCount && !resolved[runEnd] && runEnd-i < pulseDailyUsageChunkDays {
				runEnd++
			}
			if err := queryCtx.Err(); err != nil {
				return PulseDailyUsageReport{}, err
			}
			chunkStart := dayStarts[i]
			chunkEnd := dayStarts[runEnd-1].AddDate(0, 0, 1)
			byDay, err := queryPulseDailyUsageChunk(queryCtx, userID, chunkStart.Unix(), chunkEnd.Unix())
			if err != nil {
				return PulseDailyUsageReport{}, err
			}
			for j := i; j < runEnd; j++ {
				dayBucket := dayStarts[j].Unix() + pulseDailyUsageOffsetSeconds
				models := byDay[dayBucket]
				if len(models) > 0 {
					var dayTotal int64
					for _, item := range models {
						dayTotal += item.RecordedConsumeQuota
					}
					days[j].RecordedConsumeQuota = &dayTotal
					days[j].Models = models
				} else {
					days[j].RecordedConsumeQuota = nil
					days[j].Models = []PulseDailyUsageModel{}
				}
				if days[j].IsFinal && cacheOK {
					if err := cache.SetWithTTL(pulseDailyUsageCacheKey(userID, days[j].Date), clonePulseDailyUsageDay(days[j]), pulseDailyUsageCacheTTL); err != nil {
						cacheOK = false
					}
				}
			}
			i = runEnd
		}
	}

	var total int64
	hasRecords := false
	for _, day := range days {
		if day.RecordedConsumeQuota != nil {
			total += *day.RecordedConsumeQuota
			hasRecords = true
		}
	}
	report := PulseDailyUsageReport{
		StartDate:    start.Format("2006-01-02"),
		EndDate:      end.Format("2006-01-02"),
		Timezone:     "UTC+8",
		Completeness: "unknown",
		Days:         days,
	}
	if hasRecords {
		report.RecordedConsumeQuota = &total
	}
	return report, nil
}

type pulseDailyUsageAggRow struct {
	DayBucket            int64          `gorm:"column:day_bucket"`
	ModelName            sql.NullString `gorm:"column:model_name"`
	RecordedConsumeQuota int64          `gorm:"column:recorded_consume_quota"`
	RecordCount          int64          `gorm:"column:record_count"`
	PromptTokens         int64          `gorm:"column:prompt_tokens"`
	CompletionTokens     int64          `gorm:"column:completion_tokens"`
}

func queryPulseDailyUsageChunk(ctx context.Context, userID int, startUnix, endUnix int64) (map[int64][]PulseDailyUsageModel, error) {
	// Integer modulo and subtraction work identically across SQLite, MySQL, and
	// PostgreSQL for positive Unix timestamps.
	const dayBucketExpr = "((created_at + 28800) - ((created_at + 28800) % 86400))"
	var rows []pulseDailyUsageAggRow
	err := LOG_DB.WithContext(ctx).Model(&Log{}).
		Select(dayBucketExpr+" AS day_bucket, "+
			"model_name, "+
			"COALESCE(SUM(quota), 0) AS recorded_consume_quota, "+
			"COUNT(*) AS record_count, "+
			"COALESCE(SUM(prompt_tokens), 0) AS prompt_tokens, "+
			"COALESCE(SUM(completion_tokens), 0) AS completion_tokens").
		Where("user_id = ? AND type = ? AND created_at >= ? AND created_at < ?", userID, LogTypeConsume, startUnix, endUnix).
		Group(dayBucketExpr + ", model_name").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	grouped := make(map[int64]map[string]PulseDailyUsageModel)
	for _, row := range rows {
		byModel := grouped[row.DayBucket]
		if byModel == nil {
			byModel = make(map[string]PulseDailyUsageModel)
			grouped[row.DayBucket] = byModel
		}
		name := row.ModelName.String
		agg := byModel[name]
		agg.ModelName = name
		agg.RecordedConsumeQuota += row.RecordedConsumeQuota
		agg.RecordCount += row.RecordCount
		agg.PromptTokens += row.PromptTokens
		agg.CompletionTokens += row.CompletionTokens
		byModel[name] = agg
	}

	result := make(map[int64][]PulseDailyUsageModel, len(grouped))
	for bucket, byModel := range grouped {
		models := make([]PulseDailyUsageModel, 0, len(byModel))
		for _, agg := range byModel {
			models = append(models, agg)
		}
		sort.Slice(models, func(a, b int) bool {
			if models[a].RecordedConsumeQuota != models[b].RecordedConsumeQuota {
				return models[a].RecordedConsumeQuota > models[b].RecordedConsumeQuota
			}
			return models[a].ModelName < models[b].ModelName
		})
		result[bucket] = models
	}
	return result, nil
}
