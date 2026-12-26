package router

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"

	"github.com/gin-gonic/gin"
)

func SetupTicketRouter(router *gin.RouterGroup) {
	jsonBodyLimit := middleware.TicketRequestBodyLimit()
	replyLimit := func(c *gin.Context) {
		if c.ContentType() != "multipart/form-data" {
			jsonBodyLimit(c)
		}
	}
	// 用户工单路由
	ticketGroup := router.Group("/ticket")
	ticketGroup.Use(middleware.UserAuth(), middleware.TicketAccountAuth(common.RoleCommonUser))
	{
		ticketGroup.POST("", jsonBodyLimit, controller.CreateTicket)
		ticketGroup.GET("", controller.GetMyTickets)
		ticketGroup.GET("/unread", controller.GetUnreadTicketCount)
		ticketGroup.GET("/:id", controller.GetTicket)
		ticketGroup.POST("/:id/reply", replyLimit, controller.ReplyTicket)
		ticketGroup.POST("/:id/close", jsonBodyLimit, controller.CloseTicket)
	}

	// 供货商申请用户路由
	partnerApplyGroup := router.Group("/partner-apply")
	partnerApplyGroup.Use(middleware.UserAuth(), middleware.TicketAccountAuth(common.RoleCommonUser))
	{
		partnerApplyGroup.POST("", jsonBodyLimit, controller.CreatePartnerApplication)
		partnerApplyGroup.GET("", controller.GetMyPartnerApplications)
	}

	// 申诉用户工单路由
	appealGroup := router.Group("/appeal")
	appealGroup.Use(middleware.AppealAuth())
	{
		appealGroup.GET("/tickets/:id/attachments", controller.ListTicketAttachments)
		appealGroup.POST("/attachment/upload", controller.UploadTicketAttachment)
		appealGroup.GET("/attachment/:id/download", controller.DownloadTicketAttachment)
		appealGroup.DELETE("/attachment/:id", controller.DeleteTicketAttachment)
		appealGroup.GET("/session", controller.GetAppealSession)
		appealGroup.POST("/tickets", jsonBodyLimit, controller.CreateAppealTicket)
		appealGroup.GET("/tickets", controller.GetAppealTickets)
		appealGroup.GET("/tickets/:id", controller.GetAppealTicket)
		appealGroup.POST("/tickets/:id/reply", replyLimit, controller.ReplyAppealTicket)
	}

	// 管理员工单路由
	adminGroup := router.Group("/admin/ticket")
	{
		adminGroup.GET("", middleware.RequireAdminPermission(constant.PermTicketRead), middleware.TicketAccountAuth(common.RoleAdminUser), controller.AdminGetTickets)
		adminGroup.GET("/unread", middleware.RequireAdminPermission(constant.PermTicketRead, constant.PermPartnerApplyManage, constant.PermDesktopFeedbackManage), middleware.TicketAccountAuth(common.RoleAdminUser), controller.AdminGetUnreadTicketCount)
		adminGroup.GET("/:id", middleware.RequireAdminPermission(constant.PermTicketRead), middleware.TicketAccountAuth(common.RoleAdminUser), controller.AdminGetTicket)
		adminGroup.POST("/:id/reply", middleware.RequireAdminPermission(constant.PermTicketWrite), middleware.TicketAccountAuth(common.RoleAdminUser), replyLimit, controller.AdminReplyTicket)
		adminGroup.PUT("/:id/status", middleware.RequireAdminPermission(constant.PermTicketWrite), middleware.TicketAccountAuth(common.RoleAdminUser), jsonBodyLimit, controller.AdminUpdateTicketStatus)
		adminGroup.PUT("/:id/assign", middleware.RequireAdminPermission(constant.PermTicketWrite), middleware.TicketAccountAuth(common.RoleAdminUser), jsonBodyLimit, controller.AdminAssignTicket)
	}

	// 管理员处理供货商申请
	adminPartnerApplyGroup := router.Group("/admin/partner-apply")
	adminPartnerApplyGroup.Use(middleware.RequireAdminPermission(constant.PermPartnerApplyManage), middleware.TicketAccountAuth(common.RoleAdminUser))
	{
		adminPartnerApplyGroup.GET("", controller.AdminGetPartnerApplications)
		adminPartnerApplyGroup.GET("/:id", controller.AdminGetPartnerApplication)
		adminPartnerApplyGroup.PATCH("/:id", jsonBodyLimit, controller.AdminUpdatePartnerApplication)
	}

	// 附件路由
	attachmentGroup := router.Group("/ticket")
	attachmentGroup.Use(middleware.UserAuth(), middleware.TicketAccountAuth(common.RoleCommonUser))
	{
		attachmentGroup.GET("/:id/attachments", controller.ListTicketAttachments)
		attachmentGroup.POST("/attachment/upload", controller.UploadTicketAttachment)
		attachmentGroup.GET("/attachment/:id/download", controller.DownloadTicketAttachment)
		attachmentGroup.DELETE("/attachment/:id", controller.DeleteTicketAttachment)
	}

	// 管理员附件路由
	adminAttachmentGroup := router.Group("/admin/ticket")
	{
		adminAttachmentGroup.GET("/:id/attachments", middleware.RequireAdminPermission(constant.PermTicketRead), middleware.TicketAccountAuth(common.RoleAdminUser), controller.ListTicketAttachments)
		adminAttachmentGroup.GET("/attachment/:id/download", middleware.RequireAdminPermission(constant.PermTicketRead), middleware.TicketAccountAuth(common.RoleAdminUser), controller.DownloadTicketAttachment)
		adminAttachmentGroup.DELETE("/attachment/:id", middleware.RequireAdminPermission(constant.PermTicketWrite), middleware.TicketAccountAuth(common.RoleAdminUser), controller.DeleteTicketAttachment)
	}
}
