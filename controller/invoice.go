package controller

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

const (
	maxInvoicePDFSize        = 10 * 1024 * 1024
	maxInvoiceDetailBillSize = 10 * 1024 * 1024
)

type createInvoiceRequestPayload struct {
	InvoiceType             string                                `json:"invoice_type"`
	InvoiceContent          string                                `json:"invoice_content"`
	TitleType               string                                `json:"title_type"`
	Title                   string                                `json:"title"`
	TaxNumber               string                                `json:"tax_number"`
	RegisteredAddress       string                                `json:"registered_address"`
	RegisteredPhone         string                                `json:"registered_phone"`
	BankName                string                                `json:"bank_name"`
	BankAccount             string                                `json:"bank_account"`
	Email                   string                                `json:"email"`
	Phone                   string                                `json:"phone"`
	Remark                  string                                `json:"remark"`
	NeedDetailBill          *bool                                 `json:"need_detail_bill"`
	NeedServiceConfirmation bool                                  `json:"need_service_confirmation"`
	Orders                  []model.InvoiceOrderRef               `json:"orders"`
	ManualTransactions      []model.InvoiceManualTransactionInput `json:"manual_transactions"`
	ProductItems            []model.InvoiceProductItemInput       `json:"product_items"`
}

type reviewInvoiceRequestPayload struct {
	InvoiceNo   string `json:"invoice_no"`
	InvoiceUrl  string `json:"invoice_url"`
	AdminRemark string `json:"admin_remark"`
}

type invoiceApprovePayload struct {
	invoiceEmailPayload
	InvoiceNo   string
	InvoiceUrl  string
	AdminRemark string
	FileHeader  *multipart.FileHeader
}

type invoiceEmailPayload struct {
	model.InvoiceEmailSelection
	InvoiceSentTo                 string
	SendEmail                     bool
	AsyncEmail                    bool
	DetailBillFileHeader          *multipart.FileHeader
	ServiceConfirmationFileHeader *multipart.FileHeader
}

func (payload invoiceEmailPayload) sendStatus() string {
	if !payload.SendEmail {
		return ""
	}
	if payload.AsyncEmail {
		return model.InvoiceSendStatusQueued
	}
	return model.InvoiceSendStatusSending
}

func GetEligibleInvoiceOrders(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	preferredID, _ := strconv.Atoi(c.Query("preferred_order_id"))
	records, total, err := model.GetEligibleInvoiceOrdersWithPreference(c.GetInt("id"), pageInfo, model.InvoiceOrderRef{
		Id: preferredID, OrderType: c.Query("preferred_order_type"),
	})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(records)
	common.ApiSuccess(c, pageInfo)
}

func CreateInvoiceRequest(c *gin.Context) {
	var req createInvoiceRequestPayload
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}

	needDetailBill := true
	if req.NeedDetailBill != nil {
		needDetailBill = *req.NeedDetailBill
	}
	invoiceRequest, err := model.CreateInvoiceRequest(c.GetInt("id"), model.CreateInvoiceRequestInput{
		InvoiceType:             req.InvoiceType,
		InvoiceContent:          req.InvoiceContent,
		TitleType:               req.TitleType,
		Title:                   req.Title,
		TaxNumber:               req.TaxNumber,
		RegisteredAddress:       req.RegisteredAddress,
		RegisteredPhone:         req.RegisteredPhone,
		BankName:                req.BankName,
		BankAccount:             req.BankAccount,
		Email:                   req.Email,
		Phone:                   req.Phone,
		Remark:                  req.Remark,
		NeedDetailBill:          needDetailBill,
		NeedServiceConfirmation: req.NeedServiceConfirmation,
		Orders:                  req.Orders,
		ManualTransactions:      req.ManualTransactions,
		ProductItems:            req.ProductItems,
	})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, invoiceRequest)
}

func GetUserInvoiceRequests(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	params := model.InvoiceRequestSearchParams{
		Status: c.Query("status"),
	}
	requests, total, err := model.GetUserInvoiceRequestsByParams(c.GetInt("id"), params, pageInfo)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(requests)
	common.ApiSuccess(c, pageInfo)
}

func GetUserInvoiceRequestDetail(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "参数错误")
		return
	}

	request, err := model.GetUserInvoiceRequestDetail(c.GetInt("id"), id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, request)
}

func GetAllInvoiceRequests(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	params := model.InvoiceRequestSearchParams{
		Status:   c.Query("status"),
		Username: c.Query("username"),
	}
	requests, total, err := model.GetAllInvoiceRequestsByParams(params, pageInfo)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(requests)
	common.ApiSuccess(c, pageInfo)
}

func GetInvoiceRequestDetail(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "参数错误")
		return
	}

	request, err := model.GetInvoiceRequestDetail(id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, request)
}

func ApproveInvoiceRequest(c *gin.Context) {
	reviewInvoiceRequest(c, "approve")
}

func RejectInvoiceRequest(c *gin.Context) {
	reviewInvoiceRequest(c, "reject")
}

