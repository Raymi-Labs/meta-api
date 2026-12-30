package model

import (
	"errors"
	"sort"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var contentLogOptionMutex sync.Mutex
var errContentLogOptionKey = errors.New("请整组保存内容日志设置")

func isContentLogOption(key string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(key)), operation_setting.ContentLogPrefix)
}

// Hold the same lock from DB read/write through publication. Readers see either
// the old policy or the complete new one, including on other nodes after sync.
func publishContentLogOptions(s operation_setting.ContentLogSetting, fields map[string]string) {
	common.OptionMapRWMutex.Lock()
	defer common.OptionMapRWMutex.Unlock()
	if common.OptionMap == nil {
		common.OptionMap = make(map[string]string)
	}
	for field, value := range fields {
		common.OptionMap[operation_setting.ContentLogPrefix+field] = value
	}
	operation_setting.SetContentLogSetting(s)
}

func loadContentLogOptions(options []*Option) {
	fields := make(map[string]string)
	for _, o := range options {
		if strings.HasPrefix(o.Key, operation_setting.ContentLogPrefix) {
			fields[strings.TrimPrefix(o.Key, operation_setting.ContentLogPrefix)] = o.Value
		}
	}
	if len(fields) == 0 {
		fields = operation_setting.ContentLogDefaults()
	}
	s, err := operation_setting.ParseContentLogSettings(fields)
	if err != nil {
		// Never infer an empty allowlist from a partial/invalid configuration.
		common.SysLog("invalid content log settings, capture disabled")
		fields = operation_setting.ContentLogDefaults()
		s, _ = operation_setting.ParseContentLogSettings(fields)
	}
	publishContentLogOptions(s, fields)
}

func saveContentLogOptions(raw string) error {
	var input map[string]*string
	if common.UnmarshalJsonStr(raw, &input) != nil {
		return errContentLogOptionKey
	}
	fields := make(map[string]string, len(input))
	rows := make([]Option, 0, len(input))
	for key, v := range input {
		if v == nil || !strings.HasPrefix(key, operation_setting.ContentLogPrefix) {
			return errContentLogOptionKey
		}
		fields[strings.TrimPrefix(key, operation_setting.ContentLogPrefix)] = *v
		rows = append(rows, Option{Key: key, Value: *v})
	}
	s, err := operation_setting.ParseContentLogSettings(fields)
	if err != nil {
		return err
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Key < rows[j].Key })
	contentLogOptionMutex.Lock()
	defer contentLogOptionMutex.Unlock()
	err = DB.Transaction(func(tx *gorm.DB) error {
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "key"}},
			DoUpdates: clause.AssignmentColumns([]string{"key", "value"}),
		}).Create(&rows).Error
	})
	if err != nil {
		return err
	}
	publishContentLogOptions(s, fields)
	return nil
}
