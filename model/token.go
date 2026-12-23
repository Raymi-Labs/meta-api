package model

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/bytedance/gopkg/util/gopool"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const TokenSourceTypeImagePlayground = "image_playground"

type Token struct {
	QuotaFailureCount       int     `json:"-" gorm:"not null;default:0"`
	QuotaFailureVersion     int64   `json:"-" gorm:"not null;default:0"`
	Id                      int     `json:"id"`
	UserId                  int     `json:"user_id" gorm:"index"`
	Key                     string  `json:"key" gorm:"type:varchar(128);uniqueIndex"`
	Status                  int     `json:"status" gorm:"default:1"`
	Name                    string  `json:"name" gorm:"index" `
	SourceType              string  `json:"source_type" gorm:"type:varchar(32);default:'';index"`
	BillingMode             string  `json:"billing_mode" gorm:"type:varchar(32);default:''"`
	SellableTokenProductId  int     `json:"sellable_token_product_id" gorm:"type:int;default:0;index"`
	SellableTokenIssuanceId int     `json:"sellable_token_issuance_id" gorm:"type:int;default:0;index"`
	CreatedTime             int64   `json:"created_time" gorm:"bigint"`
	AccessedTime            int64   `json:"accessed_time" gorm:"bigint"`
	ExpiredTime             int64   `json:"expired_time" gorm:"bigint;default:-1"` // -1 means never expired
	RemainQuota             int     `json:"remain_quota" gorm:"default:0"`
	UnlimitedQuota          bool    `json:"unlimited_quota"`
	ModelLimitsEnabled      bool    `json:"model_limits_enabled"`
	ModelLimits             string  `json:"model_limits" gorm:"type:varchar(1024);default:''"`
	ChannelLimitsEnabled    bool    `json:"channel_limits_enabled"`
	ChannelLimits           string  `json:"channel_limits" gorm:"type:text"`
	AllowIps                *string `json:"allow_ips" gorm:"default:''"`
	UsedQuota               int     `json:"used_quota" gorm:"default:0"` // used quota
	Group                   string  `json:"group" gorm:"default:''"`
	RoutingConfig           string  `json:"routing_config" gorm:"type:text"`
	CrossGroupRetry         bool    `json:"cross_group_retry"`                        // 跨分组重试，仅auto分组有效
	AutoGroupFallback       bool    `json:"auto_group_fallback" gorm:"default:false"` // 固定首选分组不可用时按自动分组顺序回退
	MaxConcurrency          int     `json:"max_concurrency" gorm:"type:int;default:0"`
	WindowRequestLimit      int     `json:"window_request_limit" gorm:"type:int;default:0"`
	WindowSeconds           int64   `json:"window_seconds" gorm:"type:bigint;default:0"`
	PackageEnabled          bool    `json:"package_enabled" gorm:"default:false"`
	PackageLimitQuota       int     `json:"package_limit_quota" gorm:"default:0"`
	PackagePeriod           string  `json:"package_period" gorm:"type:varchar(16);default:'none'"`
	PackageCustomSeconds    int64   `json:"package_custom_seconds" gorm:"type:bigint;default:0"`
	PackageUsedQuota        int     `json:"package_used_quota" gorm:"default:0"`
	PackageNextResetTime    int64   `json:"package_next_reset_time" gorm:"bigint;default:0"`
	PackagePeriodMode       string  `json:"package_period_mode" gorm:"type:varchar(16);default:'relative'"`
	// 企业令牌的付款方归属，创建后不可更改；个人令牌两项均为 0。
	EnterpriseId int            `json:"enterprise_id" gorm:"type:int;default:0;index"`
	MembershipId int            `json:"membership_id" gorm:"type:int;default:0;index"`
	DeletedAt    gorm.DeletedAt `gorm:"index"`
}

func normalizeTokenSort(sortBy string, sortOrder string) (string, string) {
	// 令牌列表仅开放白名单排序字段，避免把任意字符串透传到 ORDER BY。
	normalizedSortBy := strings.ToLower(strings.TrimSpace(sortBy))
	switch normalizedSortBy {
	case "remain_quota":
	default:
		normalizedSortBy = "id"
	}

	normalizedSortOrder := strings.ToLower(strings.TrimSpace(sortOrder))
	switch normalizedSortOrder {
	case "asc":
	default:
		normalizedSortOrder = "desc"
	}

	return normalizedSortBy, normalizedSortOrder
}

func buildTokenOrderClause(sortBy string, sortOrder string) string {
	normalizedSortBy, normalizedSortOrder := normalizeTokenSort(sortBy, sortOrder)
	return normalizedSortBy + " " + normalizedSortOrder

}