func reviewInvoiceRequest(c *gin.Context, action string) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "参数错误")
		return
	}

	var request *model.InvoiceRequest
	if action == "approve" {
		req, parseErr := parseInvoiceApprovePayload(c, id)
		if parseErr != nil {
			common.ApiError(c, invoiceFileError(parseErr))
			return
		}
		attachments, prepareErr := prepareInvoiceEmailAttachments(&model.InvoiceRequest{Id: id}, req.invoiceEmailPayload)
		if prepareErr != nil {
			common.ApiError(c, invoiceFileError(prepareErr))
			return
		}
		defer attachments.cleanup()
		fileName := ""
		filePath := ""
		if req.FileHeader != nil {
			fileName, filePath, err = saveInvoicePDFFile(id, req.FileHeader)
			if err != nil {
				common.ApiError(c, invoiceFileError(err))
				return
			}
			attachments.newPaths = append(attachments.newPaths, filePath)
		}
		request, err = model.ApproveInvoiceRequest(id, c.GetInt("id"), model.InvoiceReviewInput{
			InvoiceEmailAttachments: attachments.files,
			InvoiceEmailSelection:   req.InvoiceEmailSelection,
			InvoiceNo:               req.InvoiceNo,
			InvoiceUrl:              req.InvoiceUrl,
			InvoiceFileName:         fileName,
			InvoiceFilePath:         filePath,
			InvoiceSentTo:           req.InvoiceSentTo,
			InvoiceSendStatus:       req.sendStatus(),
			AdminRemark:             req.AdminRemark,
		})
		if err == nil {
			attachments.retain()
			err = dispatchInvoiceEmail(request, attachments)
		}
	} else {
		var req reviewInvoiceRequestPayload
		if err := c.ShouldBindJSON(&req); err != nil {
			common.ApiError(c, err)
			return
		}
		request, err = model.RejectInvoiceRequest(id, c.GetInt("id"), req.AdminRemark)
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, request)
}

func ResendInvoiceEmail(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	request, err := model.GetInvoiceRequestDetail(id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if request.Status != model.InvoiceStatusInvoiced {
		common.ApiErrorMsg(c, "发票尚未开具")
		return
	}
	if request.InvoiceEmailActive() {
		common.ApiError(c, model.ErrInvoiceEmailBusy)
		return
	}
	payload, err := parseInvoiceEmailPayload(c)
	if err != nil {
		common.ApiError(c, invoiceFileError(err))
		return
	}
	if !payload.SendEmail {
		common.ApiSuccess(c, request)
		return
	}
	previousRecipient := common.NormalizeEmailAddress(request.InvoiceSentTo)
	if previousRecipient == "" {
		previousRecipient = common.NormalizeEmailAddress(request.Email)
	}
	recipient := common.NormalizeEmailAddress(payload.InvoiceSentTo)
	if recipient == "" {
		recipient = previousRecipient
	}
	if len([]rune(recipient)) > 128 {
		common.ApiErrorMsg(c, "发票接收邮箱不能超过 128 个字符")
		return
	}
	if err := common.ValidateEmailAddress(recipient); err != nil {
		common.ApiErrorMsg(c, "发票接收邮箱格式不正确，请修改后重试")
		return
	}
	if _, err := readSavedInvoicePDF(request.InvoiceFilePath); err != nil {
		common.ApiError(c, err)
		return
	}
	attachments, err := prepareInvoiceEmailAttachments(request, payload)
	if err != nil {
		common.ApiError(c, invoiceFileError(err))
		return
	}
	defer attachments.cleanup()
	if err := model.BeginInvoiceEmailResend(request, recipient, payload.sendStatus(), attachments.files, payload.InvoiceEmailSelection); err != nil {
		common.ApiError(c, err)
		return
	}
	attachments.retain()
	if previousRecipient != recipient {
		model.RecordLogWithAdminInfo(request.UserId, model.LogTypeManage,
			fmt.Sprintf("管理员修正发票（ID %d）收件邮箱并重发：%s -> %s", request.Id, common.MaskEmail(previousRecipient), common.MaskEmail(recipient)),
			map[string]interface{}{
				"admin_id": c.GetInt("id"), "admin_username": c.GetString("username"), "invoice_id": request.Id,
				"previous_recipient": previousRecipient, "new_recipient": recipient,
			})
	}
	if err := dispatchInvoiceEmail(request, attachments); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, request)
}

