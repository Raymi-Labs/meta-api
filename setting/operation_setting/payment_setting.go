package operation_setting

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/shopspring/decimal"
)

const MaxPayMethodMinTopUp int64 = 1_000_000_000

var (
	payMethodPlainIntegerRe = regexp.MustCompile(`^\d+$`)
	payMethodPlainMoneyRe   = regexp.MustCompile(`^\d+(\.\d{1,2})?$`)
	payMethodPlainCryptoRe  = regexp.MustCompile(`^\d+(\.\d{1,6})?$`)
)

type PaymentSetting struct {
	AmountOptions  []int           `json:"amount_options"`
	AmountDiscount map[int]float64 `json:"amount_discount"` // 充值金额对应的折扣，例如 100 元 0.9 表示 100 元充值享受 9 折优惠
}

// PaymentSnapshot holds a race-free copy of payment and quota display configuration.
type PaymentSnapshot struct {
	Price            float64
	MinTopUp         int
	USDExchangeRate  float64
	QuotaDisplayType string
	QuotaPerUnit     float64
	AmountOptions    []int
	AmountDiscount   map[int]float64
}

// 默认配置
var paymentSetting = PaymentSetting{
	AmountOptions:  []int{10, 20, 50, 100, 200, 500},
	AmountDiscount: map[int]float64{},
}

func init() {
	// 注册到全局配置管理器
	config.GlobalConfig.Register("payment_setting", &paymentSetting)
}

func GetPaymentSetting() *PaymentSetting {
	return &paymentSetting
}

// GetPaymentSnapshotLocked returns a deep copy of payment settings; caller must hold OptionMapRWMutex.
func GetPaymentSnapshotLocked() PaymentSnapshot {
	optionsCopy := make([]int, len(paymentSetting.AmountOptions))
	copy(optionsCopy, paymentSetting.AmountOptions)
	discountCopy := make(map[int]float64, len(paymentSetting.AmountDiscount))
	for k, v := range paymentSetting.AmountDiscount {
		discountCopy[k] = v
	}
	return PaymentSnapshot{
		Price:            Price,
		MinTopUp:         MinTopUp,
		USDExchangeRate:  USDExchangeRate,
		QuotaDisplayType: GetQuotaDisplayType(),
		QuotaPerUnit:     common.QuotaPerUnit,
		AmountOptions:    optionsCopy,
		AmountDiscount:   discountCopy,
	}
}

// GetPaymentSnapshot returns a race-free copy of payment settings under OptionMapRWMutex.RLock.
func GetPaymentSnapshot() PaymentSnapshot {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	return GetPaymentSnapshotLocked()
}

// FindPayMethod returns a shallow copy of the configured payment method matching type.
func FindPayMethod(method string) (map[string]string, bool) {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	for _, payMethod := range PayMethods {
		if payMethod["type"] == method {
			copied := make(map[string]string, len(payMethod))
			for k, v := range payMethod {
				copied[k] = v
			}
			return copied, true
		}
	}
	return nil, false
}

func parseStrictDecimalField(raw string, pattern *regexp.Regexp) (decimal.Decimal, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return decimal.Zero, nil
	}
	if !pattern.MatchString(trimmed) {
		return decimal.Zero, errors.New("格式不合法")
	}
	value, err := decimal.NewFromString(trimmed)
	if err != nil || value.IsNegative() {
		return decimal.Zero, errors.New("须为非负数字")
	}
	return value, nil
}

