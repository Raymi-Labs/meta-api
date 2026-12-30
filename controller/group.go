package controller

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
)

func sortedGroupNames(groupRatios map[string]float64) []string {
	groupNames := make([]string, 0, len(groupRatios))
	for groupName := range groupRatios {
		groupNames = append(groupNames, groupName)
	}
	sort.Strings(groupNames)
	return groupNames
}

func GetGroups(c *gin.Context) {
	groupRatios := ratio_setting.GetGroupRatioCopy()
	groupNames := sortedGroupNames(groupRatios)
	if c.Query("with_models") == "true" {
		getChannelModelGroups(c, groupNames)
		return
	}
	// Existing consumers keep the name-only response; enterprise editing asks
	// for the same groups together with their base multiplier.
	if c.Query("with_ratio") == "true" {
		type groupOption struct {
			Name  string  `json:"name"`
			Ratio float64 `json:"ratio"`
		}
		options := make([]groupOption, 0, len(groupNames))
		for _, name := range groupNames {
			ratio := groupRatios[name]
			if name == "" || name == "auto" || ratio < 0 || math.IsNaN(ratio) || math.IsInf(ratio, 0) {
				continue
			}
			options = append(options, groupOption{Name: name, Ratio: ratio})
		}
		common.ApiSuccess(c, options)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    groupNames,
	})
}

type channelGroupModel struct {
	Name   string   `json:"name"`
	Vendor string   `json:"vendor"`
	Groups []string `json:"groups"`
}