func DownloadUserInvoiceFile(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	request, err := model.GetUserInvoiceRequestDetail(c.GetInt("id"), id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	downloadInvoiceFile(c, request)
}

func DownloadInvoiceFile(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	request, err := model.GetInvoiceRequestDetail(id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	downloadInvoiceFile(c, request)
}

func parseInvoiceApprovePayload(c *gin.Context, id int) (invoiceApprovePayload, error) {
	payload := invoiceApprovePayload{}
	contentType := c.GetHeader("Content-Type")
	if strings.HasPrefix(strings.ToLower(contentType), "multipart/form-data") {
		detail, err := model.GetInvoiceRequestDetail(id)
		if err != nil {
			return payload, err
		}
		payload.invoiceEmailPayload, err = parseInvoiceEmailPayload(c)
		if err != nil {
			return payload, err
		}
		payload.InvoiceNo = strings.TrimSpace(c.PostForm("invoice_no"))
		payload.InvoiceUrl = strings.TrimSpace(c.PostForm("invoice_url"))
		payload.AdminRemark = strings.TrimSpace(c.PostForm("admin_remark"))
		if payload.InvoiceSentTo == "" {
			payload.InvoiceSentTo = detail.Email
		}
		fileHeader, err := c.FormFile("invoice_file")
		if err != nil {
			return payload, fmt.Errorf("请上传发票 PDF")
		}
		payload.FileHeader = fileHeader
		if payload.SendDetailBill && payload.DetailBillFileHeader == nil {
			return payload, fmt.Errorf("请上传明细账单 PDF")
		}
		if payload.SendServiceConfirmation && payload.ServiceConfirmationFileHeader == nil {
			return payload, fmt.Errorf("请上传产品明细清单 PDF")
		}
		if payload.SendEmail {
			payload.InvoiceSentTo = common.NormalizeEmailAddress(payload.InvoiceSentTo)
			if payload.InvoiceSentTo == "" {
				return payload, fmt.Errorf("发票接收邮箱不能为空")
			}
			if len([]rune(payload.InvoiceSentTo)) > 128 {
				return payload, fmt.Errorf("发票接收邮箱不能超过 128 个字符")
			}
			if err := common.ValidateEmailAddress(payload.InvoiceSentTo); err != nil {
				return payload, fmt.Errorf("发票接收邮箱格式不正确")
			}
		}
		return payload, nil
	}

	var req reviewInvoiceRequestPayload
	if err := c.ShouldBindJSON(&req); err != nil {
		return payload, err
	}
	payload.InvoiceNo = req.InvoiceNo
	payload.InvoiceUrl = req.InvoiceUrl
	payload.AdminRemark = req.AdminRemark
	payload.SendEmail = false
	return payload, nil
}

func parseInvoiceEmailPayload(c *gin.Context) (invoiceEmailPayload, error) {
	payload := invoiceEmailPayload{SendEmail: true}
	contentType := strings.ToLower(c.GetHeader("Content-Type"))
	if strings.HasPrefix(contentType, "multipart/form-data") {
		payload.InvoiceSentTo = strings.TrimSpace(c.PostForm("invoice_sent_to"))
		payload.SendEmail = parseInvoiceBool(c.PostForm("send_email"), true)
		if !payload.SendEmail {
			return payload, nil
		}
		payload.AsyncEmail = strings.TrimSpace(c.PostForm("async_email")) == "true"
		payload.SendDetailBill = parseInvoiceBool(c.PostForm("send_detail_bill"), false)
		payload.SendServiceConfirmation = parseInvoiceBool(c.PostForm("send_service_confirmation"), false)
		if payload.SendDetailBill {
			if fileHeader, err := c.FormFile("detail_bill_file"); err == nil {
				payload.DetailBillFileHeader = fileHeader
			} else if !errors.Is(err, http.ErrMissingFile) {
				return payload, err
			}
		}
		if payload.SendServiceConfirmation {
			if fileHeader, err := c.FormFile("service_confirmation_file"); err == nil {
				payload.ServiceConfirmationFileHeader = fileHeader
			} else if !errors.Is(err, http.ErrMissingFile) {
				return payload, err
			}
		}
		return payload, nil
	}
	if c.Request.ContentLength == 0 {
		return payload, nil
	}
	var req struct {
		InvoiceSentTo           string `json:"invoice_sent_to"`
		SendDetailBill          bool   `json:"send_detail_bill"`
		SendServiceConfirmation bool   `json:"send_service_confirmation"`
	}
	if err := c.ShouldBindJSON(&req); err != nil && err != io.EOF {
		return payload, err
	}
	payload.InvoiceSentTo = strings.TrimSpace(req.InvoiceSentTo)
	payload.SendDetailBill = req.SendDetailBill
	payload.SendServiceConfirmation = req.SendServiceConfirmation
	return payload, nil
}

func parseInvoiceBool(raw string, defaultValue bool) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return defaultValue
	}
	return raw == "true" || raw == "1" || strings.EqualFold(raw, "on") || strings.EqualFold(raw, "yes")
}

func invoiceFileError(err error) error {
	var pathError *os.PathError
	if errors.As(err, &pathError) {
		return errors.New("发票或附件 PDF 读写失败，请稍后重试")
	}
	return err
}