func (token *Token) Clean() {
	token.Key = ""
}

func MaskTokenKey(key string) string {
	if key == "" {
		return ""
	}
	if len(key) <= 4 {
		return strings.Repeat("*", len(key))
	}
	if len(key) <= 8 {
		return key[:2] + "****" + key[len(key)-2:]
	}
	return key[:4] + "**********" + key[len(key)-4:]
}

func (token *Token) GetFullKey() string {
	return token.Key
}

func (token *Token) GetMaskedKey() string {
	return MaskTokenKey(token.Key)
}

func (token *Token) GetIpLimits() []string {
	// delete empty spaces
	//split with \n
	ipLimits := make([]string, 0)
	if token.AllowIps == nil {
		return ipLimits
	}
	cleanIps := strings.ReplaceAll(*token.AllowIps, " ", "")
	if cleanIps == "" {
		return ipLimits
	}
	ips := strings.Split(cleanIps, "\n")
	for _, ip := range ips {
		ip = strings.TrimSpace(ip)
		ip = strings.ReplaceAll(ip, ",", "")
		if ip != "" {
			ipLimits = append(ipLimits, ip)
		}
	}
	return ipLimits
}

func GetAllUserTokens(userId int, startIdx int, num int, group string, balanceMin *int, balanceMax *int, usedBalanceMin *int, usedBalanceMax *int, packageMode string, sortBy string, sortOrder string, payer string) ([]*Token, int64, error) {
	return SearchUserTokens(userId, "", "", startIdx, num, group, balanceMin, balanceMax, usedBalanceMin, usedBalanceMax, packageMode, sortBy, sortOrder, payer)
}

func normalizeTokenPackageMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "package":
		return "package"
	case "standard":
		return "standard"
	default:
		return ""
	}
}

// sanitizeLikePattern 校验并清洗用户输入的 LIKE 搜索模式。
// 规则：
//  1. 转义 ! 和 _（使用 ! 作为 ESCAPE 字符，兼容 MySQL/PostgreSQL/SQLite）
//  2. 连续的 % 合并为单个 %
//  3. 最多允许 2 个 %
//  4. 含 % 时（模糊搜索），去掉 % 后关键词长度必须 >= 2
//  5. 不含 % 时按精确匹配
func sanitizeLikePattern(input string) (string, error) {
	// 1. 先转义 ESCAPE 字符 ! 自身，再转义 _
	//    使用 ! 而非 \ 作为 ESCAPE 字符，避免 MySQL 中反斜杠的字符串转义问题
	input = strings.ReplaceAll(input, "!", "!!")
	input = strings.ReplaceAll(input, `_`, `!_`)

	// 2. 连续的 % 直接拒绝
	if strings.Contains(input, "%%") {
		return "", errors.New("搜索模式中不允许包含连续的 % 通配符")
	}

	// 3. 统计 % 数量，不得超过 2
	count := strings.Count(input, "%")
	if count > 2 {
		return "", errors.New("搜索模式中最多允许包含 2 个 % 通配符")
	}

	// 4. 含 % 时，去掉 % 后关键词长度必须 >= 2
	if count > 0 {
		stripped := strings.ReplaceAll(input, "%", "")
		if len(stripped) < 2 {
			return "", errors.New("使用模糊搜索时，关键词长度至少为 2 个字符")
		}
		return input, nil
	}

	// 5. 无 % 时，精确全匹配
	return input, nil
}

const searchHardLimit = 100

// 付款方筛选取值；空字符串表示不筛选。
const (
	TokenPayerPersonal   = "personal"
	TokenPayerEnterprise = "enterprise"
)