// ValidatePayMethodsJSON validates PayMethods JSON array structure and optional threshold fields.
// Uses map[string]any first so JSON null values are rejected rather than coerced to "".
func ValidatePayMethodsJSON(jsonString string) ([]map[string]string, error) {
	trimmed := strings.TrimSpace(jsonString)
	if !strings.HasPrefix(trimmed, "[") {
		return nil, errors.New("充值方式设置须为 JSON 数组，且每项的 type 及其他字段均为字符串")
	}
	var rawItems []map[string]any
	if err := common.Unmarshal([]byte(trimmed), &rawItems); err != nil || rawItems == nil {
		return nil, errors.New("充值方式设置须为 JSON 数组，且每项的 type 及其他字段均为字符串")
	}
	parsed := make([]map[string]string, 0, len(rawItems))
	seenTypes := make(map[string]struct{}, len(rawItems))
	for index, rawItem := range rawItems {
		if rawItem == nil {
			return nil, fmt.Errorf("充值方式第 %d 项不能为空对象", index+1)
		}
		item := make(map[string]string, len(rawItem))
		for key, val := range rawItem {
			strVal, ok := val.(string)
			if !ok {
				return nil, fmt.Errorf("充值方式第 %d 项字段 %q 必须为字符串", index+1, key)
			}
			item[key] = strVal
		}
		typeVal, ok := item["type"]
		if !ok || typeVal == "" || strings.TrimSpace(typeVal) != typeVal {
			return nil, fmt.Errorf("充值方式第 %d 项的 type 不能为空或包含首尾空格", index+1)
		}
		if _, exists := seenTypes[typeVal]; exists {
			return nil, fmt.Errorf("充值方式存在重复的 type：%q", typeVal)
		}
		seenTypes[typeVal] = struct{}{}

		if raw := strings.TrimSpace(item["min_topup"]); raw != "" {
			if !payMethodPlainIntegerRe.MatchString(raw) {
				return nil, fmt.Errorf("充值方式 %q 的 min_topup 须为非负整数", typeVal)
			}
			val, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || val < 0 || val > MaxPayMethodMinTopUp {
				return nil, fmt.Errorf("充值方式 %q 的 min_topup 须为 0 至 %d 的整数", typeVal, MaxPayMethodMinTopUp)
			}
		}
		if raw := strings.TrimSpace(item["min_money"]); raw != "" {
			if _, err := parseStrictDecimalField(raw, payMethodPlainMoneyRe); err != nil {
				return nil, fmt.Errorf("充值方式 %q 的 min_money 须为非负数字且最多 2 位小数", typeVal)
			}
		}
		if raw := strings.TrimSpace(item["min_crypto_amount"]); raw != "" {
			if _, err := parseStrictDecimalField(raw, payMethodPlainCryptoRe); err != nil {
				return nil, fmt.Errorf("充值方式 %q 的 min_crypto_amount 须为非负数字且最多 6 位小数", typeVal)
			}
		}
		parsed = append(parsed, item)
	}
	return parsed, nil
}

// ParsePayMethodMinTopUp parses the optional min_topup field, returning 0 when unset or zero.
func ParsePayMethodMinTopUp(method map[string]string) (int64, error) {
	if method == nil {
		return 0, nil
	}
	raw := strings.TrimSpace(method["min_topup"])
	if raw == "" {
		return 0, nil
	}
	if !payMethodPlainIntegerRe.MatchString(raw) {
		return 0, fmt.Errorf("min_topup 须为非负整数")
	}
	val, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || val < 0 || val > MaxPayMethodMinTopUp {
		return 0, fmt.Errorf("min_topup 超出允许范围")
	}
	return val, nil
}

// PayMethodMinTopUp returns the configured positive minimum top-up unit count for a method, or 0.
func PayMethodMinTopUp(method map[string]string) int64 {
	val, err := ParsePayMethodMinTopUp(method)
	if err != nil || val <= 0 {
		return 0
	}
	return val
}

// PayMethodMinMoney returns the configured positive minimum CNY payment amount for a method, or zero.
func PayMethodMinMoney(method map[string]string) decimal.Decimal {
	if method == nil {
		return decimal.Zero
	}
	value, err := parseStrictDecimalField(method["min_money"], payMethodPlainMoneyRe)
	if err != nil || !value.IsPositive() {
		return decimal.Zero
	}
	return value.Round(2)
}