func saveInvoicePDFFile(invoiceID int, fileHeader *multipart.FileHeader) (string, string, error) {
	if fileHeader == nil {
		return "", "", fmt.Errorf("请上传发票 PDF")
	}
	if fileHeader.Size <= 0 || fileHeader.Size > maxInvoicePDFSize {
		return "", "", fmt.Errorf("发票 PDF 大小不能超过 10MB")
	}
	if strings.ToLower(filepath.Ext(fileHeader.Filename)) != ".pdf" {
		return "", "", fmt.Errorf("仅支持上传 PDF 文件")
	}
	file, err := fileHeader.Open()
	if err != nil {
		return "", "", err
	}
	defer file.Close()
	data, err := readInvoicePDF(file)
	if err != nil {
		return "", "", err
	}
	filePath, err := saveInvoiceEmailAttachment(invoiceID, "invoice", data)
	if err != nil {
		return "", "", err
	}
	return sanitizeInvoiceFilename(fileHeader.Filename), filePath, nil
}

func readSavedInvoicePDF(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, errors.New("发票 PDF 文件不存在或无法读取")
	}
	defer file.Close()
	return readInvoicePDF(file)
}

func readInvoicePDF(file io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(file, maxInvoicePDFSize+1))
	if err != nil {
		return nil, errors.New("发票 PDF 无法读取")
	}
	if len(data) == 0 || len(data) > maxInvoicePDFSize {
		return nil, fmt.Errorf("发票 PDF 大小不能超过 10MB")
	}
	header := data
	if len(header) > 1024 {
		header = header[:1024]
	}
	if !bytes.Contains(header, []byte("%PDF-")) {
		return nil, fmt.Errorf("仅支持上传有效 PDF 文件")
	}
	return data, nil
}

func sanitizeInvoiceFilename(filename string) string {
	filename = filepath.Base(strings.TrimSpace(filename))
	if filename == "." || filename == string(filepath.Separator) || filename == "" {
		return "invoice.pdf"
	}
	return filename
}

func readInvoicePDFAttachment(fileHeader *multipart.FileHeader, label string, defaultFilename string) (*common.EmailAttachment, error) {
	if fileHeader == nil {
		return nil, fmt.Errorf("请上传%s PDF", label)
	}
	if fileHeader.Size <= 0 || fileHeader.Size > maxInvoiceDetailBillSize {
		return nil, fmt.Errorf("%s PDF 大小不能超过 10MB", label)
	}
	ext := strings.ToLower(filepath.Ext(fileHeader.Filename))
	if ext != ".pdf" {
		return nil, fmt.Errorf("%s附件仅支持 PDF 文件", label)
	}
	file, err := fileHeader.Open()
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxInvoiceDetailBillSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > maxInvoiceDetailBillSize {
		return nil, fmt.Errorf("%s PDF 大小不能超过 10MB", label)
	}
	if !bytes.HasPrefix(bytes.TrimSpace(data), []byte("%PDF-")) {
		return nil, fmt.Errorf("%s附件仅支持有效 PDF 文件", label)
	}
	if len([]rune(fileHeader.Filename)) > 255 {
		return nil, fmt.Errorf("%s文件名不能超过 255 个字符", label)
	}
	return &common.EmailAttachment{
		Filename:    sanitizeInvoicePDFAttachmentFilename(fileHeader.Filename, defaultFilename),
		ContentType: "application/pdf",
		Data:        data,
	}, nil
}

func sanitizeInvoiceDetailBillFilename(filename string) string {
	return sanitizeInvoicePDFAttachmentFilename(filename, "明细账单.pdf")
}

func sanitizeInvoicePDFAttachmentFilename(filename string, defaultFilename string) string {
	filename = filepath.Base(strings.TrimSpace(filename))
	if filename == "." || filename == string(filepath.Separator) || filename == "" {
		return defaultFilename
	}
	if strings.ToLower(filepath.Ext(filename)) != ".pdf" {
		filename += ".pdf"
	}
	return filename
}

var (
	invoiceEmailOnce   sync.Once
	invoiceEmailWakeup = make(chan struct{}, 1)
)

func dispatchInvoiceEmail(request *model.InvoiceRequest, attachments *preparedInvoiceAttachments) error {
	switch request.InvoiceSendStatus {
	case model.InvoiceSendStatusQueued:
		select {
		case invoiceEmailWakeup <- struct{}{}:
		default:
		}
	case model.InvoiceSendStatusSending:
		return sendInvoiceFileAndUpdateStatus(request, attachments)
	}
	return nil
}

func StartInvoiceEmailTask() {
	invoiceEmailOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(15 * time.Second)
			defer ticker.Stop()
			for {
				if err := processInvoiceEmails(); err != nil {
					common.SysError("invoice email queue processing failed")
				}
				select {
				case <-invoiceEmailWakeup:
				case <-ticker.C:
				}
			}
		}()
	})
}

func processInvoiceEmails() error {
	for {
		request, err := model.ClaimInvoiceEmail(common.GetTimestamp())
		if err != nil || request == nil {
			return err
		}
		if err := sendInvoiceFileAndUpdateStatus(request, nil); err != nil {
			return err
		}
	}
}

