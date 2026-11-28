package model

import (
	"errors"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

type AdminLogQueryFilters struct {
	Scope          LogScope
	LogType        int
	StartTimestamp int64
	EndTimestamp   int64
	ModelName      string
	ModelMatch     LogModelMatch
	Username       string
	TokenName      string
	Channel        int
	Group          string
	RequestID      string
}

type TopUserStat struct {
	UserID           int    `json:"user_id" gorm:"column:user_id"`
	Username         string `json:"username" gorm:"column:username"`
	Group            string `json:"group" gorm:"column:user_group"`
	Quota            int    `json:"quota" gorm:"column:quota"`
	RequestCount     int    `json:"request_count" gorm:"column:request_count"`
	PromptTokens     int    `json:"prompt_tokens" gorm:"column:prompt_tokens"`
	CompletionTokens int    `json:"completion_tokens" gorm:"column:completion_tokens"`
}

func buildContainsLikePattern(input string) string {
	input = strings.TrimSpace(input)
	input = strings.ReplaceAll(input, "!", "!!")
	input = strings.ReplaceAll(input, "%", "!%")
	input = strings.ReplaceAll(input, "_", "!_")
	return "%" + input + "%"
}

// sanitizeContainsLikePattern 校验并生成带通配的模糊匹配 LIKE 模式。
// 返回值：
//   - ("", nil)：输入为空，调用方应跳过 LIKE 过滤
//   - (pattern, nil)：已转义并前后追加 %，配合 `LIKE ? ESCAPE '!'` 使用
//   - ("", error)：输入不合法（少于 2 个有效字符），错误消息可直接展示给用户
func sanitizeContainsLikePattern(input string) (string, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return "", nil
	}
	if len([]rune(trimmed)) < 2 {
		return "", errors.New("搜索关键词至少需要 2 个字符")
	}
	return buildContainsLikePattern(trimmed), nil
}

func applyExplicitLogTextFilter(tx *gorm.DB, column string, value string) (*gorm.DB, error) {
	if value == "" {
		return tx, nil
	}
	if strings.Contains(value, "%") {
		pattern, err := sanitizeLikePattern(value)
		if err != nil {
			return nil, err
		}
		return tx.Where(column+" LIKE ? ESCAPE '!'", pattern), nil
	}
	return tx.Where(column+" = ?", value), nil
}

// Numeric admin searches target the immutable user ID, not historical usernames.
// Self-service queries retain exact username semantics and never interpret IDs.
func applyLogUserFilter(tx *gorm.DB, keyword string, admin bool) (*gorm.DB, error) {
	if !admin {
		if keyword != "" {
			tx = tx.Where("logs.username = ?", keyword)
		}
		return tx, nil
	}
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return tx, nil
	}
	if strings.HasPrefix(keyword, "name:") {
		name := strings.TrimSpace(strings.TrimPrefix(keyword, "name:"))
		if name == "" {
			return nil, errors.New("用户名不能为空")
		}
		return tx.Where("logs.username = ?", name), nil
	}
	numeric := true
	for _, ch := range keyword {
		if ch < '0' || ch > '9' {
			numeric = false
			break
		}
	}
	if numeric {
		id, err := strconv.Atoi(keyword)
		if err != nil || id <= 0 {
			return nil, errors.New("用户 ID 必须是有效的正整数")
		}
		return tx.Where("logs.user_id = ?", id), nil
	}
	return tx.Where("logs.username LIKE ? ESCAPE '!'", buildContainsLikePattern(keyword)), nil
}

func applyAdminLogFilters(tx *gorm.DB, filters AdminLogQueryFilters, fuzzyUsername bool) (*gorm.DB, error) {
	if filters.LogType != LogTypeUnknown {
		tx = tx.Where("logs.type = ?", filters.LogType)
	}
	var err error
	if tx, err = filters.applyModel(tx); err != nil {
		return nil, err
	}
	if tx, err = applyLogUserFilter(tx, filters.Username, fuzzyUsername); err != nil {
		return nil, err
	}
	if filters.TokenName != "" {
		tx = tx.Where("logs.token_name = ?", filters.TokenName)
	}
	if filters.RequestID != "" {
		tx = tx.Where("logs.request_id = ?", filters.RequestID)
	}
	if filters.StartTimestamp != 0 {
		tx = tx.Where("logs.created_at >= ?", filters.StartTimestamp)
	}
	if filters.EndTimestamp != 0 {
		tx = tx.Where("logs.created_at <= ?", filters.EndTimestamp)
	}
	if filters.Channel != 0 {
		tx = tx.Where("logs.channel_id = ?", filters.Channel)
	}
	if filters.Group != "" {
		tx = tx.Where("logs."+logGroupCol+" = ?", filters.Group)
	}
	return applyLogScope(tx, filters.Scope), nil
}

func normalizeRankingOrder(order string) string {
	switch strings.ToLower(strings.TrimSpace(order)) {
	case "asc":
		return "asc"
	default:
		return "desc"
	}
}

func qualifiedLogGroupCol() string {
	if common.LogSqlType == common.DatabaseTypePostgreSQL || (common.LogSqlType == "" && common.UsingPostgreSQL) {
		return `logs."group"`
	}
	return "logs." + logGroupCol
}

func GetTopUsers(filters AdminLogQueryFilters, limit int, quotaOrder string, requestOrder string) ([]TopUserStat, []TopUserStat, error) {
	if limit <= 0 {
		limit = 10
	}
	if limit > 100 {
		limit = 100
	}

	quotaOrder = normalizeRankingOrder(quotaOrder)
	requestOrder = normalizeRankingOrder(requestOrder)

	baseQuery := LOG_DB.Table("logs")
	baseQuery, err := applyAdminLogFilters(baseQuery, filters, true)
	if err != nil {
		return nil, nil, err
	}

	groupCol := qualifiedLogGroupCol()
	selectClause := "logs.user_id, logs.username, " + groupCol + " as user_group, " +
		"COUNT(*) as request_count, " +
		"COALESCE(SUM(quota), 0) as quota, " +
		"COALESCE(SUM(prompt_tokens), 0) as prompt_tokens, " +
		"COALESCE(SUM(completion_tokens), 0) as completion_tokens"
	groupClause := "logs.user_id, logs.username, " + groupCol

	byQuota := make([]TopUserStat, 0, limit)
	quotaQuery := baseQuery.Session(&gorm.Session{}).
		Select(selectClause).
		Group(groupClause).
		Order("quota " + quotaOrder).
		Order("request_count " + quotaOrder).
		Order("logs.user_id asc").
		Limit(limit)
	if err := quotaQuery.Scan(&byQuota).Error; err != nil {
		return nil, nil, err
	}

	byRequests := make([]TopUserStat, 0, limit)
	requestQuery := baseQuery.Session(&gorm.Session{}).
		Select(selectClause).
		Group(groupClause).
		Order("request_count " + requestOrder).
		Order("quota " + requestOrder).
		Order("logs.user_id asc").
		Limit(limit)
	if err := requestQuery.Scan(&byRequests).Error; err != nil {
		return nil, nil, err
	}

	return byQuota, byRequests, nil
}