func SearchUserTokens(userId int, keyword string, token string, offset int, limit int, group string, balanceMin *int, balanceMax *int, usedBalanceMin *int, usedBalanceMax *int, packageMode string, sortBy string, sortOrder string, payer string) (tokens []*Token, total int64, err error) {
	// model 层强制截断
	if limit <= 0 || limit > searchHardLimit {
		limit = searchHardLimit
	}
	if offset < 0 {
		offset = 0
	}

	if token != "" {
		token = strings.TrimPrefix(token, "sk-")
	}

	// 超量用户（令牌数超过上限）只允许精确搜索，禁止模糊搜索
	maxTokens := operation_setting.GetMaxUserTokens()
	hasFuzzy := strings.Contains(keyword, "%") || strings.Contains(token, "%")
	if hasFuzzy {
		count, err := CountUserTokens(userId)
		if err != nil {
			common.SysLog("failed to count user tokens: " + err.Error())
			return nil, 0, errors.New("获取令牌数量失败")
		}
		if int(count) > maxTokens {
			return nil, 0, errors.New("令牌数量超过上限，仅允许精确搜索，请勿使用 % 通配符")
		}
	}

	baseQuery := DB.Model(&Token{}).Where("user_id = ?", userId)
	if group = strings.TrimSpace(group); group != "" {
		baseQuery = baseQuery.Where(commonGroupCol+" = ?", group)
	}
	switch payer {
	case TokenPayerEnterprise:
		baseQuery = baseQuery.Where("enterprise_id > 0")
	case TokenPayerPersonal:
		baseQuery = baseQuery.Where("enterprise_id = 0")
	}
	switch normalizeTokenPackageMode(packageMode) {
	case "package":
		baseQuery = baseQuery.Where("package_enabled = ?", true)
	case "standard":
		baseQuery = baseQuery.Where("package_enabled = ?", false)
	}

	// 非空才加 LIKE 条件，空则跳过（不过滤该字段）
	if keyword != "" {
		keywordPattern, err := sanitizeLikePattern(keyword)
		if err != nil {
			return nil, 0, err
		}
		baseQuery = baseQuery.Where("name LIKE ? ESCAPE '!'", keywordPattern)
	}
	if token != "" {
		tokenPattern, err := sanitizeLikePattern(token)
		if err != nil {
			return nil, 0, err
		}
		baseQuery = baseQuery.Where(commonKeyCol+" LIKE ? ESCAPE '!'", tokenPattern)
	}
	// 只有涉及额度筛选/排序且账号持有企业令牌时才查询企业预算。
	// 企业额度不复制到个人字段，避免形成第二份账源；个人账号保持原查询路径。
	totalQuota, usedQuota, remainQuota := "(remain_quota + used_quota)", "used_quota", "remain_quota"
	if payer != TokenPayerPersonal && (balanceMin != nil || balanceMax != nil || usedBalanceMin != nil || usedBalanceMax != nil || strings.EqualFold(strings.TrimSpace(sortBy), "remain_quota")) {
		var enterpriseCount int64
		if err := DB.Model(&Token{}).Where("user_id = ? AND enterprise_id > 0", userId).Limit(1).Count(&enterpriseCount).Error; err != nil {
			return nil, 0, err
		}
		if enterpriseCount > 0 {
			limitExpr := "COALESCE((SELECT limit_quota FROM enterprise_token_budgets WHERE token_id = tokens.id), 0)"
			usedExpr := "COALESCE((SELECT used_quota FROM enterprise_token_budgets WHERE token_id = tokens.id), 0)"
			totalQuota = "(CASE WHEN enterprise_id > 0 THEN CASE WHEN " + limitExpr + " > 0 THEN " + limitExpr + " ELSE " + usedExpr + " END ELSE remain_quota + used_quota END)"
			usedQuota = "(CASE WHEN enterprise_id > 0 THEN " + usedExpr + " ELSE used_quota END)"
			remainQuota = "(CASE WHEN enterprise_id > 0 THEN CASE WHEN " + limitExpr + " > " + usedExpr + " THEN " + limitExpr + " - " + usedExpr + " ELSE 0 END ELSE remain_quota END)"
		}
	}
	if balanceMin != nil {
		baseQuery = baseQuery.Where(totalQuota+" >= ?", *balanceMin)
	}
	if balanceMax != nil {
		baseQuery = baseQuery.Where(totalQuota+" <= ?", *balanceMax)
	}
	if usedBalanceMin != nil {
		baseQuery = baseQuery.Where(usedQuota+" >= ?", *usedBalanceMin)
	}
	if usedBalanceMax != nil {
		baseQuery = baseQuery.Where(usedQuota+" <= ?", *usedBalanceMax)
	}

	// 先查匹配总数（用于分页，受 maxTokens 上限保护，避免全表 COUNT）
	err = baseQuery.Limit(maxTokens).Count(&total).Error
	if err != nil {
		common.SysError("failed to count search tokens: " + err.Error())
		return nil, 0, errors.New("搜索令牌失败")
	}

	// 再分页查数据
	normalizedSort, normalizedOrder := normalizeTokenSort(sortBy, sortOrder)
	orderClause := buildTokenOrderClause(sortBy, sortOrder)
	if normalizedSort == "remain_quota" {
		orderClause = remainQuota + " " + normalizedOrder + ", id DESC"
	}
	err = baseQuery.Order(orderClause).Offset(offset).Limit(limit).Find(&tokens).Error
	if err != nil {
		common.SysError("failed to search tokens: " + err.Error())
		return nil, 0, errors.New("搜索令牌失败")
	}
	if err = NormalizeTokenPackageStatesForRead(tokens); err != nil {
		return nil, 0, err
	}
	return tokens, total, nil
}

