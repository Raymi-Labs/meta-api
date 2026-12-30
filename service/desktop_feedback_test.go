package service

import (
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/require"
)

func validFeedback() dto.DesktopFeedbackRequest {
	return dto.DesktopFeedbackRequest{ReportID: "a7149591-4139-4c52-a0a2-1fa4ae45958b", Description: "模型切换失败", AppVersion: "0.1.108", Platform: "macos", Context: dto.DesktopFeedbackContext{View: "home", Tool: "dsh"}, Errors: []dto.DesktopFeedbackError{{OccurredAt: "2026-10-26T01:00:00Z", Source: "toast", Message: "error sending request"}}}
}

func TestDesktopFeedbackValidationAndRedaction(t *testing.T) {
	for name, mutate := range map[string]func(*dto.DesktopFeedbackRequest){
		"control":       func(r *dto.DesktopFeedbackRequest) { r.Description = "invalid\x00text" },
		"error-control": func(r *dto.DesktopFeedbackRequest) { r.Errors[0].Message = "bad\u0085text" },
		"empty":         func(r *dto.DesktopFeedbackRequest) { r.Description = "  " },
		"long":          func(r *dto.DesktopFeedbackRequest) { r.Description = strings.Repeat("中", 4001) },
		"bad-id":        func(r *dto.DesktopFeedbackRequest) { r.ReportID = "not-uuid" },
		"nil-id":        func(r *dto.DesktopFeedbackRequest) { r.ReportID = "00000000-0000-0000-0000-000000000000" },
		"version":       func(r *dto.DesktopFeedbackRequest) { r.AppVersion = "path/name" },
		"platform":      func(r *dto.DesktopFeedbackRequest) { r.Platform = "windows11" },
		"view":          func(r *dto.DesktopFeedbackRequest) { r.Context.View = "https://private-url" },
		"too-many":      func(r *dto.DesktopFeedbackRequest) { r.Errors = make([]dto.DesktopFeedbackError, 11) },
		"error-long":    func(r *dto.DesktopFeedbackRequest) { r.Errors[0].Message = strings.Repeat("中", 2001) },
		"error-time":    func(r *dto.DesktopFeedbackRequest) { r.Errors[0].OccurredAt = "yesterday" },
		"error-source":  func(r *dto.DesktopFeedbackRequest) { r.Errors[0].Source = "private/source" },
	} {
		t.Run(name, func(t *testing.T) {
			r := validFeedback()
			mutate(&r)
			_, err := NormalizeDesktopFeedback(r, 7, time.Now())
			require.Error(t, err)
		})
	}
	r := validFeedback()
	r.Description = strings.Repeat("中", 4000)
	r.Errors[0].Message = strings.Repeat("中", 2000)
	row, err := NormalizeDesktopFeedback(r, 7, time.Now())
	require.NoError(t, err)
	require.Equal(t, 7, row.UserID)
	_, err = NormalizeDesktopFeedback(r, 0, time.Now())
	require.Error(t, err)
	raw := "Authorization: Bearer auth-secret\n{\"tokens\":[\"nested-secret\"]}\npassword='password-secret'\nhttps://login:pass@example.com/api/models?group=group-secret#fragment-secret\n/Users/alice/project/name\nC:\\Users\\alice\\secret.txt\nalice@example.com\nsk-opaquecredential\n-----BEGIN PRIVATE KEY-----\nkeycontents\n-----END PRIVATE KEY-----"
	redacted := RedactDesktopFeedbackText(raw, 4000)
	for _, secret := range []string{"auth-secret", "nested-secret", "password-secret", "login:pass", "group-secret", "fragment-secret", "alice", "opaquecredential", "keycontents"} {
		require.NotContains(t, redacted, secret)
	}
	require.Equal(t, "https://example.com/api/models", RedactDesktopFeedbackText("https://login:pass@example.com/api/models?group=group-secret#fragment-secret", 2000))
}

func TestDesktopFeedbackMultilineSecrets(t *testing.T) {
	for _, raw := range []string{
		"{\"tokens\": [\n\"opaque-secret\"\n]}",
		"failure {\"tokens\": [\n\"opaque-secret\"\n]}",
		"password=\"\nopaque-secret\n\"",
		"{\"auth\":{\"nested\":\"opaque-secret\"}}",
	} {
		require.NotContains(t, RedactDesktopFeedbackText(raw, 4000), "opaque-secret")
	}
}