func sendInvoiceFileAndUpdateStatus(request *model.InvoiceRequest, attachments *preparedInvoiceAttachments) error {
	if attachments == nil {
		var err error
		attachments, err = prepareInvoiceEmailAttachments(request, invoiceEmailPayload{InvoiceEmailSelection: request.InvoiceEmailSelection})
		if err != nil {
			return model.FinishInvoiceEmail(request, model.InvoiceSendStatusFailed, invoiceFileError(err).Error())
		}
	}
	data, err := readSavedInvoicePDF(request.InvoiceFilePath)
	if err != nil {
		return model.FinishInvoiceEmail(request, model.InvoiceSendStatusFailed, invoiceFileError(err).Error())
	}
	status, message := invoiceEmailOutcome(sendInvoiceFileEmail(request, data, attachments.email...))
	return model.FinishInvoiceEmail(request, status, message)
}

func invoiceEmailOutcome(err error) (string, string) {
	if err == nil {
		return model.InvoiceSendStatusSent, ""
	}
	var unknown *common.SMTPOutcomeUnknown
	if errors.As(err, &unknown) {
		return model.InvoiceSendStatusUnknown, model.InvoiceSendUnknownMessage
	}
	var rejected *textproto.Error
	if errors.As(err, &rejected) {
		return model.InvoiceSendStatusFailed, fmt.Sprintf("邮件服务器拒绝接收发票邮件（SMTP %d）", rejected.Code)
	}
	return model.InvoiceSendStatusFailed, "发票邮件发送失败，请检查附件和邮件配置后重试"
}

func sendInvoiceFileEmail(request *model.InvoiceRequest, data []byte, extraAttachments ...*common.EmailAttachment) error {
	receiver := strings.TrimSpace(request.InvoiceSentTo)
	if receiver == "" {
		receiver = strings.TrimSpace(request.Email)
	}
	if receiver == "" {
		return fmt.Errorf("发票接收邮箱不能为空")
	}
	if err := common.ValidateEmailAddress(receiver); err != nil {
		return fmt.Errorf("发票接收邮箱格式不正确")
	}
	filename := strings.TrimSpace(request.InvoiceFileName)
	if filename == "" {
		filename = fmt.Sprintf("invoice-%d.pdf", request.Id)
	}
	subject := fmt.Sprintf("%s 发票已开具", common.SystemName)
	content := buildInvoiceEmailContent(request)
	attachments := []common.EmailAttachment{{
		Filename:    filename,
		ContentType: "application/pdf",
		Data:        data,
	}}
	for _, attachment := range extraAttachments {
		if attachment != nil && len(attachment.Data) > 0 {
			attachments = append(attachments, *attachment)
		}
	}
	return common.SendEmailTrackedWithAttachments(subject, receiver, content, attachments)
}

func buildInvoiceEmailContent(request *model.InvoiceRequest) string {
	title := html.EscapeString(request.Title)
	totalMoney := fmt.Sprintf("%.2f", request.TotalMoney)
	invoiceType := "普票"
	titleLabel := "发票抬头"
	if request.InvoiceType == model.InvoiceTypeSpecial {
		invoiceType = "专票"
		titleLabel = "单位名称"
	}
	content := fmt.Sprintf(`<p>您好，您的发票申请已审核通过，发票 PDF 见附件。</p>
<p>发票类型：%s</p>
<p>%s：%s</p>
<p>开票金额：¥%s</p>`, invoiceType, titleLabel, title, totalMoney)
	if strings.TrimSpace(request.InvoiceNo) != "" {
		content += fmt.Sprintf(`<p>发票号/代码：%s</p>`, html.EscapeString(request.InvoiceNo))
	}
	if request.InvoiceType == model.InvoiceTypeSpecial {
		content += fmt.Sprintf(`<p>税号：%s</p>`, html.EscapeString(request.TaxNumber))
		if strings.TrimSpace(request.RegisteredAddress) != "" {
			content += fmt.Sprintf(`<p>注册地址：%s</p>`, html.EscapeString(request.RegisteredAddress))
		}
		if strings.TrimSpace(request.RegisteredPhone) != "" {
			content += fmt.Sprintf(`<p>注册电话：%s</p>`, html.EscapeString(request.RegisteredPhone))
		}
		if strings.TrimSpace(request.BankName) != "" {
			content += fmt.Sprintf(`<p>开户银行：%s</p>`, html.EscapeString(request.BankName))
		}
		if strings.TrimSpace(request.BankAccount) != "" {
			content += fmt.Sprintf(`<p>银行账号：%s</p>`, html.EscapeString(request.BankAccount))
		}
	}
	return content + `<p>如有疑问，请联系平台管理员。</p>`
}

type invoiceDetailBillTypeSummary struct {
	Count int
	Money float64
}