func ValidateUserToken(key string) (token *Token, err error) {
	if key == "" {
		return nil, errors.New("未提供令牌")
	}
	token, cached, err := getTokenByKey(key, false)
	if err == nil && cached {
		// Cached snapshots may be written asynchronously after a disable or re-enable.
		var state Token
		err = DB.Select("status", "quota_failure_count", "quota_failure_version").First(&state, token.Id).Error
		if err == nil {
			token.Status, token.QuotaFailureCount, token.QuotaFailureVersion = state.Status, state.QuotaFailureCount, state.QuotaFailureVersion
		}
	}
	if err == nil {
		if token.Status == common.TokenStatusDisabled && token.QuotaFailureCount >= TokenQuotaFailureThreshold {
			return token, errors.New("该令牌因连续三次额度不足已自动禁用，请补充额度后在令牌管理中手动启用")
		}
		if token.Status == common.TokenStatusExhausted {
			keyPrefix := key[:3]
			keySuffix := key[len(key)-3:]
			return token, &types.QuotaRejection{Source: "token", ResourceID: token.Id, Available: int64(token.RemainQuota), Known: true, Message: "该令牌额度已用尽 TokenStatusExhausted[sk-" + keyPrefix + "***" + keySuffix + "]"}
		} else if token.Status == common.TokenStatusExpired {
			return token, errors.New("该令牌已过期")
		}
		if token.Status != common.TokenStatusEnabled {
			return token, errors.New("该令牌状态不可用")
		}
		if token.ExpiredTime != -1 && token.ExpiredTime < common.GetTimestamp() {
			if !common.RedisEnabled {
				token.Status = common.TokenStatusExpired
				err := token.SelectUpdate()
				if err != nil {
					common.SysLog("failed to update token status" + err.Error())
				}
			}
			return token, errors.New("该令牌已过期")
		}
		token, err = validateTokenPackageAccess(token)
		if err != nil {
			return token, err
		}
		if !token.UnlimitedQuota && token.RemainQuota <= 0 {
			if !common.RedisEnabled {
				// in this case, we can make sure the token is exhausted
				token.Status = common.TokenStatusExhausted
				err := token.SelectUpdate()
				if err != nil {
					common.SysLog("failed to update token status" + err.Error())
				}
			}
			keyPrefix := key[:3]
			keySuffix := key[len(key)-3:]
			return token, &types.QuotaRejection{Source: "token", ResourceID: token.Id, Available: int64(token.RemainQuota), Known: true, Message: fmt.Sprintf("[sk-%s***%s] 该令牌额度已用尽 !token.UnlimitedQuota && token.RemainQuota = %d", keyPrefix, keySuffix, token.RemainQuota)}
		}
		return token, nil
	}
	common.SysLog("ValidateUserToken: failed to get token: " + err.Error())
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errors.New("无效的令牌")
	} else {
		return nil, errors.New("无效的令牌，数据库查询出错，请联系管理员")
	}
}

func validateTokenPackageAccess(token *Token) (*Token, error) {
	if token == nil || !token.PackageEnabled || token.PackageLimitQuota <= 0 {
		return token, nil
	}

	updated := *token
	err := DB.Transaction(func(tx *gorm.DB) error {
		query := tx.Where("id = ?", token.Id)
		if !common.UsingSQLite {
			query = query.Set("gorm:query_option", "FOR UPDATE")
		}
		if err := query.First(&updated).Error; err != nil {
			return err
		}

		changed, err := MaybeResetTokenPackageState(&updated, GetDBTimestampTx(tx))
		if err != nil {
			return err
		}
		if changed {
			if err := applyTokenPackageStateUpdates(tx, &updated); err != nil {
				return err
			}
		}
		if updated.PackageUsedQuota >= updated.PackageLimitQuota {
			return &types.QuotaRejection{Source: "token_package", ResourceID: updated.Id, Available: int64(updated.PackageLimitQuota - updated.PackageUsedQuota), Known: true, Message: "该令牌套餐周期额度已用尽，请等待下个周期重置后再试"}
		}
		return nil
	})
	if err != nil {
		return &updated, err
	}
	if common.RedisEnabled {
		gopool.Go(func() {
			if err := cacheSetToken(updated); err != nil {
				common.SysLog("failed to update token cache: " + err.Error())
			}
		})
	}
	return &updated, nil
}

func GetTokenByIds(id int, userId int) (*Token, error) {
	if id == 0 || userId == 0 {
		return nil, errors.New("id 或 userId 为空！")
	}
	token := Token{Id: id, UserId: userId}
	var err error = nil
	err = DB.First(&token, "id = ? and user_id = ?", id, userId).Error
	if err != nil {
		return &token, err
	}
	return NormalizeTokenPackageStateForRead(&token)
}

