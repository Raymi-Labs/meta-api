package service

import (
	"context"
	"errors"
	"fmt"
	"html"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/system_setting"
)

const PartnerApplicationNotificationType = "partner_application_new"

var ErrPartnerApplicationInvalid = errors.New("供货商申请内容无效")

func invalidPartnerApplication(message string) error {
	return fmt.Errorf("%w: %s", ErrPartnerApplicationInvalid, message)
}

var partnerApplicationSecretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\bsk-(?:ant-|proj-|or-v1-|live-|test-)?[a-z0-9._-]{20,}`),
	regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{20,}`),
	regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9_]{20,}|github_pat_[A-Za-z0-9_]{20,})`),
	regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`),
	regexp.MustCompile(`\b(?:xox[baprs]-[A-Za-z0-9-]{20,}|xai-[A-Za-z0-9_-]{20,})`),
	regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{16,}`),
	regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`),
	regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`),
}

var partnerApplicationContactTypes = map[string]struct{}{
	"wechat": {}, "telegram": {}, "qq": {}, "email": {}, "phone": {}, "x": {}, "other": {},
}

var partnerApplicationPlatforms = map[string]struct{}{
	"openai": {}, "anthropic": {}, "gemini": {}, "vertex": {}, "azure": {}, "aws": {},
	"deepseek": {}, "xai": {}, "openrouter": {}, "aliyun": {}, "volcengine": {},
	"zhipu": {}, "moonshot": {}, "minimax": {}, "siliconflow": {}, "mistral": {},
	"cohere": {}, "midjourney": {}, "suno": {}, "kling": {}, "other": {},
}

func ValidPartnerApplicationContactType(contactType string) bool {
	_, ok := partnerApplicationContactTypes[contactType]
	return ok
}

func ValidPartnerApplicationPlatform(platform string) bool {
	_, ok := partnerApplicationPlatforms[platform]
	return ok
}

func ContainsPartnerSecret(text string) bool {
	for _, pattern := range partnerApplicationSecretPatterns {
		if pattern.MatchString(text) {
			return true
		}
	}
	return false
}

func NormalizePartnerApplication(input dto.CreatePartnerApplicationRequest, userID int, now time.Time) (*model.PartnerApplication, error) {
	input.SiteName = strings.TrimSpace(input.SiteName)
	input.SiteURL = strings.TrimSpace(input.SiteURL)
	input.ContactType = strings.ToLower(strings.TrimSpace(input.ContactType))
	input.Contact = strings.TrimSpace(input.Contact)
	input.Note = strings.TrimSpace(input.Note)
	if input.ContactType == "" {
		input.ContactType = "wechat"
	}

	if !validPartnerText(input.SiteName, 1, 100, false) {
		return nil, invalidPartnerApplication("站点名称长度应为 1 到 100 个字符，且不能包含控制字符")
	}
	if !validPartnerText(input.SiteURL, 0, 500, false) {
		return nil, invalidPartnerApplication("站点地址无效")
	}
	if input.SiteURL != "" {
		parsed, err := url.Parse(input.SiteURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.Hostname() == "" || parsed.User != nil {
			return nil, invalidPartnerApplication("站点地址仅支持有效的 http 或 https 地址，且不能包含账号密码")
		}
	}
	if !ValidPartnerApplicationContactType(input.ContactType) {
		return nil, invalidPartnerApplication("联系方式类型无效")
	}
	if !validPartnerText(input.Contact, 1, 200, false) {
		return nil, invalidPartnerApplication("联系方式长度应为 1 到 200 个字符，且不能包含控制字符")
	}
	if !validPartnerText(input.Note, 0, 1000, true) {
		return nil, invalidPartnerApplication("备注最多 1000 个字符，且不能包含控制字符")
	}
	if len(input.Groups) < 1 || len(input.Groups) > 20 {
		return nil, invalidPartnerApplication("可提供的分组数量应为 1 到 20 个")
	}

	groups := make([]dto.PartnerApplicationGroup, 0, len(input.Groups))
	platformSet := make(map[string]struct{})
	for index, groupInput := range input.Groups {
		ratio := 1.0
		if groupInput.Ratio != nil {
			ratio = *groupInput.Ratio
		}
		group := dto.PartnerApplicationGroup{
			Name: groupInput.Name, Platform: groupInput.Platform, Ratio: ratio,
			Models: groupInput.Models, Description: groupInput.Description,
		}
		group.Name = strings.TrimSpace(group.Name)
		group.Platform = strings.ToLower(strings.TrimSpace(group.Platform))
		group.Description = strings.TrimSpace(group.Description)
		if !validPartnerText(group.Name, 1, 80, false) {
			return nil, invalidPartnerApplication(fmt.Sprintf("第 %d 个分组名称长度应为 1 到 80 个字符，且不能包含控制字符", index+1))
		}
		if !ValidPartnerApplicationPlatform(group.Platform) {
			return nil, invalidPartnerApplication(fmt.Sprintf("第 %d 个分组的平台无效", index+1))
		}
		if math.IsNaN(group.Ratio) || math.IsInf(group.Ratio, 0) || group.Ratio <= 0 || group.Ratio > 1000 {
			return nil, invalidPartnerApplication(fmt.Sprintf("第 %d 个分组倍率必须大于 0 且不超过 1000", index+1))
		}
		if len(group.Models) > 30 {
			return nil, invalidPartnerApplication(fmt.Sprintf("第 %d 个分组最多填写 30 个主要模型", index+1))
		}
		models := make([]string, 0, len(group.Models))
		seenModels := make(map[string]struct{}, len(group.Models))
		for _, modelName := range group.Models {
			modelName = strings.TrimSpace(modelName)
			if modelName == "" {
				continue
			}
			if !validPartnerText(modelName, 1, 100, false) {
				return nil, invalidPartnerApplication(fmt.Sprintf("第 %d 个分组的主要模型名称无效", index+1))
			}
			if _, exists := seenModels[modelName]; exists {
				continue
			}
			seenModels[modelName] = struct{}{}
			models = append(models, modelName)
		}
		if !validPartnerText(group.Description, 0, 500, true) {
			return nil, invalidPartnerApplication(fmt.Sprintf("第 %d 个分组说明最多 500 个字符，且不能包含控制字符", index+1))
		}
		group.Models = models
		groups = append(groups, group)
		platformSet[group.Platform] = struct{}{}
	}

	if ContainsPartnerSecret(partnerApplicationSearchText(input, groups)) {
		return nil, invalidPartnerApplication("请勿提交 API 密钥、访问令牌或私钥")
	}

	platforms := make([]string, 0, len(platformSet))
	for platform := range platformSet {
		platforms = append(platforms, platform)
	}
	sort.Strings(platforms)
	platformIndex := "," + strings.Join(platforms, ",") + ","
	groupsJSON, err := common.Marshal(groups)
	if err != nil {
		return nil, errors.New("分组信息格式无效")
	}

	return &model.PartnerApplication{
		UserID: userID, SiteName: input.SiteName, SiteURL: input.SiteURL,
		ContactType: input.ContactType, Contact: input.Contact, Note: input.Note,
		GroupsJSON: string(groupsJSON), Platforms: platformIndex,
		Status: model.PartnerApplicationPending, AdminNote: "", CreatedAt: now.Unix(), UpdatedAt: now.Unix(),
	}, nil
}

func SubmitPartnerApplication(ctx context.Context, input dto.CreatePartnerApplicationRequest, userID int, now time.Time) (*model.PartnerApplication, error) {
	row, err := NormalizePartnerApplication(input, userID, now)
	if err != nil {
		return nil, err
	}
	if err := model.CreatePartnerApplication(ctx, row, now); err != nil {
		return nil, err
	}
	NotifyPartnerApplicationCreated(row.ID, row.SiteName, len(input.Groups))
	return row, nil
}

func NormalizePartnerApplicationAdminNote(note string) (string, error) {
	note = strings.TrimSpace(note)
	if !validPartnerText(note, 0, 500, true) {
		return "", invalidPartnerApplication("管理员备注最多 500 个字符，且不能包含控制字符")
	}
	return note, nil
}

func PartnerApplicationUserView(row *model.PartnerApplication) (dto.PartnerApplicationUserView, error) {
	return model.PartnerApplicationUserView(row)
}

func PartnerApplicationAdminView(row *model.PartnerApplicationAdminRecord) (dto.PartnerApplicationAdminView, error) {
	return model.PartnerApplicationAdminView(row)
}

func NotifyPartnerApplicationCreated(id int64, siteName string, groupCount int) {
	queueTicketNotification(func() {
		root := model.GetRootUser()
		if root == nil || root.Id <= 0 || root.Status != common.UserStatusEnabled || root.Role != common.RoleRootUser {
			return
		}
		settings := root.GetSetting()
		medium := settings.NotifyType
		if medium == "" {
			medium = dto.NotifyTypeEmail
		}
		link := fmt.Sprintf("%s/console/ticket-admin?tab=partner&id=%d", strings.TrimRight(system_setting.ServerAddress, "/"), id)
		content := fmt.Sprintf("收到新的供货商申请 #%d\n站点：%s\n分组数：%d\n处理链接：%s", id, siteName, groupCount, link)
		if medium == dto.NotifyTypeEmail {
			content = strings.ReplaceAll(html.EscapeString(content), "\n", "<br/>")
		}
		sendTicketNotification(root.Id, root.Email, settings, dto.NewNotify(PartnerApplicationNotificationType, "新供货商申请", content, nil))
	})
}

func partnerApplicationSearchText(input dto.CreatePartnerApplicationRequest, groups []dto.PartnerApplicationGroup) string {
	parts := []string{input.SiteName, input.SiteURL, input.ContactType, input.Contact, input.Note}
	for _, group := range groups {
		parts = append(parts, group.Name, group.Platform, group.Description)
		parts = append(parts, group.Models...)
	}
	return strings.Join(parts, "\n")
}

func validPartnerText(value string, minLength, maxLength int, allowMultiline bool) bool {
	if !utf8.ValidString(value) {
		return false
	}
	length := len([]rune(value))
	if length < minLength || length > maxLength {
		return false
	}
	for _, r := range value {
		if !unicode.IsControl(r) {
			continue
		}
		if allowMultiline && (r == '\n' || r == '\r' || r == '\t') {
			continue
		}
		return false
	}
	return true
}
