package operation_setting

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
)

const (
	InvoiceContentOptionsKey      = "InvoiceContentOptions"
	MaxInvoiceContentRuneLen      = 128
	MaxInvoiceContentOptionsCount = 50
)

var (
	invoiceContentMu      sync.RWMutex
	invoiceContentOptions = DefaultInvoiceContentOptions()
)

func DefaultInvoiceContentOptions() []string {
	return []string{
		"*生产生活服务*技术服务费",
		"*生产生活服务*信息技术服务费",
		"*生产生活服务*软件服务费",
	}
}

func DefaultInvoiceContentOptionsText() string {
	return strings.Join(DefaultInvoiceContentOptions(), "\n")
}

func GetInvoiceContentOptions() []string {
	invoiceContentMu.RLock()
	defer invoiceContentMu.RUnlock()
	return slices.Clone(invoiceContentOptions)
}

func GetInvoiceContentOptionsText() string {
	invoiceContentMu.RLock()
	defer invoiceContentMu.RUnlock()
	return strings.Join(invoiceContentOptions, "\n")
}

func IsAllowedInvoiceContent(val string) bool {
	invoiceContentMu.RLock()
	defer invoiceContentMu.RUnlock()
	return slices.Contains(invoiceContentOptions, val)
}

func ParseAndValidateInvoiceContentOptions(raw string) ([]string, string, error) {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\r", "\n")
	seen := make(map[string]struct{})
	var items []string
	for line := range strings.SplitSeq(raw, "\n") {
		item := strings.TrimSpace(line)
		if item == "" {
			continue
		}
		if _, exists := seen[item]; exists {
			continue
		}
		if strings.IndexFunc(item, unicode.IsControl) >= 0 {
			return nil, "", errors.New("开票类目不能包含控制字符")
		}
		if utf8.RuneCountInString(item) > MaxInvoiceContentRuneLen {
			return nil, "", fmt.Errorf("单个开票类目不能超过 %d 个字符", MaxInvoiceContentRuneLen)
		}
		seen[item] = struct{}{}
		items = append(items, item)
	}
	if len(items) > MaxInvoiceContentOptionsCount {
		return nil, "", fmt.Errorf("开票类目最多配置 %d 项", MaxInvoiceContentOptionsCount)
	}
	if len(items) == 0 {
		return nil, "", errors.New("开票类目至少需要保留 1 项")
	}
	return items, strings.Join(items, "\n"), nil
}

func UpdateInvoiceContentOptions(raw string) (string, error) {
	items, canonical, err := ParseAndValidateInvoiceContentOptions(raw)
	if err != nil {
		return "", err
	}
	invoiceContentMu.Lock()
	invoiceContentOptions = items
	invoiceContentMu.Unlock()
	return canonical, nil
}

func LoadInvoiceContentOptionsFromDB(raw string) string {
	if strings.TrimSpace(raw) == "" {
		invoiceContentMu.Lock()
		invoiceContentOptions = DefaultInvoiceContentOptions()
		invoiceContentMu.Unlock()
		return DefaultInvoiceContentOptionsText()
	}
	canonical, err := UpdateInvoiceContentOptions(raw)
	if err != nil {
		common.SysLog("加载开票类目配置失败，保留上次有效配置：" + err.Error())
		return GetInvoiceContentOptionsText()
	}
	return canonical
}