func GetTokenById(id int) (*Token, error) {
	if id == 0 {
		return nil, errors.New("id 为空！")
	}
	token := Token{Id: id}
	var err error = nil
	err = DB.First(&token, "id = ?", id).Error
	if err != nil {
		return &token, err
	}
	normalized, err := NormalizeTokenPackageStateForRead(&token)
	if err != nil {
		return nil, err
	}
	if shouldUpdateRedis(true, err) {
		gopool.Go(func() {
			if err := cacheSetToken(*normalized); err != nil {
				common.SysLog("failed to update user status cache: " + err.Error())
			}
		})
	}
	return normalized, nil
}

func GetTokenByKey(key string, fromDB bool) (*Token, error) {
	token, _, err := getTokenByKey(key, fromDB)
	return token, err
}

// A miss (including a Redis error) already reads the current status and
// quota failure generation from the primary along with the rest of the token.
func getTokenByKey(key string, fromDB bool) (token *Token, cached bool, err error) {
	if !fromDB && common.RedisEnabled {
		if token, err := cacheGetTokenByKey(key); err == nil {
			return token, true, nil
		}
	}

	err = DB.Where(commonKeyCol+" = ?", key).First(&token).Error
	if shouldUpdateRedis(true, err) && token != nil {
		snapshot := *token
		gopool.Go(func() {
			if err := cacheSetToken(snapshot); err != nil {
				common.SysLog("failed to update user status cache: " + err.Error())
			}
		})
	}
	return token, false, err
}

func GetReusableImagePlaygroundToken(userId int, minExpiredTime int64) (*Token, error) {
	return GetReusableImagePlaygroundTokenForPayer(userId, minExpiredTime, 0, 0)
}

// GetReusableImagePlaygroundTokenForPayer keeps personal, enterprise and former
// membership sessions separate. The caller resolves payer IDs from the account.
func GetReusableImagePlaygroundTokenForPayer(userId int, minExpiredTime int64, enterpriseID, membershipID int) (*Token, error) {
	if userId <= 0 || enterpriseID < 0 || membershipID < 0 || (enterpriseID == 0) != (membershipID == 0) {
		return nil, ErrEnterpriseInvalidInput
	}
	token := &Token{}
	err := DB.Where(
		"user_id = ? AND source_type = ? AND status = ? AND expired_time > ? AND enterprise_id = ? AND membership_id = ?",
		userId, TokenSourceTypeImagePlayground, common.TokenStatusEnabled, minExpiredTime, enterpriseID, membershipID,
	).Order("expired_time desc").First(token).Error
	return token, err
}

func DeleteExpiredImagePlaygroundTokens(userId int, now int64) error {
	return DB.Where(
		"user_id = ? AND source_type = ? AND expired_time > ? AND expired_time < ?",
		userId,
		TokenSourceTypeImagePlayground,
		0,
		now,
	).Delete(&Token{}).Error
}

func (token *Token) Insert() error {
	var err error
	err = DB.Create(token).Error
	return err
}

// Update Make sure your token's fields is completed, because this will update non-zero values
func (token *Token) Update() (err error) {
	defer func() {
		if shouldUpdateRedis(true, err) {
			gopool.Go(func() {
				err := cacheSetToken(*token)
				if err != nil {
					common.SysLog("failed to update token cache: " + err.Error())
				}
			})
		}
	}()
	err = DB.Transaction(func(tx *gorm.DB) error {
		if token.EnterpriseId > 0 {
			member, err := lockEnterpriseMemberTx(tx, token.MembershipId)
			if err != nil {
				return err
			}
			if member.EnterpriseId != token.EnterpriseId || member.UserId != token.UserId {
				return ErrEnterpriseSubject
			}
		}
		if err := tx.Model(token).Select("name", "status", "source_type", "billing_mode",
			"sellable_token_product_id", "sellable_token_issuance_id", "expired_time", "remain_quota",
			"unlimited_quota", "model_limits_enabled", "model_limits", "channel_limits_enabled", "channel_limits", "allow_ips", "group",
			"cross_group_retry", "auto_group_fallback", "routing_config", "max_concurrency", "window_request_limit", "window_seconds",
			"package_enabled", "package_limit_quota", "package_period", "package_custom_seconds",
			"package_used_quota", "package_next_reset_time", "package_period_mode").Updates(token).Error; err != nil {
			return err
		}
		return tx.Model(token).UpdateColumns(map[string]interface{}{
			"quota_failure_count": 0, "quota_failure_version": gorm.Expr("quota_failure_version + 1"),
		}).Error
	})
	return err
}

