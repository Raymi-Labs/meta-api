package service

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/require"
)

func float64Pointer(value float64) *float64 { return &value }

func validPartnerApplicationInput() dto.CreatePartnerApplicationRequest {
	return dto.CreatePartnerApplicationRequest{
		SiteName: "示例站点", SiteURL: "https://example.com", Contact: "sk-zhangsan", Note: "支持外接\n并发充足",
		Groups: []dto.PartnerApplicationGroupInput{{Name: "默认组", Platform: "openai", Ratio: float64Pointer(1.25), Models: []string{" gpt-4.1 ", "gpt-4.1", ""}, Description: "可外接\t支持蒸馏"}},
	}
}

func TestNormalizePartnerApplication(t *testing.T) {
	now := time.Unix(1_765_000_000, 0)
	row, err := NormalizePartnerApplication(validPartnerApplicationInput(), 42, now)
	require.NoError(t, err)
	require.Equal(t, 42, row.UserID)
	require.Equal(t, "wechat", row.ContactType)
	require.Equal(t, "sk-zhangsan", row.Contact)
	require.Equal(t, ",openai,", row.Platforms)
	require.Equal(t, model.PartnerApplicationPending, row.Status)
	require.Equal(t, now.Unix(), row.CreatedAt)
	var groups []dto.PartnerApplicationGroup
	require.NoError(t, common.UnmarshalJsonStr(row.GroupsJSON, &groups))
	require.Equal(t, []string{"gpt-4.1"}, groups[0].Models)
}

func TestPartnerApplicationDefaultsOmittedGroupRatio(t *testing.T) {
	input := validPartnerApplicationInput()
	input.Groups[0].Ratio = nil
	row, err := NormalizePartnerApplication(input, 42, time.Now())
	require.NoError(t, err)
	var groups []dto.PartnerApplicationGroup
	require.NoError(t, common.UnmarshalJsonStr(row.GroupsJSON, &groups))
	require.Equal(t, 1.0, groups[0].Ratio)
}

func TestPartnerApplicationRejectsInvalidFieldsAndSecrets(t *testing.T) {
	base := validPartnerApplicationInput()
	tests := []struct {
		name   string
		change func(*dto.CreatePartnerApplicationRequest)
	}{
		{"site scheme", func(input *dto.CreatePartnerApplicationRequest) { input.SiteURL = "javascript:alert(1)" }},
		{"site credentials", func(input *dto.CreatePartnerApplicationRequest) { input.SiteURL = "https://user:password@example.com" }},
		{"site empty hostname", func(input *dto.CreatePartnerApplicationRequest) { input.SiteURL = "https://:8080" }},
		{"control character", func(input *dto.CreatePartnerApplicationRequest) { input.Contact = "contact\x01" }},
		{"too many groups", func(input *dto.CreatePartnerApplicationRequest) {
			input.Groups = make([]dto.PartnerApplicationGroupInput, 21)
		}},
		{"nonpositive ratio", func(input *dto.CreatePartnerApplicationRequest) { input.Groups[0].Ratio = float64Pointer(0) }},
		{"infinite ratio", func(input *dto.CreatePartnerApplicationRequest) { input.Groups[0].Ratio = float64Pointer(math.Inf(1)) }},
		{"unknown platform", func(input *dto.CreatePartnerApplicationRequest) { input.Groups[0].Platform = "unknown" }},
		{"secret", func(input *dto.CreatePartnerApplicationRequest) {
			input.Note = "token=sk-proj-" + strings.Repeat("a", 32)
		}},
		{"private key", func(input *dto.CreatePartnerApplicationRequest) {
			input.Groups[0].Description = "-----BEGIN RSA PRIVATE KEY-----"
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := base
			input.Groups = append([]dto.PartnerApplicationGroupInput(nil), base.Groups...)
			input.Groups[0].Models = append([]string(nil), base.Groups[0].Models...)
			test.change(&input)
			_, err := NormalizePartnerApplication(input, 42, time.Now())
			require.Error(t, err)
		})
	}
}

func TestContainsPartnerSecretDoesNotRejectShortWeChatIDs(t *testing.T) {
	require.False(t, ContainsPartnerSecret("sk-zhangsan"))
	require.False(t, ContainsPartnerSecret("联系方式：wxid_123456"))
	for _, candidate := range []string{
		"sk-" + strings.Repeat("a", 24),
		"AIza" + strings.Repeat("a", 24),
		"ghp_" + strings.Repeat("a", 24),
		"Bearer " + strings.Repeat("a", 20),
		"eyJ" + strings.Repeat("a", 12) + "." + strings.Repeat("b", 12) + "." + strings.Repeat("c", 12),
	} {
		require.True(t, ContainsPartnerSecret(candidate), candidate)
	}
}

func TestNormalizePartnerApplicationAdminNote(t *testing.T) {
	note, err := NormalizePartnerApplicationAdminNote("  已联系\n等报价  ")
	require.NoError(t, err)
	require.Equal(t, "已联系\n等报价", note)
	_, err = NormalizePartnerApplicationAdminNote("内部备注\x01")
	require.Error(t, err)
}