// Keep the configuration choices (including empty groups) separate from
// the enabled model/group associations the current operator may inspect.
func getChannelModelGroups(c *gin.Context, groups []string) {
	c.Header("Cache-Control", "private, no-store")
	all := canReadAllChannels(c)
	if !all && !contextHasAdminPermission(c, constant.PermChannelReadOwn) {
		rejectChannelScopeForbidden(c, "无权查看渠道分组")
		return
	}
	role, userGroup := catalogViewer(c)
	if role == common.RoleGuestUser {
		rejectChannelScopeForbidden(c, "无权查看渠道分组")
		return
	}
	usable := service.GetUserUsableGroups(userGroup)
	catalog, enabled, err := model.ChannelGroupCatalog()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	var own map[model.ChannelModelGroup]bool
	if !all {
		own, err = model.EnabledChannelModelGroupsForOwner(c.GetInt("id"))
		if err != nil {
			common.ApiError(c, err)
			return
		}
	}
	// A hidden model still occupies its group. Never reveal whether an
	// internal group outside the caller's scope is occupied or empty.
	occupied := make(map[string]bool)
	for _, bindings := range enabled {
		for _, group := range bindings {
			occupied[group] = true
		}
	}
	empty := make([]string, 0)
	for _, group := range groups {
		if group != "" && group != "auto" && !occupied[group] && (all || pricingGroupVisible(usable, group)) {
			empty = append(empty, group)
		}
	}
	pricing := model.FilterPricingByVisibility(catalog.Models, role)
	_, vendors := model.PublicPricingMetadata(nil, catalog.Vendors)
	names := make(map[int]string, len(vendors))
	for _, v := range vendors {
		names[v.ID] = v.Name
	}
	items := make([]channelGroupModel, 0, len(pricing))
	for _, p := range pricing {
		item := channelGroupModel{Name: p.ModelName, Vendor: names[p.VendorID]}
		for _, group := range enabled[p.ModelName] {
			if _, known := slices.BinarySearch(groups, group); !known {
				continue
			}
			if all || pricingGroupVisible(usable, group) || own[model.ChannelModelGroup{Model: p.ModelName, Group: group}] {
				item.Groups = append(item.Groups, group)
			}
		}
		if len(item.Groups) > 0 {
			sort.Strings(item.Groups)
			items = append(items, item)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	common.ApiSuccess(c, gin.H{"groups": groups, "models": items, "empty_groups": empty})
}

func GetUserGroups(c *gin.Context) {
	usableGroups := make(map[string]map[string]interface{})
	userId := c.GetInt("id")
	payer, err := parseTokenPayer(c.Query("payer"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	token := &model.Token{UserId: userId}
	userGroup := ""
	billingGroup := ""
	if userId > 0 {
		if payer == model.TokenPayerEnterprise {
			if err := enterprisePayerDraft(userId, token); err != nil {
				enterpriseApiError(c, err)
				return
			}
		}
		userGroup, err = tokenBaseGroup(userId, token)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		billingGroup, err = tokenBillingGroup(userId, token)
		if err != nil {
			common.ApiError(c, err)
			return
		}
	} else if payer == model.TokenPayerEnterprise {
		enterpriseApiError(c, model.ErrEnterpriseNotFound)
		return
	}
	var enterpriseRatio *float64
	if token.EnterpriseId > 0 {
		ratio, valid := ratio_setting.GetValidGroupRatio(billingGroup)
		if !valid {
			enterpriseApiError(c, model.ErrEnterpriseBillingGroup)
			return
		}
		enterpriseRatio = &ratio
	}
	userUsableGroups := service.GetUserUsableGroups(userGroup)
	for groupName, _ := range ratio_setting.GetGroupRatioCopy() {
		// UserUsableGroups contains the groups that the user can use
		if desc, ok := userUsableGroups[groupName]; ok {
			ratio := service.GetUserGroupRatio(billingGroup, groupName)
			if enterpriseRatio != nil {
				ratio = *enterpriseRatio
			}
			usableGroups[groupName] = map[string]interface{}{
				"ratio": ratio,
				"desc":  desc,
			}
		}
	}
	if _, ok := userUsableGroups["auto"]; ok {
		var ratio any = "自动"
		if enterpriseRatio != nil {
			ratio = *enterpriseRatio
		}
		usableGroups["auto"] = map[string]interface{}{
			"ratio": ratio,
			"desc":  setting.GetUsableGroupDescription("auto"),
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    usableGroups,
	})
}

// validateUserGroupAssignment allows keeping a user's current (possibly
// unregistered, legacy) group; any new value must be a registered user group.
func validateUserGroupAssignment(current, next string) error {
	if next == "" {
		return errors.New("请选择用户分组")
	}
	if next == current || setting.IsRegisteredUserGroup(next) {
		return nil
	}
	return fmt.Errorf("用户分组「%s」尚未登记，请先在「分组相关设置 → 用户分组」中添加", next)
}

// validatePlanUpgradeGroup accepts no upgrade, the plan's current value, or a
// registered user group: upgrading changes the buyer's user group.
func validatePlanUpgradeGroup(current, next string) error {
	if next == "" || next == current || setting.IsRegisteredUserGroup(next) {
		return nil
	}
	return fmt.Errorf("升级分组必须是已登记的用户分组，「%s」尚未登记", next)
}

type userGroupOverviewItem struct {
	Name string `json:"name"`
	Desc string `json:"desc"`
	// Registered is false for names still in use (users, plans or special
	// rules) but missing from the UserGroups list.
	Registered bool `json:"registered"`
	// ChannelGroup marks a name that is also a channel group; such a name
	// cannot be registered and its users should be moved to another group.
	ChannelGroup bool  `json:"channel_group"`
	UserCount    int64 `json:"user_count"`
	PlanCount    int64 `json:"plan_count"`
	RuleCount    int   `json:"rule_count"`
}

// GetUserGroupOverview lists registered user groups plus every user group
// name still referenced by users, subscription plans or special rules.
func GetUserGroupOverview(c *gin.Context) {
	userCounts, err := model.CountUsersByGroup()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	planCounts, err := model.CountSubscriptionPlansByUpgradeGroup()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	registered := setting.GetUserGroupsCopy()
	channelGroups := ratio_setting.GetGroupRatioCopy()
	ruleCounts := make(map[string]int)
	for name := range ratio_setting.GetGroupRatioSetting().GroupGroupRatio.ReadAll() {
		ruleCounts[name]++
	}
	for name := range ratio_setting.GetGroupRatioSetting().GroupSpecialUsableGroup.ReadAll() {
		ruleCounts[name]++
	}

	names := make(map[string]bool)
	for name := range registered {
		names[name] = true
	}
	for name := range userCounts {
		names[name] = true
	}
	for name := range planCounts {
		names[name] = true
	}
	for name := range ruleCounts {
		names[name] = true
	}

	items := make([]userGroupOverviewItem, 0, len(names))
	for name := range names {
		desc, ok := registered[name]
		_, isChannelGroup := channelGroups[name]
		items = append(items, userGroupOverviewItem{
			Name:         name,
			Desc:         desc,
			Registered:   ok,
			ChannelGroup: isChannelGroup && name != setting.DefaultUserGroup,
			UserCount:    userCounts[name],
			PlanCount:    planCounts[name],
			RuleCount:    ruleCounts[name],
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Registered != items[j].Registered {
			return items[i].Registered
		}
		if items[i].UserCount != items[j].UserCount {
			return items[i].UserCount > items[j].UserCount
		}
		return items[i].Name < items[j].Name
	})
	common.ApiSuccess(c, items)
}

type staleTokenGroupItem struct {
	Name       string `json:"name"`
	TokenCount int64  `json:"token_count"`
}

// GetStaleTokenGroups lists channel groups that enabled tokens still use but
// that no longer exist in GroupRatio; requests from those tokens are rejected.
func GetStaleTokenGroups(c *gin.Context) {
	counts, err := model.CountEnabledTokensByGroup()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	channelGroups := ratio_setting.GetGroupRatioCopy()
	items := make([]staleTokenGroupItem, 0)
	for name, count := range counts {
		if _, ok := channelGroups[name]; ok {
			continue
		}
		items = append(items, staleTokenGroupItem{Name: name, TokenCount: count})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].TokenCount != items[j].TokenCount {
			return items[i].TokenCount > items[j].TokenCount
		}
		return items[i].Name < items[j].Name
	})
	common.ApiSuccess(c, items)
}

type reassignUserGroupRequest struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// ReassignUnregisteredUserGroup moves all users of an unregistered user group
// to a registered one. Registered groups are changed per user instead.
func ReassignUnregisteredUserGroup(c *gin.Context) {
	var req reassignUserGroupRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	from := strings.TrimSpace(req.From)
	to := strings.TrimSpace(req.To)
	if from == "" || to == "" || from == to {
		common.ApiErrorMsg(c, "请选择要调整的用户分组和目标用户分组")
		return
	}
	if setting.IsRegisteredUserGroup(from) {
		common.ApiErrorMsg(c, fmt.Sprintf("「%s」是已登记的用户分组，请在用户管理中逐个调整", from))
		return
	}
	if !setting.IsRegisteredUserGroup(to) {
		common.ApiErrorMsg(c, fmt.Sprintf("目标用户分组「%s」尚未登记", to))
		return
	}
	ids, err := model.ReassignUserGroup(from, to)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if len(ids) > 0 {
		model.RecordLogWithAdminInfo(c.GetInt("id"), model.LogTypeManage,
			fmt.Sprintf("管理员将 %d 个用户的用户分组从「%s」改为「%s」", len(ids), from, to),
			map[string]interface{}{
				"admin_id":       c.GetInt("id"),
				"admin_username": c.GetString("username"),
			},
		)
	}
	common.ApiSuccess(c, gin.H{"updated": len(ids)})
}
