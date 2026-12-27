package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

const errMsgChannelNotFoundOrForbidden = "渠道不存在或无权访问该渠道"

// channelScopeAllAllowed returns true when the caller is allowed to operate on
// all channels (Root, holder of allPerm, or legacy isolated tests/setups where
// admin RBAC tables have not been migrated and own-only channel roles do not exist).
func channelScopeAllAllowed(c *gin.Context, allPerm string) bool {
	if !model.HasAdminRBACTables() {
		return true
	}
	return contextHasAdminPermission(c, allPerm)
}

func canReadAllChannels(c *gin.Context) bool {
	return channelScopeAllAllowed(c, constant.PermChannelRead)
}

func canTestAllChannels(c *gin.Context) bool {
	return channelScopeAllAllowed(c, constant.PermChannelTest)
}

func canManageAllChannels(c *gin.Context) bool {
	return channelScopeAllAllowed(c, constant.PermChannelManage)
}

func channelReadScopeOwnerID(c *gin.Context) (int, bool) {
	if canReadAllChannels(c) {
		return 0, false
	}
	return c.GetInt("id"), true
}

func channelTestScopeOwnerID(c *gin.Context) (int, bool) {
	if canTestAllChannels(c) {
		return 0, false
	}
	return c.GetInt("id"), true
}

func channelManageScopeOwnerID(c *gin.Context) (int, bool) {
	if canManageAllChannels(c) {
		return 0, false
	}
	return c.GetInt("id"), true
}

// parseRequestedChannelOwnerFilter returns the effective created_by filter for
// channel list/search/usage APIs. Own-only operators are always locked to their
// own user ID; global channel readers may optionally filter by ?created_by=.
func parseRequestedChannelOwnerFilter(c *gin.Context) (*int, bool, error) {
	if ownerID, scoped := channelReadScopeOwnerID(c); scoped {
		return &ownerID, true, nil
	}
	raw := strings.TrimSpace(c.Query("created_by"))
	if raw == "" {
		return nil, false, nil
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed < 0 {
		return nil, false, errors.New("无效的归属人筛选参数")
	}
	return &parsed, false, nil
}

func rejectChannelScopeForbidden(c *gin.Context, message string) {
	if strings.TrimSpace(message) == "" {
		message = errMsgChannelNotFoundOrForbidden
	}
	c.JSON(http.StatusForbidden, gin.H{
		"success": false,
		"message": message,
	})
}

func loadScopedChannel(c *gin.Context, id int, selectAll bool, allPerm string) (*model.Channel, bool) {
	if channelScopeAllAllowed(c, allPerm) {
		channel, err := model.GetChannelById(id, selectAll)
		if err != nil {
			common.ApiError(c, err)
			return nil, false
		}
		if channel == nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": "渠道不存在",
			})
			return nil, false
		}
		return channel, true
	}

	selfID := c.GetInt("id")
	if selfID <= 0 {
		rejectChannelScopeForbidden(c, errMsgChannelNotFoundOrForbidden)
		return nil, false
	}
	channel, err := model.GetChannelById(id, selectAll)
	if err != nil || channel == nil || channel.CreatedBy <= 0 || channel.CreatedBy != selfID {
		rejectChannelScopeForbidden(c, errMsgChannelNotFoundOrForbidden)
		return nil, false
	}
	return channel, true
}

func loadScopedChannelForRead(c *gin.Context, id int, selectAll bool) (*model.Channel, bool) {
	return loadScopedChannel(c, id, selectAll, constant.PermChannelRead)
}

func loadScopedChannelForTest(c *gin.Context, id int, selectAll bool) (*model.Channel, bool) {
	return loadScopedChannel(c, id, selectAll, constant.PermChannelTest)
}

func loadScopedChannelForManage(c *gin.Context, id int, selectAll bool) (*model.Channel, bool) {
	return loadScopedChannel(c, id, selectAll, constant.PermChannelManage)
}

func loadScopedChannelForTestOrManage(c *gin.Context, id int, selectAll bool) (*model.Channel, bool) {
	if canManageAllChannels(c) {
		return loadScopedChannelForManage(c, id, selectAll)
	}
	return loadScopedChannelForTest(c, id, selectAll)
}

func channelManageOwnerFilter(c *gin.Context) *int {
	if ownerID, scoped := channelManageScopeOwnerID(c); scoped {
		return &ownerID
	}
	return nil
}

func channelWriteError(c *gin.Context, err error) {
	if errors.Is(err, model.ErrChannelScope) {
		rejectChannelScopeForbidden(c, errMsgChannelNotFoundOrForbidden)
		return
	}
	common.ApiError(c, err)
}

// ensureTagExclusiveForScopedOwner guards tag-level quota policies (which apply
// globally by tag string) so own-only operators cannot inspect or mutate shared
// tags containing other users' channels.
func ensureTagExclusiveForScopedOwner(c *gin.Context, tag string, allPerm string) bool {
	if channelScopeAllAllowed(c, allPerm) {
		return true
	}
	selfID := c.GetInt("id")
	if selfID <= 0 {
		rejectChannelScopeForbidden(c, errMsgChannelNotFoundOrForbidden)
		return false
	}
	ownCount, otherCount, err := model.CountTagChannelOwnership(tag, selfID)
	if err != nil {
		common.ApiError(c, err)
		return false
	}
	if ownCount == 0 || otherCount > 0 {
		rejectChannelScopeForbidden(c, "该标签包含其他成员的渠道或不属于您，无法操作标签级额度策略")
		return false
	}
	return true
}

type batchSetChannelOwnerRequest struct {
	Ids     []int `json:"ids"`
	OwnerID *int  `json:"owner_id"`
}

// BatchSetChannelOwner allows Root or global channel.manage admins to assign or
// reassign channels to a specific user (or owner_id=0 for unassigned/global only).
func BatchSetChannelOwner(c *gin.Context) {
	var req batchSetChannelOwnerRequest
	if err := c.ShouldBindJSON(&req); err != nil || len(req.Ids) == 0 || req.OwnerID == nil || *req.OwnerID < 0 {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "参数错误",
		})
		return
	}

	ownerUsername := ""
	if *req.OwnerID > 0 {
		user, err := model.GetUserById(*req.OwnerID, false)
		if err != nil || user == nil || !model.CanOwnChannel(user) {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": "请选择在职且有渠道权限的管理员",
			})
			return
		}
		ownerUsername = user.Username
	}

	affected, err := model.BatchUpdateChannelOwner(req.Ids, *req.OwnerID)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	model.InitChannelCache()
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"affected":            affected,
			"owner_id":            *req.OwnerID,
			"created_by_username": ownerUsername,
		},
	})
}

// GetChannelOwnerOptions lists assignable/filterable channel owners for global
// channel readers & managers without requiring user.read.
func GetChannelOwnerOptions(c *gin.Context) {
	options, err := model.GetChannelOwnerOptions(canManageAllChannels(c))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    options,
	})
}
