package model

import (
	"context"
	"errors"

	"gorm.io/gorm"
)

const LogExportMaxRows = 10000

func applyUserLogFilters(tx *gorm.DB, userID int, filters AdminLogQueryFilters) (*gorm.DB, error) {
	// Only fields accepted by the self-service list are allowed here.
	return applyAdminLogFilters(tx.Where("logs.user_id = ?", userID), AdminLogQueryFilters{
		LogType: filters.LogType, StartTimestamp: filters.StartTimestamp, EndTimestamp: filters.EndTimestamp,
		ModelName: filters.ModelName, ModelMatch: filters.ModelMatch, TokenName: filters.TokenName, Group: filters.Group, RequestID: filters.RequestID,
		// 付款方筛选只带令牌范围；渠道与厂商范围是管理员视图专用，不向本人接口开放。
		Scope: LogScope{TokenIDs: filters.Scope.TokenIDs, ExcludeTokenIDs: filters.Scope.ExcludeTokenIDs},
	}, false)
}

// WalkExportLogs freezes the ordered IDs in one bounded read. A later insert
// cannot enter a batch, even with an earlier timestamp or a lower type in the
// same second. The database orders NULL types exactly as it does for the list.
func WalkExportLogs(ctx context.Context, filters AdminLogQueryFilters, userID int, admin bool, write func(*Log) error) error {
	if !admin && userID <= 0 {
		return errors.New("无效的用户")
	}
	base := LOG_DB.WithContext(ctx).Model(&Log{})
	var err error
	if admin {
		base, err = applyAdminLogFilters(base, filters, true)
	} else {
		base, err = applyUserLogFilters(base, userID, filters)
	}
	if err != nil {
		return err
	}
	var ids []int
	if err := base.Session(&gorm.Session{}).Order(logListOrderBy(filters, !admin)).
		Limit(LogExportMaxRows+1).Pluck("logs.id", &ids).Error; err != nil {
		return err
	}
	if len(ids) > LogExportMaxRows {
		return errors.New("导出超过 10000 条，请缩小筛选范围")
	}

	const batchSize = 250
	for start := 0; start < len(ids); start += batchSize {
		batch := ids[start:min(start+batchSize, len(ids))]
		var rows []*Log
		// Reapply the original scope, including self-service ownership. Fail
		// instead of returning a partial CSV if a selected row disappeared.
		if err := base.Session(&gorm.Session{}).Where("logs.id IN ?", batch).Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) != len(batch) {
			return errors.New("日志记录已变化，请重新导出")
		}
		byID := make(map[int]*Log, len(rows))
		for _, row := range rows {
			byID[row.Id] = row
		}
		for i, id := range batch {
			rows[i] = byID[id]
		}
		if !admin {
			formatUserLogs(rows, start)
		}
		for _, row := range rows {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := write(row); err != nil {
				return err
			}
		}
	}
	return nil
}
