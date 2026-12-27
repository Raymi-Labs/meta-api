package controller

import (
	"math"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

// Display-only snapshot. Never persist these fields or use them for billing.
type tokenListItem struct {
	*model.Token
	GroupRatio       *float64 `json:"group_ratio"`
	GroupRatioStatus string   `json:"group_ratio_status"`
	// Payer 标明这把令牌由谁付款：personal（个人钱包）或 enterprise（企业额度）。
	Payer                string `json:"payer"`
	EnterpriseName       string `json:"enterprise_name,omitempty"`
	EnterpriseLimitQuota int64  `json:"enterprise_limit_quota"`
	EnterpriseUsedQuota  int64  `json:"enterprise_used_quota"`
}

func buildTokenListItems(userID int, tokens []*model.Token) []tokenListItem {
	items := make([]tokenListItem, 0, len(tokens))
	if len(tokens) == 0 {
		return items
	}

	// Resolve once per page, not once per token. Failure must not hide the list
	// or manufacture a default ratio for an unknown user's special pricing.
	personalGroup, personalErr := model.GetUserGroup(userID, false)
	var limitIDs []int
	enterprises := map[int]*model.Enterprise{}
	enterpriseTokenIDs := make([]int, 0)
	for _, token := range tokens {
		limitIDs = append(limitIDs, token.GetChannelLimitIDs()...)
		if token == nil || token.EnterpriseId <= 0 || token.UserId != userID {
			continue
		}
		enterpriseTokenIDs = append(enterpriseTokenIDs, token.Id)
		if _, seen := enterprises[token.EnterpriseId]; !seen {
			// 读取失败时保留 nil：该令牌显示为倍率不可用，绝不回退成个人用户组的倍率。
			ent, _ := model.GetEnterpriseByID(token.EnterpriseId)
			enterprises[token.EnterpriseId] = ent
		}
	}
	budgets, _ := model.GetEnterpriseTokenBudgets(enterpriseTokenIDs)
	// Mask stale IDs on response copies only. Keep the enabled flag so an
	// empty effective whitelist is distinguishable from an unrestricted token.
	var visible map[int]bool
	if len(limitIDs) > 0 {
		ownOnly, err := model.TokenChannelOwnOnly(userID)
		if err != nil {
			visible = map[int]bool{}
		} else if ownOnly {
			visible, err = model.OwnedChannelIDs(limitIDs, userID)
			if err != nil {
				visible = map[int]bool{}
			}
		}
	}

	for _, token := range tokens {
		item := tokenListItem{
			Token:            buildMaskedTokenResponse(token),
			GroupRatioStatus: "unavailable",
			Payer:            tokenPayer(token),
		}
		if visible != nil && item.Token != nil {
			var ids []int
			for _, id := range token.GetChannelLimitIDs() {
				if visible[id] {
					ids = append(ids, id)
				}
			}
			item.ChannelLimits = serializeChannelLimitIDs(ids)
		}
		billingGroup, err := personalGroup, personalErr
		if token != nil && token.EnterpriseId > 0 {
			billingGroup, err = "", nil
			if ent := enterprises[token.EnterpriseId]; ent != nil {
				billingGroup = ent.BillingGroup
				item.EnterpriseName = ent.Name
			}
			budget := budgets[token.Id]
			item.EnterpriseLimitQuota, item.EnterpriseUsedQuota = budget.LimitQuota, budget.UsedQuota
		}
		var enterpriseRatio *float64
		if token != nil && token.EnterpriseId > 0 {
			if ratio, valid := ratio_setting.GetValidGroupRatio(billingGroup); valid {
				enterpriseRatio = &ratio
			}
			if enterpriseRatio == nil {
				items = append(items, item)
				continue
			}
		}
		if token != nil && err == nil && personalErr == nil && billingGroup != "" && token.UserId == userID {
			group := service.ResolveTokenGroup(personalGroup, token.Group)
			if token.RoutingConfig != "" {
				groups, scopeErr := service.TokenConfiguredGroups(personalGroup, token, "")
				if scopeErr == nil && len(groups) > 0 {
					item.GroupRatioStatus = "auto"
					if enterpriseRatio != nil {
						item.GroupRatio, item.GroupRatioStatus = enterpriseRatio, "fixed"
					}
				}
				items = append(items, item)
				continue
			}
			if _, allowed := service.GetUserUsableGroups(personalGroup)[group]; allowed {
				if group == "auto" {
					item.GroupRatioStatus = "auto"
					if enterpriseRatio != nil {
						item.GroupRatio, item.GroupRatioStatus = enterpriseRatio, "fixed"
					}
				} else if ratio_setting.ContainsGroupRatio(group) {
					ratio := service.GetUserGroupRatio(billingGroup, group)
					if enterpriseRatio != nil {
						ratio = *enterpriseRatio
					}
					if ratio >= 0 && !math.IsNaN(ratio) && !math.IsInf(ratio, 0) {
						item.GroupRatio = &ratio
						item.GroupRatioStatus = "fixed"
					}
				}
			}
		}
		items = append(items, item)
	}
	return items
}
