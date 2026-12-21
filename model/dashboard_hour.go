package model

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"time"

	"github.com/samber/hot"
	"gorm.io/gorm"
)

const dashboardHourWindow = 48 * 3600

// Only unfiltered, complete site-wide hours can enter this process-local LRU.
// Cache no logs or account information. Each request verifies all inputs again.
type dashboardHour struct {
	digest [sha256.Size]byte
	usage  DashboardUsage
}

var siteDashboardCache = hot.NewHotCache[int64, dashboardHour](hot.LRU, 48).
	WithTTL(2 * time.Hour).Build()

var errDashboardHourChanged = errors.New("dashboard hour changed")
var errDashboardUseFlatScan = errors.New("dashboard requires original scan order")

// A digest covers exactly the inputs to add for a site-wide model bucket.
// Delimit strings by length. For MySQL hits only the 32-byte digest of other
// travels over the wire. Other drivers return text and hash it locally.
func hashDashboardRow(h hash.Hash, row dashboardUsageLog, compact bool) error {
	var buf [96]byte
	data := binary.AppendVarint(buf[:0], row.CreatedAt)
	for _, n := range []int{row.Type, row.Quota, row.PromptTokens, row.CompletionTokens, row.TokenId, len(row.TokenName), len(row.ModelName)} {
		data = binary.AppendVarint(data, int64(n))
	}
	h.Write(data)
	h.Write([]byte(row.TokenName))
	h.Write([]byte(row.ModelName))
	if compact {
		if len(row.Other) != sha256.Size {
			return errDashboardHourChanged
		}
		h.Write([]byte(row.Other))
	} else {
		digest := sha256.Sum256([]byte(row.Other))
		h.Write(digest[:])
	}
	return nil
}

type dashboardHourScan struct {
	hash   hash.Hash
	cached *dashboardHour
	fresh  *dashboardUsageAccumulator
}

func scanSiteDashboard(ctx context.Context, query *gorm.DB, start, end int64, limit int) (DashboardUsage, error) {
	candidates := make(map[int64]*dashboardHour)
	// Don't let long reports displace the rolling day or build unbounded IN lists.
	for hour := start - start%3600; hour <= end-3600; hour += 3600 {
		if hour < start {
			continue
		}
		if cached, ok, _ := siteDashboardCache.Get(hour); ok {
			candidates[hour] = &cached
		}
	}
	result, err := readDashboardHours(ctx, query, start, end, limit, candidates)
	if errors.Is(err, errDashboardHourChanged) && ctx.Err() == nil {
		// Drop the entire provisional snapshot. One fresh statement covers
		// both boundaries and every hour, even if writes raced validation.
		return readDashboardHours(ctx, query, start, end, limit, nil)
	}
	return result, err
}

func readDashboardHours(ctx context.Context, query *gorm.DB, start, end int64, limit int, candidates map[int64]*dashboardHour) (DashboardUsage, error) {
	const fields = "created_at, type, COALESCE(model_name, ''), COALESCE(quota, 0), COALESCE(prompt_tokens, 0), COALESCE(completion_tokens, 0), COALESCE(token_id, 0), COALESCE(token_name, ''), "
	query = query.Session(&gorm.Session{})
	compact := len(candidates) > 0 && query.Dialector.Name() == "mysql"
	if compact {
		hours := make([]int64, 0, len(candidates))
		for hour := range candidates {
			hours = append(hours, hour)
		}
		query = query.Select(fields+"CASE WHEN created_at - MOD(created_at, 3600) IN (?) THEN COALESCE(UNHEX(SHA2(COALESCE(other, ''), 256)), '') ELSE COALESCE(other, '') END", hours)
	} else {
		query = query.Select(fields + "COALESCE(other, '')")
	}
	rows, err := query.Rows()
	if err != nil {
		return DashboardUsage{}, err
	}
	defer rows.Close()
	total := newDashboardUsageAccumulator(start, end, false)
	hours := make(map[int64]*dashboardHourScan)
	var row dashboardUsageLog
	var gross int64
	bucketCount := 0
	for n := 0; rows.Next(); n++ {
		if n >= limit {
			return DashboardUsage{}, errors.New("统计记录过多，请缩短时间范围或指定用户")
		}
		if err := ctx.Err(); err != nil {
			return DashboardUsage{}, err
		}
		if err := rows.Scan(&row.CreatedAt, &row.Type, &row.ModelName, &row.Quota, &row.PromptTokens, &row.CompletionTokens, &row.TokenId, &row.TokenName, &row.Other); err != nil {
			return DashboardUsage{}, err
		}
		// Signed refunds may cancel an unsafe intermediate total if the
		// addition order changes. Revert to the flat scan for such ranges.
		if row.Quota < 0 || int64(row.Quota) > (1<<53-1)-gross {
			return DashboardUsage{}, errDashboardUseFlatScan
		}
		gross += int64(row.Quota)
		hour := row.CreatedAt - row.CreatedAt%3600
		target := total
		if hour >= start && hour <= end-3600 {
			part := hours[hour]
			if part == nil {
				part = &dashboardHourScan{hash: sha256.New(), cached: candidates[hour]}
				if part.cached == nil {
					part.fresh = newDashboardUsageAccumulator(hour, hour+3600, false)
				}
				hours[hour] = part
			}
			if err := hashDashboardRow(part.hash, row, compact && part.cached != nil); err != nil {
				return DashboardUsage{}, err
			}
			if part.cached != nil {
				continue
			}
			target = part.fresh
		}
		before := len(target.buckets)
		if err := target.add(row); err != nil {
			return DashboardUsage{}, fmt.Errorf("统计失败：%w", err)
		}
		bucketCount += len(target.buckets) - before
		if bucketCount > dashboardUsageBucketLimit {
			return DashboardUsage{}, errors.New("统计分组过多，请缩短时间范围或指定用户")
		}
	}
	if err := rows.Err(); err != nil {
		return DashboardUsage{}, err
	}
	// A previously cached hour with no remaining rows is absent from hours.
	// Never merge candidates that weren't observed in this result set.
	for hour, part := range hours {
		digest := [sha256.Size]byte(part.hash.Sum(nil))
		var usage DashboardUsage
		if part.cached != nil {
			if digest != part.cached.digest {
				return DashboardUsage{}, errDashboardHourChanged
			}
			usage = part.cached.usage
		} else {
			usage = part.fresh.finish()
			if len(usage.Rows) <= 1024 {
				siteDashboardCache.Set(hour, dashboardHour{digest, usage})
			}
		}
		if len(total.buckets)+len(usage.Rows) > dashboardUsageBucketLimit {
			return DashboardUsage{}, errors.New("统计分组过多，请缩短时间范围或指定用户")
		}
		if err := addDashboardUsageCounters(&total.result.Summary, usage.Summary); err != nil {
			return DashboardUsage{}, err
		}
		for _, bucket := range usage.Rows {
			// Callers own their rows. Don't expose a pointer into the cache.
			out := *bucket
			total.buckets[dashboardUsageKey{Hour: hour, Model: bucket.ModelName}] = &out
		}
	}
	if err := ctx.Err(); err != nil {
		return DashboardUsage{}, err
	}
	return total.finish(), nil
}