func (token *Token) SelectUpdate() (err error) {
	defer func() {
		if shouldUpdateRedis(true, err) {
			gopool.Go(func() {
				err := cacheSetToken(*token)
				if err != nil {
					common.SysLog("failed to update token cache: " + err.Error())
				}
			})
		}
	}()
	// This can update zero values
	return DB.Model(token).Where("status = ?", common.TokenStatusEnabled).Select("accessed_time", "status").Updates(token).Error
}

func (token *Token) Delete() (err error) {
	defer func() {
		if shouldUpdateRedis(true, err) {
			gopool.Go(func() {
				err := cacheDeleteToken(token.Key)
				if err != nil {
					common.SysLog("failed to delete token cache: " + err.Error())
				}
			})
		}
	}()
	err = DB.Delete(token).Error
	return err
}

func (token *Token) IsModelLimitsEnabled() bool {
	return token.ModelLimitsEnabled
}

func (token *Token) GetModelLimits() []string {
	if token.ModelLimits == "" {
		return []string{}
	}
	return strings.Split(token.ModelLimits, ",")
}

func (token *Token) GetModelLimitsMap() map[string]bool {
	limits := token.GetModelLimits()
	limitsMap := make(map[string]bool)
	for _, limit := range limits {
		limitsMap[limit] = true
	}
	return limitsMap
}

