package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func CreatePartnerApplication(c *gin.Context) {
	var input dto.CreatePartnerApplicationRequest
	if err := common.DecodeJson(c.Request.Body, &input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "申请内容格式无效"})
		return
	}
	row, err := service.SubmitPartnerApplication(c.Request.Context(), input, c.GetInt("id"), time.Now())
	if err != nil {
		partnerApplicationFailure(c, err)
		return
	}
	view, err := service.PartnerApplicationUserView(row)
	if err != nil {
		partnerApplicationFailure(c, err)
		return
	}
	common.ApiSuccess(c, view)
}

func GetMyPartnerApplications(c *gin.Context) {
	page, ok := parsePartnerApplicationPage(c)
	if !ok {
		return
	}
	rows, total, err := model.ListUserPartnerApplications(c.Request.Context(), c.GetInt("id"), page.GetStartIdx(), page.GetPageSize())
	if err != nil {
		partnerApplicationFailure(c, err)
		return
	}
	items := make([]dto.PartnerApplicationUserView, 0, len(rows))
	for index := range rows {
		view, err := service.PartnerApplicationUserView(&rows[index])
		if err != nil {
			partnerApplicationFailure(c, err)
			return
		}
		items = append(items, view)
	}
	page.SetItems(items)
	page.SetTotal(int(total))
	common.ApiSuccess(c, page)
}

func AdminGetPartnerApplications(c *gin.Context) {
	filter, ok := partnerApplicationAdminFilter(c)
	if !ok {
		return
	}
	page, ok := parsePartnerApplicationPage(c)
	if !ok {
		return
	}
	rows, total, err := model.ListAdminPartnerApplications(c.Request.Context(), filter, page.GetStartIdx(), page.GetPageSize())
	if err != nil {
		partnerApplicationFailure(c, err)
		return
	}
	items := make([]dto.PartnerApplicationAdminView, 0, len(rows))
	for index := range rows {
		view, err := service.PartnerApplicationAdminView(&rows[index])
		if err != nil {
			partnerApplicationFailure(c, err)
			return
		}
		items = append(items, view)
	}
	page.SetItems(items)
	page.SetTotal(int(total))
	common.ApiSuccess(c, page)
}

func AdminGetPartnerApplication(c *gin.Context) {
	id, ok := partnerApplicationID(c)
	if !ok {
		return
	}
	row, err := model.GetAdminPartnerApplication(c.Request.Context(), id)
	if err != nil {
		partnerApplicationFailure(c, err)
		return
	}
	view, err := service.PartnerApplicationAdminView(row)
	if err != nil {
		partnerApplicationFailure(c, err)
		return
	}
	common.ApiSuccess(c, view)
}

func AdminUpdatePartnerApplication(c *gin.Context) {
	id, ok := partnerApplicationID(c)
	if !ok {
		return
	}
	var input dto.UpdatePartnerApplicationRequest
	if err := common.DecodeJson(c.Request.Body, &input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "处理内容格式无效"})
		return
	}
	if !model.ValidPartnerApplicationStatus(input.Status) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "供货商申请状态无效"})
		return
	}
	if input.AdminNote != nil {
		note, err := service.NormalizePartnerApplicationAdminNote(*input.AdminNote)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}
		input.AdminNote = &note
	}
	row, err := model.UpdatePartnerApplicationReview(c.Request.Context(), id, input.Status, input.AdminNote, c.GetInt("id"), time.Now())
	if err != nil {
		partnerApplicationFailure(c, err)
		return
	}
	view, err := service.PartnerApplicationAdminView(row)
	if err != nil {
		partnerApplicationFailure(c, err)
		return
	}
	common.ApiSuccess(c, view)
}

func parsePartnerApplicationPage(c *gin.Context) (*common.PageInfo, bool) {
	page := 1
	pageValue := strings.TrimSpace(c.Query("page"))
	if pageValue == "" {
		pageValue = strings.TrimSpace(c.Query("p"))
	}
	if pageValue != "" {
		parsed, err := strconv.Atoi(pageValue)
		if err != nil || parsed < 1 || parsed > 1000000 {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "分页参数无效"})
			return nil, false
		}
		page = parsed
	}
	pageSize := 20
	if value := strings.TrimSpace(c.Query("page_size")); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 || parsed > 100 {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "每页数量应为 1 到 100"})
			return nil, false
		}
		pageSize = parsed
	}
	return &common.PageInfo{Page: page, PageSize: pageSize}, true
}

func partnerApplicationAdminFilter(c *gin.Context) (model.PartnerApplicationAdminFilter, bool) {
	filter := model.PartnerApplicationAdminFilter{
		Status:   strings.TrimSpace(c.Query("status")),
		Platform: strings.ToLower(strings.TrimSpace(c.Query("platform"))),
		Keyword:  strings.TrimSpace(c.Query("keyword")),
	}
	if filter.Status != "" && !model.ValidPartnerApplicationStatus(filter.Status) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "供货商申请状态筛选无效"})
		return filter, false
	}
	if filter.Platform != "" && !service.ValidPartnerApplicationPlatform(filter.Platform) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "平台筛选无效"})
		return filter, false
	}
	if filter.Keyword != "" && !validPartnerApplicationKeyword(filter.Keyword) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "关键词最多 100 个字符，且不能包含控制字符"})
		return filter, false
	}
	if rawUserID := strings.TrimSpace(c.Query("user_id")); rawUserID != "" {
		userID, err := strconv.Atoi(rawUserID)
		if err != nil || userID <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "用户编号无效"})
			return filter, false
		}
		filter.UserID = userID
	}
	return filter, true
}

func validPartnerApplicationKeyword(value string) bool {
	if !utf8.ValidString(value) {
		return false
	}
	length := len([]rune(value))
	if length < 1 || length > 100 {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func partnerApplicationID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "供货商申请编号无效"})
		return 0, false
	}
	return id, true
}

func partnerApplicationFailure(c *gin.Context, err error) {
	switch {
	case errors.Is(err, model.ErrPartnerApplicationNotFound):
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "供货商申请不存在"})
	case errors.Is(err, model.ErrPartnerApplicationLimitReached):
		c.JSON(http.StatusTooManyRequests, gin.H{"success": false, "message": err.Error()})
	case errors.Is(err, model.ErrPartnerApplicationUserUnavailable):
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": err.Error()})
	case errors.Is(err, service.ErrPartnerApplicationInvalid):
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": strings.TrimPrefix(err.Error(), service.ErrPartnerApplicationInvalid.Error()+": ")})
	case errors.Is(err, gorm.ErrInvalidData):
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "处理内容无效"})
	default:
		// Database errors can include bound contact details. Keep them out of API responses and logs.
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "暂时无法处理供货商申请，请稍后重试"})
	}
}
