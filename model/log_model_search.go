package model

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"gorm.io/gorm"
)

// A resolved model predicate is a filter, never an authorization grant. A page can
// replay the returned kind without probing history again (including during export).
type LogModelMatch struct {
	kind  string
	value string
}

func (m LogModelMatch) Kind() string { return m.kind }

const logModelColumn = "logs.model_name"

// Keep the plain equality so an ordinary model_name index remains usable, even
// when the DB's default collation ignores case, accents or trailing spaces.
func exactLogModel(tx *gorm.DB, value string) *gorm.DB {
	tx = tx.Where(logModelColumn+" = ?", value)
	switch tx.Dialector.Name() {
	case "mysql":
		return tx.Where("BINARY logs.model_name = BINARY ?", value)
	case "postgres":
		return tx.Where(`logs.model_name COLLATE "C" = ?`, value)
	default: // SQLite
		return tx.Where("logs.model_name COLLATE BINARY = ?", value)
	}
}

func (f AdminLogQueryFilters) applyModel(tx *gorm.DB) (*gorm.DB, error) {
	m := f.ModelMatch
	switch m.kind {
	case "exact":
		return exactLogModel(tx, m.value), nil
	case "contains":
		// value is an escaped/bound pattern. Never use the default MySQL accent-
		// insensitive collation to match other identifiers as a side effect.
		switch tx.Dialector.Name() {
		case "mysql":
			return tx.Where("BINARY LOWER(logs.model_name) LIKE BINARY LOWER(?) ESCAPE '!'", m.value), nil
		case "postgres":
			return tx.Where(`LOWER(logs.model_name COLLATE "C") LIKE LOWER(CAST(? AS text) COLLATE "C") ESCAPE '!'`, m.value), nil
		default:
			return tx.Where("LOWER(logs.model_name) LIKE LOWER(?) ESCAPE '!'", m.value), nil
		}
	default:
		return applyExplicitLogTextFilter(tx, logModelColumn, f.ModelName)
	}
}

// ResolveLogModelMatch recognizes a complete, original ID in visible history,
// not in the selected dates, current page, catalog or consume-only statistics.
// selfID is the authenticated owner for self endpoints; 0 is admin scope.
func ResolveLogModelMatch(ctx context.Context, f AdminLogQueryFilters, selfID int, keyword, kind string) (LogModelMatch, error) {
	q := strings.TrimSpace(keyword)
	if q == "" && kind == "" {
		return LogModelMatch{}, nil
	}
	if selfID < 0 || q == "" || f.ModelName != "" || utf8.RuneCountInString(q) > 512 || !utf8.ValidString(q) || strings.ContainsRune(q, 0) {
		return LogModelMatch{}, errors.New("模型名称查询参数无效")
	}
	if kind == "" {
		history := applyLogScope(LOG_DB.WithContext(ctx).Table("logs"), f.Scope)
		if selfID > 0 {
			history = history.Where("logs.user_id = ?", selfID)
		}
		var found int
		if err := exactLogModel(history, q).Select("1").Limit(1).Scan(&found).Error; err != nil {
			return LogModelMatch{}, errors.New("查询日志失败")
		}
		if found == 1 {
			kind = "exact"
		} else {
			kind = "contains"
		}
	}
	switch kind {
	case "exact":
		return LogModelMatch{kind: kind, value: q}, nil
	case "contains":
		pattern, err := sanitizeContainsLikePattern(q)
		if err != nil {
			return LogModelMatch{}, err
		}
		if f.StartTimestamp <= 0 || f.EndTimestamp < f.StartTimestamp {
			return LogModelMatch{}, errors.New("请选择有效的时间范围")
		}
		return LogModelMatch{kind: kind, value: pattern}, nil
	default:
		return LogModelMatch{}, errors.New("模型名称查询参数无效")
	}
}
