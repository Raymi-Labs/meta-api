package model

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

const logMaxMatchedUsers = 200

var errInvalidLogUserMatch = errors.New("请求参数无效")

func isLogUserKeyword(s string) bool {
	return s != "" && !isDigitsOnly(s) && !strings.HasPrefix(s, "name:")
}

// UserMatch pins either the IDs or the historical substring predicate, including
// on an empty first page. Direct numeric and name: filters are already stable.
func (f AdminLogQueryFilters) UserMatch() string {
	if !isLogUserKeyword(strings.TrimSpace(f.Username)) {
		return ""
	}
	if len(f.UserIDs) == 0 {
		return "contains"
	}
	ids := make([]string, len(f.UserIDs))
	for i, id := range f.UserIDs {
		ids[i] = strconv.Itoa(id)
	}
	return "ids:" + strings.Join(ids, ",")
}

// A replay is an admin-only filter, never proof of ownership. Only accept the
// canonical, strictly increasing positive ID list returned by UserMatch.
func parseLogUserMatch(match string) ([]int, error) {
	if match == "contains" {
		return nil, nil
	}
	list, ok := strings.CutPrefix(match, "ids:")
	if !ok || strings.Count(list, ",") >= logMaxMatchedUsers {
		return nil, errInvalidLogUserMatch
	}
	var ids []int
	for _, s := range strings.Split(list, ",") {
		id, err := strconv.Atoi(s)
		if err != nil || id <= 0 || strconv.Itoa(id) != s || (len(ids) > 0 && id <= ids[len(ids)-1]) {
			return nil, errInvalidLogUserMatch
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// ResolveAdminLogUserIDs checks one identity field at a time on the primary DB,
// including deleted users. A display name cannot add accounts to an email search.
func ResolveAdminLogUserIDs(ctx context.Context, keyword, match string) ([]int, error) {
	keyword = strings.TrimSpace(keyword)
	if !isLogUserKeyword(keyword) {
		if match != "" {
			return nil, errInvalidLogUserMatch
		}
		return nil, nil
	}
	if !utf8.ValidString(keyword) || strings.ContainsRune(keyword, 0) || utf8.RuneCountInString(keyword) > 256 {
		return nil, errInvalidLogUserMatch
	}
	if match != "" {
		return parseLogUserMatch(match)
	}
	if DB == nil {
		return nil, errors.New("加载日志失败")
	}
	columns := []string{"username", "display_name"}
	if strings.Contains(keyword, "@") {
		columns = []string{"email", "username", "display_name"}
	}
	for _, column := range columns {
		ids, err := findLogUserIDs(DB.WithContext(ctx).Unscoped().Model(&User{}), column, keyword)
		if err != nil {
			common.SysError("failed to resolve log user: " + err.Error())
			return nil, errors.New("加载日志失败")
		}
		if len(ids) > logMaxMatchedUsers {
			return nil, errors.New("匹配超过 200 个，请缩小关键词。")
		}
		if len(ids) != 0 {
			sort.Ints(ids)
			return ids, nil
		}
	}
	return nil, nil
}

// Only the constant fields above are used. The primary key is unique within a
// single field. Count verified matches, not candidates from a loose collation.
func findLogUserIDs(db *gorm.DB, column, keyword string) ([]int, error) {
	q := db.Select("id", column)
	if column == "username" {
		q = q.Where("username = ?", keyword)
	} else {
		keyword = strings.ToLower(keyword)
		if db.Dialector.Name() == "sqlite" {
			// SQLite's built-in LOWER only folds ASCII. Keep non-ASCII candidates
			// for Go to check even when the search uses different casing.
			q = q.Where("LOWER(TRIM("+column+")) = ? OR "+column+" GLOB '*[^ -~]*'", keyword)
		} else {
			q = q.Where("LOWER(TRIM("+column+")) = ?", keyword)
		}
	}
	rows, err := q.Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int
	for rows.Next() {
		var id int
		var value string
		if err := rows.Scan(&id, &value); err != nil {
			return nil, err
		}
		if column != "username" {
			value = strings.ToLower(strings.TrimSpace(value))
		}
		if id > 0 && value == keyword {
			ids = append(ids, id)
			if len(ids) > logMaxMatchedUsers {
				break
			}
		}
	}
	return ids, rows.Err()
}