func buildInvoiceDetailBillHTML(request *model.InvoiceRequest) string {
	items := request.Items
	count := len(items)
	totalMoney := request.TotalMoney
	startTime := int64(0)
	endTime := int64(0)
	byType := make(map[string]invoiceDetailBillTypeSummary)
	for _, item := range items {
		stats := byType[item.OrderType]
		stats.Count++
		stats.Money += item.Money
		byType[item.OrderType] = stats
		orderTime := item.CompleteTime
		if orderTime == 0 {
			orderTime = item.CreateTime
		}
		if orderTime > 0 {
			if startTime == 0 || orderTime < startTime {
				startTime = orderTime
			}
			if orderTime > endTime {
				endTime = orderTime
			}
		}
	}
	cell := func(value interface{}) string {
		text := strings.TrimSpace(fmt.Sprint(value))
		if text == "" || text == "<nil>" {
			text = "-"
		}
		return html.EscapeString(text)
	}
	orderRows := strings.Builder{}
	if len(items) == 0 {
		orderRows.WriteString(`<tr><td colspan="9" class="empty">暂无交易明细</td></tr>`)
	} else {
		for index, item := range items {
			fmt.Fprintf(&orderRows, `<tr>
<td class="center">%d</td>
<td class="center">%s</td>
<td class="center">%s</td>
<td class="order-code">%s</td>
<td class="center">%s</td>
<td class="center">%s</td>
<td class="center">%s</td>
<td class="money">%s</td>
<td class="center">%s</td>
</tr>`,
				index+1,
				cell(invoiceDetailBillOrderTypeLabel(item.OrderType)),
				cell(invoiceDetailBillBusinessID(item)),
				cell(invoiceDetailBillCode(item)),
				cell(invoiceDetailBillTransferParties(item)),
				cell(item.ProductName),
				cell(invoiceDetailBillPaymentLabelForItem(item)),
				cell(invoiceDetailBillPaymentAmount(item)),
				cell(invoiceDetailBillTime(invoiceDetailBillOrderTime(item))),
			)
		}
	}
	intro, sourceNotes := invoiceDetailBillSourceWording(request)
	typeSummary := invoiceDetailBillTypeSummaryText(byType)
	timeRange := "-"
	if startTime > 0 {
		timeRange = fmt.Sprintf("%s 至 %s", invoiceDetailBillTime(startTime), invoiceDetailBillTime(endTime))
	}
	return fmt.Sprintf(`<!doctype html>
<html>
<head>
  <meta charset="utf-8" />
  <title>曜算平台交易明细证明 #%s</title>
  <style>
    @page { size: A4 landscape; margin: 14mm; }
    * { box-sizing: border-box; }
    body { margin: 0; color: #243244; background: #fff; font: 14px/1.55 "Songti SC", "SimSun", "Noto Serif CJK SC", serif; }
    .certificate { position: relative; min-height: 176mm; padding: 4mm 2mm 34mm; }
    h1 { margin: 0; text-align: center; font: 700 25px/1.25 "PingFang SC", "Microsoft YaHei", sans-serif; letter-spacing: 1px; color: #23364a; }
    .title-line { height: 2px; margin: 14px 0 8px; background: #2d5f86; }
    .intro { margin: 0 26px 16px; text-indent: 2em; font-size: 14px; }
    h2 { margin: 0 0 8px; font: 700 16px/1.2 "PingFang SC", "Microsoft YaHei", sans-serif; color: #1f3447; }
    table { width: calc(100%% - 40px); border-collapse: collapse; table-layout: fixed; margin-left: 20px; }
    th { background: #22364b; color: #fff; font-weight: 700; }
    th, td { border: 1px solid #cfd8e3; padding: 5px 7px; vertical-align: middle; word-break: break-all; }
    tbody tr:nth-child(even) { background: #f7f9fb; }
    .order-code { white-space: pre-line; }
    .center { text-align: center; }
    .money { text-align: right; white-space: nowrap; }
    .summary { margin: 16px 20px 10px; padding: 9px 12px; border: 1px solid #b9c7d7; background: #f7f9fc; font-size: 14px; }
    .summary div { margin: 2px 0; }
    .notes { margin: 10px 20px 0; }
    .notes p { margin: 5px 0; text-indent: 2em; }
    .sign { position: absolute; right: 88px; bottom: 4px; min-width: 250px; min-height: 104px; font-size: 14px; }
    .sign p { margin: 8px 0; }
    .empty { padding: 18px; text-align: center; color: #697586; }
    @media screen { body { padding: 18px; background: #eef2f7; } .certificate { max-width: 1120px; margin: 0 auto; padding: 28px 32px 52px; background: #fff; box-shadow: 0 10px 34px rgba(15, 23, 42, 0.12); } }
  </style>
</head>
<body>
  <main class="certificate">
    <h1>曜算平台交易明细证明</h1>
    <div class="title-line"></div>
	<p class="intro">%s</p>

    <h2>交易明细表</h2>
    <table>
      <thead>
        <tr>
          <th style="width: 44px;">序号</th>
          <th style="width: 90px;">交易类型</th>
          <th style="width: 96px;">业务编号</th>
          <th>订单编码/交易号</th>
          <th style="width: 120px;">付款方</th>
          <th style="width: 110px;">商品/套餐</th>
          <th style="width: 118px;">支付渠道</th>
          <th style="width: 120px;">支付金额</th>
          <th style="width: 160px;">支付时间</th>
        </tr>
      </thead>
      <tbody>%s</tbody>
    </table>

    <section class="summary">
      <div>合计：共 %d 笔交易，支付金额合计人民币 %s。</div>
      <div>其中：%s。</div>
      <div>交易时间范围：%s。</div>
    </section>

    <section class="notes">
      <h2>说明</h2>
	  %s
      <p>本证明仅限用于证明用户在曜算平台的相关交易记录，不作为其他权利义务认定依据。</p>
      <p>本证明不得擅自修改、涂改、拆分或用于与申请目的不一致的其他用途。</p>
      <p>本证明中所列时间均为北京时间（UTC+08:00）。</p>
      <p>本证明经上海曜算智能科技有限公司加盖公章后生效。</p>
    </section>

    <section class="sign">
      <p>上海曜算智能科技有限公司</p>
      <p>盖章：</p>
      <p>出具日期：%s</p>
    </section>
  </main>
</body>
</html>`,
		cell(request.Id),
		cell(fmt.Sprintf(intro, invoiceDetailBillUser(request))),
		orderRows.String(),
		count,
		cell(invoiceDetailBillMoney(totalMoney)),
		cell(typeSummary),
		cell(timeRange),
		sourceNotes,
		cell(invoiceDetailBillDate(common.GetTimestamp())),
	)
}

