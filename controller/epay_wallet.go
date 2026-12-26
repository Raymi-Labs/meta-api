package controller

import (
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
)

// Called under RootAuth. Changes additionally require SecureVerificationRequired.
func EpayWallet(c *gin.Context) {
	actor := c.GetInt("id")
	if actor < 1 || sessions.Default(c).Get("id") != actor {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "请使用超级管理员登录会话"})
		return
	}
	var a service.EpayWalletAction
	if c.Request.Method == http.MethodGet {
		a.Action = "status"
	} else {
		if c.ContentType() != "application/json" || common.DecodeJsonStrictDisallowUnknownFields(http.MaxBytesReader(c.Writer, c.Request.Body, 4096), &a) != nil {
			common.ApiErrorMsg(c, "无效的钱包操作")
			return
		}
		switch a.Action {
		case "add", "edit", "test", "activate":
		default:
			common.ApiErrorMsg(c, "无效的钱包操作")
			return
		}
	}
	data, err := service.ManageEpayWallet(c.Request.Context(), actor, a)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, data)
}
