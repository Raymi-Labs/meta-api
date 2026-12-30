package service

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/google/uuid"
)

var desktopFeedbackIdentifier = regexp.MustCompile(`^[a-zA-Z0-9._-]{0,64}$`)
var desktopFeedbackVersion = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+_-]{0,31}$`)
var desktopFeedbackHeaders = regexp.MustCompile(`(?im)(?:\b(?:proxy-)?authorization|\bset-cookie|\bcookie|\bx-api-key)\s*[:=][^\r\n]+`)
var desktopFeedbackNamedSecret = regexp.MustCompile(`(?is)(?:\\?["'])?\b(?:api[_ -]?keys?|access[_ -]?tokens?|refresh[_ -]?tokens?|session[_ -]?(?:id|tokens?)|client[_ -]?secret|credentials?|password|passwd|secret|tokens?|auth|pwd)(?:\\?["'])?\s*[:=].*$`)
var desktopFeedbackAuth = regexp.MustCompile(`(?i)\b(?:Bearer|Basic|Token|ApiKey)\s+[^\s"',}\]]+`)
var desktopFeedbackSecret = regexp.MustCompile(`(?i)(?:sk-[a-z0-9._~+/=-]{6,}|github_pat_[a-z0-9_]{6,}|gh[pousr]_[a-z0-9_]{6,}|AIza[a-z0-9_-]{8,}|eyJ[a-z0-9_-]+\.[a-z0-9_-]+\.[a-z0-9_-]+)`)
var desktopFeedbackPath = regexp.MustCompile(`(?i)(?:\b[a-z]:[\\/]|/(?:Users|home|private|tmp|var)/|~/|\\\\)[^\r\n"'<>]+`)
var desktopFeedbackPrivateKey = regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?(?:-----END [A-Z ]*PRIVATE KEY-----|$)`)

func ValidDesktopFeedbackPlatform(value string) bool {
	return value == "windows" || value == "macos" || value == "linux" || value == "unknown"
}

// Bounded input is required before this defense-in-depth redaction. It is not a
// promise to identify arbitrary secrets in prose; the client also previews it.
func RedactDesktopFeedbackText(value string, limit int) string {
	// First preserve useful JSON fields while replacing the entire value of a
	// sensitive key, including arrays and nested objects. An invalid/truncated
	// JSON fragment falls through to conservative tail omission below.
	var structured interface{}
	if common.UnmarshalJsonStr(value, &structured) == nil {
		redactDesktopFeedbackObject(structured)
		if encoded, err := common.Marshal(structured); err == nil {
			value = string(encoded)
		}
	}
	value = desktopFeedbackPrivateKey.ReplaceAllString(value, "[REDACTED]")
	value = desktopFeedbackHeaders.ReplaceAllString(value, "[REDACTED]")
	value = desktopFeedbackNamedSecret.ReplaceAllString(value, "[REDACTED]")
	value = desktopFeedbackAuth.ReplaceAllString(value, "[REDACTED]")
	value = desktopFeedbackSecret.ReplaceAllString(value, "[REDACTED]")
	value = contentSafetyURLPattern.ReplaceAllStringFunc(value, func(raw string) string {
		parsed, err := url.Parse(raw)
		if err != nil || parsed.Host == "" {
			return "[REDACTED URL]"
		}
		parsed.User, parsed.RawQuery, parsed.Fragment = nil, "", ""
		parsed.ForceQuery = false
		return parsed.String()
	})
	value = contentSafetyEmailPattern.ReplaceAllString(value, "[REDACTED EMAIL]")
	value = desktopFeedbackPath.ReplaceAllString(value, "[REDACTED PATH]")
	return truncateContentSafetyText(strings.TrimSpace(value), limit)
}

func redactDesktopFeedbackObject(value interface{}) {
	switch item := value.(type) {
	case map[string]interface{}:
		for key, child := range item {
			normalized := strings.ToLower(strings.Map(func(r rune) rune {
				if r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' {
					return r
				}
				return -1
			}, key))
			normalized = strings.TrimSuffix(normalized, "s")
			switch normalized {
			case "key", "apikey", "accesskey", "secretkey", "privatekey", "clientsecret", "token", "accesstoken", "refreshtoken", "sessiontoken", "sessionid", "authorization", "auth", "password", "passwd", "secret", "credential", "cookie", "pwd":
				item[key] = "[REDACTED]"
			default:
				redactDesktopFeedbackObject(child)
			}
		}
	case []interface{}:
		for _, child := range item {
			redactDesktopFeedbackObject(child)
		}
	}
}

func validDesktopFeedbackText(value string) bool {
	if !utf8.ValidString(value) {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return false
		}
	}
	return true
}

func NormalizeDesktopFeedback(request dto.DesktopFeedbackRequest, userID int, now time.Time) (*model.DesktopFeedback, error) {
	invalid := errors.New("反馈内容无效，请检查描述、版本及错误信息长度")
	parsed, err := uuid.Parse(request.ReportID)
	if err != nil || parsed == uuid.Nil || !strings.EqualFold(parsed.String(), request.ReportID) || userID <= 0 {
		return nil, invalid
	}
	request.Description = strings.TrimSpace(request.Description)
	if !validDesktopFeedbackText(request.Description) || utf8.RuneCountInString(request.Description) < 1 || utf8.RuneCountInString(request.Description) > 4000 ||
		!desktopFeedbackVersion.MatchString(request.AppVersion) || !ValidDesktopFeedbackPlatform(request.Platform) ||
		!desktopFeedbackIdentifier.MatchString(request.Context.View) || !desktopFeedbackIdentifier.MatchString(request.Context.Tool) || len(request.Errors) > 10 {
		return nil, invalid
	}
	errorsToStore := make([]dto.DesktopFeedbackError, 0, len(request.Errors))
	for _, item := range request.Errors {
		at, err := time.Parse(time.RFC3339, item.OccurredAt)
		if err != nil || len(item.OccurredAt) > 40 || !desktopFeedbackIdentifier.MatchString(item.Source) || !validDesktopFeedbackText(item.Message) || utf8.RuneCountInString(item.Message) > 2000 {
			return nil, invalid
		}
		errorsToStore = append(errorsToStore, dto.DesktopFeedbackError{
			OccurredAt: at.UTC().Format(time.RFC3339), Source: item.Source, Message: RedactDesktopFeedbackText(item.Message, 2000),
		})
	}
	encoded, err := common.Marshal(errorsToStore)
	if err != nil {
		return nil, err
	}
	return &model.DesktopFeedback{
		UserID: userID, ReportID: parsed.String(), Description: RedactDesktopFeedbackText(request.Description, 4000),
		AppVersion: request.AppVersion, Platform: request.Platform, View: request.Context.View, Tool: request.Context.Tool,
		Errors: string(encoded), Status: model.DesktopFeedbackPending, CreatedAt: now.Unix(), UpdatedAt: now.Unix(),
	}, nil
}

func DesktopFeedbackDetail(row *model.DesktopFeedback) (*dto.DesktopFeedbackDetail, error) {
	items := make([]dto.DesktopFeedbackError, 0)
	if strings.TrimSpace(row.Errors) != "" {
		if err := common.UnmarshalJsonStr(row.Errors, &items); err != nil {
			return nil, err
		}
	}
	return &dto.DesktopFeedbackDetail{
		DesktopFeedbackReceipt: dto.DesktopFeedbackReceipt{ID: row.ID, Status: row.Status, CreatedAt: row.CreatedAt},
		DesktopFeedbackRequest: dto.DesktopFeedbackRequest{
			ReportID: row.ReportID, Description: row.Description, AppVersion: row.AppVersion, Platform: row.Platform,
			Context: dto.DesktopFeedbackContext{View: row.View, Tool: row.Tool}, Errors: items,
		},
		UserID: row.UserID, TicketID: row.TicketID, UpdatedAt: row.UpdatedAt,
	}, nil
}

const (
	desktopFeedbackTicketSubjectLimit = 100
	desktopFeedbackTicketBodyLimit    = 5000
	desktopFeedbackTicketDescCap      = 2800
)

func sanitizeTicketLine(value string) string {
	cleaned := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, value)
	return strings.Join(strings.Fields(cleaned), " ")
}

func sanitizeTicketBlock(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return -1
		}
		return r
	}, value)
}

func desktopFeedbackOrDash(value string) string {
	if value == "" {
		return "-"
	}
	return value
}

func desktopFeedbackInlineCode(value string) string {
	return strings.ReplaceAll(desktopFeedbackOrDash(sanitizeTicketLine(value)), "`", "'")
}

func desktopFeedbackCodeFence(content string) string {
	maxRun, current := 0, 0
	for _, r := range content {
		if r == '`' {
			current++
			if current > maxRun {
				maxRun = current
			}
		} else {
			current = 0
		}
	}
	if maxRun < 3 {
		return "```"
	}
	return strings.Repeat("`", maxRun+1)
}

func fitRunesWithSuffix(value string, maxRunes int, suffix string) string {
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(value)
	if len(runes) <= maxRunes {
		return value
	}
	suffixRunes := []rune(suffix)
	if len(suffixRunes) >= maxRunes {
		return string(suffixRunes[:maxRunes])
	}
	return strings.TrimRightFunc(string(runes[:maxRunes-len(suffixRunes)]), unicode.IsSpace) + suffix
}

func formatDesktopFeedbackErrorEntry(index int, item dto.DesktopFeedbackError, maxMessageRunes int) string {
	occurredAt := desktopFeedbackInlineCode(item.OccurredAt)
	source := desktopFeedbackInlineCode(item.Source)
	msg := strings.TrimSpace(sanitizeTicketBlock(item.Message))
	if msg == "" {
		msg = "-"
	}
	if maxMessageRunes > 0 && utf8.RuneCountInString(msg) > maxMessageRunes {
		msg = fitRunesWithSuffix(msg, maxMessageRunes, "…")
	}
	fence := desktopFeedbackCodeFence(msg)
	return fmt.Sprintf("%d. `%s` · `%s`\n%stext\n%s\n%s", index, occurredAt, source, fence, msg, fence)
}

func BuildDesktopFeedbackTicketDraft(row *model.DesktopFeedback) (string, string, error) {
	if row == nil {
		return "", "", errors.New("反馈记录无效")
	}
	items := make([]dto.DesktopFeedbackError, 0)
	if strings.TrimSpace(row.Errors) != "" {
		if err := common.UnmarshalJsonStr(row.Errors, &items); err != nil {
			return "", "", err
		}
	}

	prefix := fmt.Sprintf("[客户端反馈 #%d] ", row.ID)
	summary := ""
	for _, line := range strings.Split(row.Description, "\n") {
		if candidate := sanitizeTicketLine(line); candidate != "" {
			summary = candidate
			break
		}
	}
	if summary == "" {
		summary = sanitizeTicketLine(row.Description)
	}
	subject := fmt.Sprintf("客户端反馈 #%d", row.ID)
	if summary != "" {
		subject = fitRunesWithSuffix(prefix+summary, desktopFeedbackTicketSubjectLimit, "…")
	}

	createdAt := "-"
	if row.CreatedAt > 0 {
		createdAt = time.Unix(row.CreatedAt, 0).UTC().Format(time.RFC3339)
	}
	header := fmt.Sprintf(
		"已由客户端反馈 #%d 生成工单，方便后续跟进与沟通。\n\n"+
			"- **反馈编号**：#%d\n"+
			"- **客户端版本**：%s\n"+
			"- **操作系统**：%s\n"+
			"- **页面 / 工具**：%s / %s\n"+
			"- **提交时间**：%s",
		row.ID,
		row.ID,
		desktopFeedbackOrDash(sanitizeTicketLine(row.AppVersion)),
		desktopFeedbackOrDash(sanitizeTicketLine(row.Platform)),
		desktopFeedbackOrDash(sanitizeTicketLine(row.View)),
		desktopFeedbackOrDash(sanitizeTicketLine(row.Tool)),
		createdAt,
	)

	const descHeading = "\n\n### 问题描述\n\n"
	desc := strings.TrimSpace(sanitizeTicketBlock(row.Description))
	if desc == "" {
		desc = "-"
	}

	var fullErrorsSection string
	if len(items) > 0 {
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("\n\n### 错误摘要（共 %d 条）\n\n", len(items)))
		for i, item := range items {
			if i > 0 {
				sb.WriteString("\n\n")
			}
			sb.WriteString(formatDesktopFeedbackErrorEntry(i+1, item, 0))
		}
		fullErrorsSection = sb.String()
	}

	fullBody := header + descHeading + desc + fullErrorsSection
	if utf8.RuneCountInString(fullBody) <= desktopFeedbackTicketBodyLimit {
		return subject, fullBody, nil
	}

	descNotice := fmt.Sprintf("\n…（完整描述请查看客户端反馈 #%d）", row.ID)
	baseRunes := utf8.RuneCountInString(header) + utf8.RuneCountInString(descHeading)
	if len(items) == 0 {
		descBudget := desktopFeedbackTicketBodyLimit - baseRunes
		return subject, header + descHeading + fitRunesWithSuffix(desc, descBudget, descNotice), nil
	}

	errorsFullRunes := utf8.RuneCountInString(fullErrorsSection)
	descBudget := desktopFeedbackTicketDescCap
	if baseRunes+errorsFullRunes < desktopFeedbackTicketBodyLimit {
		descBudget = desktopFeedbackTicketBodyLimit - baseRunes - errorsFullRunes
	}
	fittedDesc := fitRunesWithSuffix(desc, descBudget, descNotice)
	bodyPrefix := header + descHeading + fittedDesc
	remaining := desktopFeedbackTicketBodyLimit - utf8.RuneCountInString(bodyPrefix)
	if errorsFullRunes <= remaining {
		return subject, bodyPrefix + fullErrorsSection, nil
	}

	errHeading := fmt.Sprintf("\n\n### 错误摘要（共 %d 条）\n\n", len(items))
	buildNotice := func(omitted int, truncated bool) string {
		if omitted > 0 {
			return fmt.Sprintf("\n\n…（另有 %d 条错误已省略，完整详情请查看客户端反馈 #%d）", omitted, row.ID)
		}
		if truncated {
			return fmt.Sprintf("\n\n…（超长错误已截断，完整详情请查看客户端反馈 #%d）", row.ID)
		}
		return ""
	}

	var errBuilder strings.Builder
	errBuilder.WriteString(errHeading)
	used := utf8.RuneCountInString(errHeading)
	included := 0
	truncated := false
	omitted := 0

	for i, item := range items {
		sep := ""
		if included > 0 {
			sep = "\n\n"
		}
		restAfter := len(items) - i - 1
		tailNotice := buildNotice(restAfter, false)
		entry := formatDesktopFeedbackErrorEntry(i+1, item, 0)
		needed := utf8.RuneCountInString(sep) + utf8.RuneCountInString(entry) + utf8.RuneCountInString(tailNotice)
		if used+needed <= remaining {
			errBuilder.WriteString(sep)
			errBuilder.WriteString(entry)
			used += utf8.RuneCountInString(sep) + utf8.RuneCountInString(entry)
			included++
			continue
		}

		// Try fitting a truncated version of this entry if enough space remains.
		truncNotice := buildNotice(restAfter, true)
		shell := formatDesktopFeedbackErrorEntry(i+1, dto.DesktopFeedbackError{
			OccurredAt: item.OccurredAt,
			Source:     item.Source,
			Message:    "x",
		}, 0)
		// Account for potential longer fence if message has backticks.
		shellRunes := utf8.RuneCountInString(sep) + utf8.RuneCountInString(shell) + 8 + utf8.RuneCountInString(truncNotice)
		availableForMsg := remaining - used - shellRunes
		if availableForMsg >= 40 {
			partial := formatDesktopFeedbackErrorEntry(i+1, item, availableForMsg)
			if used+utf8.RuneCountInString(sep)+utf8.RuneCountInString(partial)+utf8.RuneCountInString(truncNotice) <= remaining {
				errBuilder.WriteString(sep)
				errBuilder.WriteString(partial)
				used += utf8.RuneCountInString(sep) + utf8.RuneCountInString(partial)
				included++
				truncated = true
				omitted = restAfter
				break
			}
		}
		omitted = len(items) - i
		break
	}

	notice := buildNotice(omitted, truncated)
	if notice != "" && used+utf8.RuneCountInString(notice) <= remaining {
		errBuilder.WriteString(notice)
	}
	result := bodyPrefix + errBuilder.String()
	if utf8.RuneCountInString(result) > desktopFeedbackTicketBodyLimit {
		result = fitRunesWithSuffix(result, desktopFeedbackTicketBodyLimit, "…")
	}
	return subject, result, nil
}