func invoiceDetailBillOrderTypeLabel(orderType string) string {
	switch orderType {
	case model.PaymentRecordTypeTopUp:
		return "在线充值"
	case model.PaymentOrderTypeSubscription:
		return "订阅订单"
	case model.PaymentRecordTypeSellableTokenPurchase:
		return "钱包购买令牌"
	case model.InvoiceOrderTypeManualTransfer:
		return "转账"
	default:
		if strings.TrimSpace(orderType) == "" {
			return "-"
		}
		return orderType
	}
}

func invoiceDetailBillPaymentLabel(paymentMethod string) string {
	switch paymentMethod {
	case "alipay":
		return "支付宝"
	case "wxpay":
		return "微信"
	case "stripe":
		return "Stripe"
	case "creem":
		return "Creem"
	case model.PaymentMethodWallet:
		return "钱包余额"
	case model.InvoicePaymentMethodBankTransfer:
		return "银行转账"
	default:
		if strings.TrimSpace(paymentMethod) == "" {
			return "-"
		}
		return paymentMethod
	}
}

func invoiceDetailBillPaymentLabelForItem(item model.InvoiceRequestItem) string {
	method := model.NormalizePaymentMethod(item.PaymentMethod)
	if method == model.InvoicePaymentMethodBankTransfer && strings.TrimSpace(item.TransferBankName) != "" {
		return fmt.Sprintf("银行转账（%s）", strings.TrimSpace(item.TransferBankName))
	}
	actual := model.NormalizePaymentMethod(item.ActualPaymentMethod)
	if actual == "" {
		return invoiceDetailBillPaymentLabel(method)
	}
	label := invoiceDetailBillPaymentLabel(actual)
	switch actual {
	case "wechat_pay", "wxpay":
		label = "微信支付"
	case "card":
		label = "银行卡"
	}
	if method == model.PaymentMethodStripe {
		return label + "（Stripe）"
	}
	return label
}

func invoiceDetailBillTransferParties(item model.InvoiceRequestItem) string {
	payer := strings.TrimSpace(item.PayerName)
	payee := strings.TrimSpace(item.PayeeName)
	if payer != "" && payee != "" {
		return payer + " → " + payee
	}
	if payer != "" {
		return payer
	}
	return payee
}

func invoiceDetailBillBusinessID(item model.InvoiceRequestItem) string {
	if item.SourceType == model.InvoiceSourceTypeManualTransfer || item.OrderType == model.InvoiceOrderTypeManualTransfer || item.OrderId <= 0 {
		return "-"
	}
	return strconv.Itoa(item.OrderId)
}

func invoiceDetailBillSourceWording(request *model.InvoiceRequest) (string, string) {
	manual := request != nil && request.SourceType == model.InvoiceSourceTypeManualTransfer
	if !manual && request != nil {
		for _, item := range request.Items {
			if item.SourceType == model.InvoiceSourceTypeManualTransfer || item.OrderType == model.InvoiceOrderTypeManualTransfer {
				manual = true
				break
			}
		}
	}
	if manual {
		return "兹证明：用户 %s 提交了转账资料。根据申请人提交的银行转账凭证及平台审核结果，相关交易明细如下：",
			`<p>本《曜算平台交易明细证明》所列人工转账信息依据申请人提交的银行转账资料及平台审核记录生成。</p>
      <p>人工转账记录不属于平台支付渠道自动回传订单，不会据此自动增加或扣减用户钱包余额。</p>`
	}
	return "兹证明：用户 %s 于曜算平台存在相关交易记录。根据该用户申请时所选择的交易类型及时间范围，平台系统记录的交易明细如下：",
		`<p>本《曜算平台交易明细证明》仅用于证明用户在其申请范围内，于曜算平台产生的相关支付订单记录。</p>
      <p>本证明所列订单明细依据用户申请时选择的订单及平台系统记录生成，具体筛选条件以用户申请页面选择内容为准。</p>`
}