func (token *Token) GetChannelLimitIDs() []int {
	if token == nil || strings.TrimSpace(token.ChannelLimits) == "" {
		return []int{}
	}
	parts := strings.Split(token.ChannelLimits, ",")
	ids := make([]int, 0, len(parts))
	seen := make(map[int]struct{}, len(parts))
	for _, part := range parts {
		id, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	sort.Ints(ids)
	return ids
}

func (token *Token) GetChannelLimitsMap() map[int]bool {
	limitsMap := make(map[int]bool)
	for _, id := range token.GetChannelLimitIDs() {
		limitsMap[id] = true
	}
	return limitsMap
}

func DisableModelLimits(tokenId int) error {
	token, err := GetTokenById(tokenId)
	if err != nil {
		return err
	}
	token.ModelLimitsEnabled = false
	token.ModelLimits = ""
	return token.Update()
}

func DeleteTokenById(id int, userId int) (err error) {
	// Why we need userId here? In case user want to delete other's token.
	if id == 0 || userId == 0 {
		return errors.New("id 或 userId 为空！")
	}
	token := Token{Id: id, UserId: userId}
	err = DB.Where(token).First(&token).Error
	if err != nil {
		return err
	}
	return token.Delete()
}

func IncreaseTokenQuota(tokenId int, key string, quota int) (err error) {
	if quota < 0 {
		return errors.New("quota 不能为负数！")
	}
	token, err := getTokenForQuotaAdjust(tokenId, key)
	if err != nil {
		return err
	}
	return increaseTokenQuotaWithResolvedToken(token, quota)
}

func IncreaseTokenQuotaByID(tokenId int, quota int) (err error) {
	if quota < 0 {
		return errors.New("quota 不能为负数！")
	}
	token, err := getTokenForQuotaAdjustByID(tokenId)
	if err != nil {
		return err
	}
	return increaseTokenQuotaWithResolvedToken(token, quota)
}

func increaseTokenQuotaWithResolvedToken(token *Token, quota int) error {
	if token.PackageEnabled {
		return increaseTokenQuotaWithPackage(token, quota)
	}
	// Mirror the usage-only debit: an unlimited token did not spend remain_quota.
	if token.UnlimitedQuota {
		return updateTokenUsageOnly(token.Id, -quota)
	}
	if common.RedisEnabled {
		gopool.Go(func() {
			err := cacheIncrTokenQuota(token.Key, int64(quota))
			if err != nil {
				common.SysLog("failed to increase token quota: " + err.Error())
			}
		})
	}
	if common.BatchUpdateEnabled {
		addNewRecord(BatchUpdateTypeTokenQuota, token.Id, quota)
		return nil
	}
	return increaseTokenQuota(token.Id, quota)
}

func increaseTokenQuota(id int, quota int) (err error) {
	err = DB.Model(&Token{}).Where("id = ?", id).Updates(
		map[string]interface{}{
			"remain_quota":  gorm.Expr("remain_quota + ?", quota),
			"used_quota":    gorm.Expr("used_quota - ?", quota),
			"accessed_time": common.GetTimestamp(),
		},
	).Error
	return err
}

func DecreaseTokenQuota(id int, key string, quota int) (err error) {
	if quota < 0 {
		return errors.New("quota 不能为负数！")
	}
	token, err := getTokenForQuotaAdjust(id, key)
	if err != nil {
		return err
	}
	return decreaseTokenQuotaWithResolvedToken(token, quota)
}

func DecreaseTokenQuotaByID(tokenId int, quota int) (err error) {
	if quota < 0 {
		return errors.New("quota 不能为负数！")
	}
	token, err := getTokenForQuotaAdjustByID(tokenId)
	if err != nil {
		return err
	}
	return decreaseTokenQuotaWithResolvedToken(token, quota)
}

func decreaseTokenQuotaWithResolvedToken(token *Token, quota int) error {
	if token.PackageEnabled {
		return decreaseTokenQuotaWithPackage(token, quota)
	}
	if token.UnlimitedQuota {
		return updateTokenUsageOnly(token.Id, quota)
	}
	if common.RedisEnabled {
		gopool.Go(func() {
			err := cacheDecrTokenQuota(token.Key, int64(quota))
			if err != nil {
				common.SysLog("failed to decrease token quota: " + err.Error())
			}
		})
	}
	if common.BatchUpdateEnabled {
		addNewRecord(BatchUpdateTypeTokenQuota, token.Id, -quota)
		return nil
	}
	return decreaseTokenQuota(token.Id, quota)
}

func updateTokenUsageOnly(id int, quota int) error {
	return DB.Model(&Token{}).Where("id = ?", id).Updates(map[string]interface{}{
		"used_quota":    gorm.Expr("used_quota + ?", quota),
		"accessed_time": common.GetTimestamp(),
	}).Error
}

func decreaseTokenQuota(id int, quota int) error {
	result := DB.Model(&Token{}).
		Where("id = ? AND remain_quota >= ?", id, quota).
		Updates(map[string]interface{}{
			"remain_quota":  gorm.Expr("remain_quota - ?", quota),
			"used_quota":    gorm.Expr("used_quota + ?", quota),
			"accessed_time": common.GetTimestamp(),
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		var current Token
		if err := DB.Select("id", "remain_quota").First(&current, id).Error; err != nil {
			return err
		}
		if current.RemainQuota < quota {
			return &types.QuotaRejection{Source: "token", ResourceID: id, Available: int64(current.RemainQuota), Required: int64(quota), Known: true, Message: "token quota insufficient or token not found"}
		}
		return errors.New("token quota insufficient or token not found")
	}
	return nil
}

func getTokenForQuotaAdjust(tokenId int, key string) (*Token, error) {
	if tokenId <= 0 {
		return nil, errors.New("tokenId 不能小于等于 0")
	}
	token, err := getTokenForQuotaAdjustByID(tokenId)
	if err != nil {
		return nil, err
	}
	cleanKey := strings.TrimSpace(strings.TrimPrefix(key, "sk-"))
	if cleanKey != "" && token.Key != cleanKey {
		return nil, errors.New("token key 与 tokenId 不匹配")
	}
	return token, nil
}

func getTokenForQuotaAdjustByID(tokenId int) (*Token, error) {
	if tokenId <= 0 {
		return nil, errors.New("tokenId 不能小于等于 0")
	}
	// 扣费路径必须以数据库真实状态为准，避免缓存延迟导致套餐令牌误走普通扣费分支。
	token, err := GetTokenById(tokenId)
	if err != nil {
		return nil, err
	}
	return token, nil
}

func increaseTokenQuotaWithPackage(token *Token, quota int) error {
	if token == nil || token.Id <= 0 {
		return errors.New("token 不存在")
	}
	if quota <= 0 {
		return nil
	}
	var updated Token
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&updated, token.Id).Error; err != nil {
			return err
		}
		return refundTokenPackageTx(tx, &updated, quota)
	})
	if err != nil {
		return err
	}
	if common.RedisEnabled {
		gopool.Go(func() {
			if err := cacheSetToken(updated); err != nil {
				common.SysLog("failed to update token cache: " + err.Error())
			}
		})
	}
	return nil
}

func refundTokenPackageTx(tx *gorm.DB, updated *Token, quota int) error {
	now := common.GetTimestamp()
	changed, err := MaybeResetTokenPackageState(updated, GetDBTimestampTx(tx))
	if err != nil {
		return err
	}

	updates := map[string]interface{}{
		"used_quota":    gorm.Expr("used_quota - ?", quota),
		"accessed_time": now,
	}
	if !updated.UnlimitedQuota {
		updates["remain_quota"] = gorm.Expr("remain_quota + ?", quota)
	}
	if changed {
		updates["package_next_reset_time"] = updated.PackageNextResetTime
		updates["package_used_quota"] = updated.PackageUsedQuota
	}
	nextUsed := updated.PackageUsedQuota - quota
	if nextUsed < 0 {
		nextUsed = 0
	}
	updates["package_used_quota"] = nextUsed
	updated.PackageUsedQuota = nextUsed

	if err := tx.Model(&Token{}).Where("id = ?", updated.Id).Updates(updates).Error; err != nil {
		return err
	}
	if !updated.UnlimitedQuota {
		updated.RemainQuota += quota
	}
	updated.UsedQuota -= quota
	updated.AccessedTime = now
	return nil
}