func TestBuildDesktopFeedbackTicketDraft(t *testing.T) {
	encodedErrors, err := common.Marshal([]dto.DesktopFeedbackError{
		{OccurredAt: "2026-10-26T01:00:00Z", Source: "toast", Message: "request failed with ```fenced``` text"},
		{OccurredAt: "2026-10-26T01:01:00Z", Source: "ipc", Message: "timeout waiting for upstream"},
	})
	require.NoError(t, err)
	row := &model.DesktopFeedback{
		ID:          11,
		UserID:      7,
		ReportID:    "a7149591-4139-4c52-a0a2-1fa4ae45958b",
		Description: "\n  \t 模型切换失败\x00详情 \n第二行补充说明",
		AppVersion:  "0.1.108",
		Platform:    "macos",
		View:        "home",
		Tool:        "dsh",
		Errors:      string(encodedErrors),
		Status:      model.DesktopFeedbackPending,
		TicketID:    42,
		CreatedAt:   1792976400,
	}

	detail, err := DesktopFeedbackDetail(row)
	require.NoError(t, err)
	require.Equal(t, 42, detail.TicketID)

	subject, body, err := BuildDesktopFeedbackTicketDraft(row)
	require.NoError(t, err)
	require.True(t, model.ValidTicketSubject(subject))
	require.True(t, model.ValidTicketMessageBody(body))
	require.Equal(t, -1, strings.IndexFunc(subject, unicode.IsControl))
	require.Equal(t, "[客户端反馈 #11] 模型切换失败 详情", subject)
	require.Contains(t, body, "反馈编号")
	require.Contains(t, body, "0.1.108")
	require.Contains(t, body, "macos")
	require.Contains(t, body, "home / dsh")
	require.Contains(t, body, "第二行补充说明")
	require.Contains(t, body, "````text\nrequest failed with ```fenced``` text\n````")
	require.Contains(t, body, "timeout waiting for upstream")

	// Oversized description (4000 runes) + 10 oversized errors (2000 runes each) must stay <= 5000 runes.
	hugeErrors := make([]dto.DesktopFeedbackError, 10)
	for i := range hugeErrors {
		hugeErrors[i] = dto.DesktopFeedbackError{
			OccurredAt: "2026-10-26T01:00:00Z",
			Source:     "ipc",
			Message:    strings.Repeat("错", 1990) + "```tail```",
		}
	}
	hugeEncoded, err := common.Marshal(hugeErrors)
	require.NoError(t, err)
	hugeRow := &model.DesktopFeedback{
		ID:          99,
		UserID:      7,
		Description: strings.Repeat("问", 4000),
		AppVersion:  "0.1.109",
		Platform:    "windows",
		View:        "settings",
		Tool:        "mcode",
		Errors:      string(hugeEncoded),
		CreatedAt:   1792976400,
	}
	hugeSubject, hugeBody, err := BuildDesktopFeedbackTicketDraft(hugeRow)
	require.NoError(t, err)
	require.Equal(t, 100, utf8.RuneCountInString(hugeSubject))
	require.True(t, strings.HasSuffix(hugeSubject, "…"))
	require.True(t, model.ValidTicketSubject(hugeSubject))
	require.True(t, model.ValidTicketMessageBody(hugeBody))
	require.LessOrEqual(t, utf8.RuneCountInString(hugeBody), 5000)
	require.Contains(t, hugeBody, "完整描述请查看客户端反馈 #99")
	require.Contains(t, hugeBody, "完整详情请查看客户端反馈 #99")

	// Short description + huge errors keeps the entire description intact.
	shortDescRow := *hugeRow
	shortDescRow.Description = "简短的复现步骤描述"
	_, shortDescBody, err := BuildDesktopFeedbackTicketDraft(&shortDescRow)
	require.NoError(t, err)
	require.LessOrEqual(t, utf8.RuneCountInString(shortDescBody), 5000)
	require.Contains(t, shortDescBody, "简短的复现步骤描述")
	require.NotContains(t, shortDescBody, "完整描述请查看")

	// 4000-rune description with no errors keeps the entire description intact.
	noErrRow := *hugeRow
	noErrRow.Errors = "[]"
	_, noErrBody, err := BuildDesktopFeedbackTicketDraft(&noErrRow)
	require.NoError(t, err)
	require.LessOrEqual(t, utf8.RuneCountInString(noErrBody), 5000)
	require.Contains(t, noErrBody, strings.Repeat("问", 4000))
}