func invoiceDetailBillCode(item model.InvoiceRequestItem) string {
	platform := strings.TrimSpace(item.TradeNo)
	if item.SourceType == model.InvoiceSourceTypeManualTransfer || item.OrderType == model.InvoiceOrderTypeManualTransfer || item.OrderId <= 0 {
		if platform != "" {
			return platform
		}
		return "-"
	}
	channel := strings.TrimSpace(item.ChannelTradeNo)
	provider := strings.TrimSpace(item.ProviderTradeNo)
	if channel == "" && provider == "" {
		if platform != "" {
			return platform
		}
		return fmt.Sprintf("%s-%d", item.OrderType, item.OrderId)
	}

	// Match formatInvoiceTradeReferences: keep the first label for each value.
	method := model.NormalizePaymentMethod(item.PaymentMethod)
	actual := model.NormalizePaymentMethod(item.ActualPaymentMethod)
	parts := make([]string, 0, 3)
	if channel != "" {
		label := "第三方交易单号："
		switch {
		case actual == "wechat_pay" || actual == "wxpay" || method == "wxpay":
			label = "微信支付交易单号："
		case actual == "alipay" || method == "alipay":
			label = "支付宝交易号："
		}
		parts = append(parts, label+channel)
	}
	if provider != "" && provider != channel {
		label := "商户单号："
		if method == model.PaymentMethodStripe {
			label = "Stripe 单号："
		}
		parts = append(parts, label+provider)
	}
	if platform != "" && platform != provider && platform != channel {
		parts = append(parts, "平台订单号："+platform)
	}
	return strings.Join(parts, "\n")
}

func invoiceDetailBillOrderTime(item model.InvoiceRequestItem) int64 {
	if item.CompleteTime > 0 {
		return item.CompleteTime
	}
	return item.CreateTime
}

func invoiceDetailBillPaymentAmount(item model.InvoiceRequestItem) string {
	if item.Money > 0 {
		return invoiceDetailBillMoney(item.Money)
	}
	return invoiceDetailBillMoney(0)
}

func invoiceDetailBillMoney(value float64) string {
	return fmt.Sprintf("¥%.2f", value)
}

func invoiceDetailBillTime(value int64) string {
	if value <= 0 {
		return "-"
	}
	return time.Unix(value, 0).In(time.FixedZone("CST", 8*3600)).Format("2006-01-02 15:04:05")
}

func invoiceDetailBillDate(value int64) string {
	if value <= 0 {
		return "-"
	}
	return time.Unix(value, 0).In(time.FixedZone("CST", 8*3600)).Format("2006年1月2日")
}

func invoiceDetailBillUser(request *model.InvoiceRequest) string {
	if strings.TrimSpace(request.Username) != "" {
		displayName := ""
		if strings.TrimSpace(request.DisplayName) != "" && request.DisplayName != request.Username {
			displayName = " / " + strings.TrimSpace(request.DisplayName)
		}
		return fmt.Sprintf("%s%s（用户 ID：%d）", request.Username, displayName, request.UserId)
	}
	if request.UserId > 0 {
		return fmt.Sprintf("用户 ID：%d", request.UserId)
	}
	return "-"
}

func invoiceDetailBillTypeSummaryText(byType map[string]invoiceDetailBillTypeSummary) string {
	if len(byType) == 0 {
		return "-"
	}
	keys := make([]string, 0, len(byType))
	for orderType := range byType {
		keys = append(keys, orderType)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(byType))
	for _, orderType := range keys {
		stats := byType[orderType]
		if stats.Count <= 0 {
			continue
		}
		part := fmt.Sprintf("%s %d 笔", invoiceDetailBillOrderTypeLabel(orderType), stats.Count)
		if stats.Money > 0 {
			part += fmt.Sprintf("，金额合计 %s", invoiceDetailBillMoney(stats.Money))
		}
		parts = append(parts, part)
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, "；")
}

func downloadInvoiceFile(c *gin.Context, request *model.InvoiceRequest) {
	if request == nil || request.Status != model.InvoiceStatusInvoiced || strings.TrimSpace(request.InvoiceFilePath) == "" {
		common.ApiErrorMsg(c, "发票 PDF 不存在")
		return
	}
	if _, err := os.Stat(request.InvoiceFilePath); err != nil {
		common.ApiErrorMsg(c, "发票 PDF 不存在")
		return
	}
	filename := request.InvoiceFileName
	if filename == "" {
		filename = fmt.Sprintf("invoice-%d.pdf", request.Id)
	}
	c.Header("Content-Type", "application/pdf")
	c.Header("Content-Disposition", fmt.Sprintf(`inline; filename="%s"`, strings.ReplaceAll(filename, `"`, "")))
	c.File(request.InvoiceFilePath)
}