func decreaseTokenQuotaWithPackage(token *Token, quota int) error {
	if token == nil || token.Id <= 0 {
		return errors.New("token 不存在")
	}
	if quota <= 0 {
		return nil
	}
	now := common.GetTimestamp()
	var updated Token
	err := DB.Transaction(func(tx *gorm.DB) error {
		query := tx.Where("id = ?", token.Id)
		if !common.UsingSQLite {
			query = query.Set("gorm:query_option", "FOR UPDATE")
		}
		if err := query.First(&updated).Error; err != nil {
			return err
		}
		changed, err := MaybeResetTokenPackageState(&updated, GetDBTimestampTx(tx))
		if err != nil {
			return err
		}

		if !updated.UnlimitedQuota && updated.RemainQuota < quota {
			return &types.QuotaRejection{Source: "token", ResourceID: updated.Id, Available: int64(updated.RemainQuota), Required: int64(quota), Known: true, Message: fmt.Sprintf("token quota is not enough, token remain quota: %d, need quota: %d", updated.RemainQuota, quota)}
		}
		if updated.PackageLimitQuota > 0 && updated.PackageUsedQuota+quota > updated.PackageLimitQuota {
			return &types.QuotaRejection{Source: "token_package", ResourceID: updated.Id, Available: int64(updated.PackageLimitQuota - updated.PackageUsedQuota), Required: int64(quota), Known: true, Message: fmt.Sprintf("令牌套餐周期额度不足，当前周期已用 %d，需要 %d，上限 %d", updated.PackageUsedQuota, quota, updated.PackageLimitQuota)}
		}

		updates := map[string]interface{}{
			"used_quota":    gorm.Expr("used_quota + ?", quota),
			"accessed_time": now,
		}
		if !updated.UnlimitedQuota {
			updates["remain_quota"] = gorm.Expr("remain_quota - ?", quota)
		}
		if changed {
			updates["package_next_reset_time"] = updated.PackageNextResetTime
		}
		nextUsed := updated.PackageUsedQuota + quota
		updates["package_used_quota"] = nextUsed
		updated.PackageUsedQuota = nextUsed

		if err := tx.Model(&Token{}).Where("id = ?", token.Id).Updates(updates).Error; err != nil {
			return err
		}
		if !updated.UnlimitedQuota {
			updated.RemainQuota -= quota
		}
		updated.UsedQuota += quota
		updated.AccessedTime = now
		return nil
	})
	if err != nil {
		return err
	}
	if common.RedisEnabled {
		gopool.Go(func() {
			if err := cacheSetToken(updated); err != nil {
				common.SysLog("failed to update token cache: " + err.Error())
			}
		})
	}
	return nil
}

// CountUserTokens returns total number of tokens for the given user, used for pagination
func CountUserTokens(userId int) (int64, error) {
	var total int64
	err := DB.Model(&Token{}).Where("user_id = ?", userId).Count(&total).Error
	return total, err
}

// BatchDeleteTokens 删除指定用户的一组令牌，返回成功删除数量
func BatchDeleteTokens(ids []int, userId int) (int, error) {
	if len(ids) == 0 {
		return 0, errors.New("ids 不能为空！")
	}

	tx := DB.Begin()

	var tokens []Token
	if err := tx.Where("user_id = ? AND id IN (?)", userId, ids).Find(&tokens).Error; err != nil {
		tx.Rollback()
		return 0, err
	}

	if err := tx.Where("user_id = ? AND id IN (?)", userId, ids).Delete(&Token{}).Error; err != nil {
		tx.Rollback()
		return 0, err
	}

	if err := tx.Commit().Error; err != nil {
		return 0, err
	}

	if common.RedisEnabled {
		gopool.Go(func() {
			for _, t := range tokens {
				_ = cacheDeleteToken(t.Key)
			}
		})
	}

	return len(tokens), nil
}

// AllowsGroupFallback excludes sold tokens whose routing is part of their package.
func (token *Token) AllowsGroupFallback() bool {
	return token.AutoGroupFallback && token.SourceType != TokenSourceTypeSellableToken
}
