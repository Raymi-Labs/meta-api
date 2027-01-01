package controller

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

const toolPrices = `|项目|计费单位|价格|
|---|---|---|
|Search API（文本与图片搜索）|每 1,000 次成功请求|5元|
|Fetch API|每 1,000 次成功请求|6元|`

const seedPrices = `|模型名称|条件 K token|输入 非音频 元/M token|输入 音频 元/M token|缓存命中 非音频 元/M token|缓存命中 音频 元/M token|输出 元/M token|缓存存储 元/M token/小时|
|---|---|---|---|---|---|---|---|
|Doubao-Seed-2.1-pro|输入长度 [0, 1024]|6.00|-|1.20|-|30.00|0.017|

|模型|输出视频分辨率|在线推理单价 输入不含视频 元/M token|在线推理单价 输入包含视频 元/M token|
|---|---|---|---|
|Doubao-Seedance-2.5-flash|480p、720p|46|28|
|Doubao-Seedance-2.0|480p、720p|46|28|
|Doubao-Seedance-2.0||1080p|51|31|
|Doubao-Seedance-2.0||4K|26|16|
|Doubao-Seedance-2.0-fast|480p、720p|37|22|
|Doubao-Seedance-2.0-mini|480p、720p|23|14|`

func TestOfficialPriceBackfillCNY(t *testing.T) {
	old := getHTTPClient()
	client := *old
	httpClient = &client
	t.Cleanup(func() { httpClient = old })
	t.Setenv("MODEL_METADATA_GEMINI_API_KEY", "")
	t.Setenv("MODEL_METADATA_ANTHROPIC_API_KEY", "")
	client.Transport = attributeTransport(func(r *http.Request) (*http.Response, error) {
		body := map[string]string{deepSeekToolPricingURL: toolPrices, seedancePricingURL: seedPrices}[r.URL.String()]
		status := 200
		if body == "" {
			status = 404
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})
	expected := map[string][]float64{"deepseek-web-search": {.005}, "deepseek-web-fetch": {.006}, "doubao-seedance-2-0-260128": {46, 28, 51, 31, 26, 16}, "doubao-seedance-2-0-fast-260128": {37, 22}, "doubao-seedance-2-0-mini-260615": {23, 14}, "doubao-seedance-2-5-flash-261115": {46, 28}}
	names := map[string]bool{"doubao-seed-2.1-pro": true, "doubao-seedance-2-5-flash-999999": true}
	for id := range expected {
		names[id] = true
	}
	entries, _, err := fetchOfficialModelAttributesFor(context.Background(), names)
	require.NoError(t, err)
	require.NotContains(t, entries, "doubao-seedance-2-5-flash-999999")
	for id, want := range expected {
		e := entries[id]
		price := model.PublicOfficialPricing(id, e.OfficialPricing)
		require.Equal(t, "CNY", price.Currency, id)
		require.Equal(t, price.SourceURL, e.FieldSources["official_pricing"].URL)
		require.Len(t, price.Tiers, len(want))
		for j, n := range want {
			r := price.Tiers[j]
			require.Equal(t, n, *r.Price)
			if strings.HasPrefix(id, "deepseek-") {
				require.Equal(t, "request", r.Unit)
			} else {
				require.Equal(t, "million_tokens", r.Unit)
			}
		}
	}
	p := entries["doubao-seed-2.1-pro"].OfficialPricing
	require.Len(t, p.Tiers, 1)
	v := p.Tiers[0]
	require.Equal(t, []float64{6, 1.2, 30}, []float64{*v.Input, *v.CacheRead, *v.Output})
	require.Nil(t, v.CacheWrite)
	for _, bad := range []string{strings.ReplaceAll(toolPrices, "成功请求", "次调用"), strings.ReplaceAll(toolPrices, "5元", "$5"), toolPrices + "\n\n" + toolPrices} {
		_, err := parseDeepSeekToolPricing([]byte(bad), "deepseek-web-search", deepSeekToolPricingURL)
		require.Error(t, err)
	}
	for _, bad := range []string{strings.ReplaceAll(seedPrices, "4K", "8K"), strings.ReplaceAll(seedPrices, "|51|", "|x|"), strings.ReplaceAll(seedPrices, "元/M token", "元/秒"), seedPrices + "\n\n" + seedPrices} {
		_, err := parseSeedancePricing([]byte(bad), "doubao-seedance-2-0-260128", seedancePricingURL)
		require.Error(t, err)
	}
	_, err = seedProRates(arkPriceTables([]byte(strings.ReplaceAll(seedPrices, "缓存存储 元/M token/小时", "批量推理"))), "doubao-seed-2.1-pro", seedancePricingURL)
	require.Error(t, err)
}

func astraStandardCard() []string {
	return []string{
		"Pricing", "Text tokens", "Per 1M tokens", "Input", "$8.00", "Cached input", "$0.40", "Cache writes", "$10.00", "Output", "$40.00",
		"The cache write price covers 30 minutes of retention. A 12-hour cache write costs $20 per million tokens for short-context requests at Standard pricing.",
		"Above 272,000 input tokens, long-context rates apply to the entire request. Standard input costs $16, cached input costs $0.80, and output costs $60 per million tokens. Cache writes cost $20 for 30 minutes or $40 for 12 hours per million tokens.",
		"Batch costs half the Standard rate. Fast mode costs twice the Standard rate for the same context length.", "Modalities"}
}

func TestOfficialPriceBackfillExplicitContext(t *testing.T) {
	lines := astraStandardCard()
	p, err := parseOpenAIPriceLines(lines, officialPriceAddress)
	require.NoError(t, err)
	require.Len(t, p.Tiers, 4)
	for i, tar := range [][]float64{{8, 40, .4, 10}, {8, 40, .4, 20}, {16, 60, .8, 20}, {16, 60, .8, 40}} {
		r := p.Tiers[i]
		require.Contains(t, r.Label, "272K")
		require.Equal(t, tar, []float64{*r.Input, *r.Output, *r.CacheRead, *r.CacheWrite})
	}
	for _, j := range []int{6, 8, 11, 12} {
		bad := append([]string(nil), lines...)
		bad[j] = "-"
		_, err := parseOpenAIPriceLines(bad, officialPriceAddress)
		require.Error(t, err)
	}
}

const googleDecemberTable = `<div class="models-section"><code>gemini-helium</code></div><section><h3>Standard</h3><table><tr><td>Feature</td><td>Free Tier</td><td>Paid Tier, per 1M tokens in USD</td></tr><tr><td>Input price</td><td>-</td><td>$1.50</td></tr><tr><td>Output price</td><td>-</td><td>$7.50</td></tr><tr><td>Context caching price</td><td>-</td><td>$0.075 Implicit caching only (explicit caching is not supported).</td></tr></table></section>
<div class="models-section"><code>gemini-nano-banana-3</code></div><section><h3>Standard</h3><table><tr><td>Feature</td><td>Free Tier</td><td>Paid Tier, per 1M tokens in USD</td></tr><tr><td>Input price</td><td>-</td><td>$1.50 (text/image/video)</td></tr><tr><td>Output price</td><td>-</td><td>$7.50 (text and thinking) $30.00 (images) Equivalent to $0.0336 per 1K image, $0.0504 per 2K image, $0.113 per 4K image, and $0.3402 per 8K image.</td></tr></table></section>`

func TestOfficialPriceBackfillGoogleModalities(t *testing.T) {
	const doc = googleDecemberTable
	names := map[string]bool{"gemini-helium": true, "gemini-4-helium": true, "gemini-nano-banana-3": true, "nano-banana-3": true}
	entries := parseGeminiPricing([]byte(doc), names, geminiPricingURL)
	require.Len(t, entries, 2)
	h := entries["gemini-helium"].OfficialPricing.Tiers
	require.Len(t, h, 1)
	require.Equal(t, .075, *h[0].CacheRead)
	tiers := entries["gemini-nano-banana-3"].OfficialPricing.Tiers
	require.Len(t, tiers, 3)
	require.Equal(t, 7.5, *tiers[0].Output)
	require.Equal(t, "million_image_tokens", tiers[1].Unit)
	require.Equal(t, 30., *tiers[1].Output)
	require.Equal(t, "million_video_tokens", tiers[2].Unit)
	require.Nil(t, tiers[2].Output)
	bad := parseGeminiPricing([]byte(strings.ReplaceAll(doc, "(images)", "(per image)")), names, geminiPricingURL)
	require.NotContains(t, bad, "gemini-nano-banana-3")
	repeated := strings.Replace(doc, "<tr><td>Output price</td>", "<tr><td>Input price</td><td>-</td><td>$0</td></tr><tr><td>Output price</td>", 1)
	require.NotContains(t, parseGeminiPricing([]byte(repeated), names, geminiPricingURL), "gemini-helium")
}

func TestOfficialPriceBackfillPublicFlow(t *testing.T) {
	db := catalogControllerDB(t)
	require.NoError(t, db.AutoMigrate(&model.ModelPermission{}, &model.ModelDescriptionTranslation{}))
	prevGroups := setting.UserUsableGroups2JSONString()
	t.Cleanup(func() { require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(prevGroups)) })
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"默认"}`))
	names := []string{"deepseek-web-search", "deepseek-web-fetch", "doubao-seed-2.1-pro", "gpt-unchanged", "test-internal"}
	for i, name := range names {
		group := "default"
		if i == 4 {
			group = "internal"
		}
		require.NoError(t, db.Create(&model.Ability{Group: group, Model: name, ChannelId: i + 1, Enabled: true}).Error)
	}
	n, err := reconcileModelCatalog(context.Background())
	require.NoError(t, err)
	require.Equal(t, 5, n)
	var rows []model.Model
	require.NoError(t, db.Order("id").Find(&rows).Error)
	zero := 0.
	existing := model.OfficialPricing{Currency: "USD", SourceURL: "https://developers.openai.com/api/docs/pricing", Tiers: []model.OfficialPricingTier{{Label: "free", Price: &zero, Unit: "request"}}}
	require.NoError(t, db.Model(&model.Model{}).Where("model_name = ?", "gpt-unchanged").Update("official_pricing", existing).Error)
	model.RefreshPricing()
	require.Equal(t, map[string]bool{names[0]: true, names[1]: true, names[2]: true}, publicOfficialPriceGaps())
	original := getHTTPClient()
	client := *original
	httpClient = &client
	t.Cleanup(func() { httpClient = original })
	var calls atomic.Int32
	client.Transport = attributeTransport(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		status, body := 503, "upstream-unavailable"
		if r.URL.String() == deepSeekToolPricingURL {
			status, body = 200, toolPrices
		}
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	var selected []gin.H
	for _, r := range rows {
		if r.ModelName != names[1] {
			selected = append(selected, gin.H{"id": r.Id, "model_name": r.ModelName})
		}
	}
	raw, err := common.Marshal(gin.H{"models": selected})
	require.NoError(t, err)
	invoke := func() gin.H {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/models/fill_official_prices", bytes.NewReader(raw))
		FillOfficialPrices(c)
		require.Equal(t, 200, w.Code)
		require.NotContains(t, w.Body.String(), "upstream-unavailable")
		var result struct {
			Success bool  `json:"success"`
			Data    gin.H `json:"data"`
		}
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &result))
		require.True(t, result.Success)
		return result.Data
	}
	require.Equal(t, gin.H{"updated": float64(1), "pending": float64(1), "skipped": float64(2)}, invoke())
	require.EqualValues(t, 2, calls.Load())
	require.Equal(t, map[string]bool{names[1]: true, names[2]: true}, publicOfficialPriceGaps())
	require.Equal(t, float64(0), invoke()["updated"])
	require.EqualValues(t, 3, calls.Load())
	// Recheck through the same list/search endpoints used by the administrator.
	for path, handler := range map[string]gin.HandlerFunc{"/api/models/?missing_official_price=true&page_size=1": GetAllModelsMeta, "/api/models/search?keyword=deepseek&missing_official_price=true": SearchModelsMeta} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, path, nil)
		handler(c)
		var page struct {
			Success bool                      `json:"success"`
			Data    model.ModelManagementPage `json:"data"`
		}
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &page))
		require.True(t, page.Success)
		require.Len(t, page.Data.Items, 1)
		if strings.Contains(path, "search") {
			require.Equal(t, 1, page.Data.Total)
			require.Equal(t, names[1], page.Data.Items[0].ModelName)
		} else {
			require.Equal(t, 2, page.Data.Total)
		}
	}
}

const arkMarkdownSheet = `## 大语言模型
### 在线推理（常规）
#### 计费单价
|模型名称 |条件<br><br>K token |输入<br>非音频<br>元/M token |输入<br>音频<br>元/M token |缓存命中<br>非音频<br>元/M token |缓存命中<br>音频<br>元/M token |输出<br>元/M token |缓存存储<br>元/M token/小时 |
|---|---|---|---|---|---|---|---|
|Doubao\-Seed\-2.1\-pro |输入长度 [0, 1024] |<br>6.00<br> |\- |1.20 |\- |30.00 |0.017 |

## 视频生成模型
### 按 token 单价
**Doubao-Seedance-2.x**
#### 计费单价
|模型 |输出视频分辨率 |在线推理单价<br>输入不含视频<br>元/M token |在线推理单价<br>输入包含视频<br>元/M token |
|---|---|---|---|
|Doubao\-Seedance\-2.5 |480p、720p |<br>70<br> |42 |
||1080p |77 |46 |
||4K |31 |19 |
|Doubao\-Seedance\-2.5\-flash |480p、720p |46 |28 |

### 价格示例
|模型|价格口径|720p|
|---|---|---|
|Doubao\-Seedance\-2.5|元/秒|999|`

func TestArkOfficialMarkdownAlternate(t *testing.T) {
	const md = "https://docs.volcengine.com/docs/zh/ark/model-pricing.md"
	old := getHTTPClient()
	client := *old
	httpClient = &client
	t.Cleanup(func() { httpClient = old })
	var pageCalls, mdCalls, unexpected atomic.Int32
	shell := `<html><head><link rel="alternate" type="text/markdown" href="` + md + `"/></head><body></body></html>`
	client.Transport = attributeTransport(func(r *http.Request) (*http.Response, error) {
		body := ""
		switch r.URL.String() {
		case seedancePricingURL:
			pageCalls.Add(1)
			body = shell
		case md:
			mdCalls.Add(1)
			body = arkMarkdownSheet
		case seedanceFamilyURL:
		default:
			unexpected.Add(1)
		}
		if r.Header.Get("Authorization") != "" || r.Header.Get("x-goog-api-key") != "" {
			unexpected.Add(1)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	const pro = "doubao-seed-2.1-pro"
	entries, _ := fetchPublicModelDocuments(context.Background(), map[string]bool{seedance25ID: true, seedance25FlashID: true, pro: true})
	require.EqualValues(t, 1, pageCalls.Load())
	require.EqualValues(t, 1, mdCalls.Load())
	require.Zero(t, unexpected.Load())
	require.Len(t, entries[seedance25ID].OfficialPricing.Tiers, 6)
	require.Equal(t, 19.0, *entries[seedance25ID].OfficialPricing.Tiers[5].Price)
	require.Len(t, entries[seedance25FlashID].OfficialPricing.Tiers, 2)
	require.Equal(t, 46.0, *entries[seedance25FlashID].OfficialPricing.Tiers[0].Price)
	require.Len(t, entries[pro].OfficialPricing.Tiers, 1)
	require.Equal(t, 1.2, *entries[pro].OfficialPricing.Tiers[0].CacheRead)
	require.Nil(t, entries[pro].OfficialPricing.Tiers[0].CacheWrite)
	require.Equal(t, strings.Split(seedancePricingURL, "?")[0], entries[pro].OfficialPricing.SourceURL)
	require.False(t, arkMarkdownAlternate([]byte(shell+"<table></table>")))
	require.False(t, arkMarkdownAlternate([]byte("<script>"+shell+"</script>")))
	require.False(t, arkMarkdownAlternate([]byte(strings.Replace(shell, "alternate", "canonical", 1))))
	shell = strings.ReplaceAll(shell, md, "https://example.org/price.md")
	_, err := fetchPublicModelDocument(context.Background(), seedancePricingURL)
	require.NoError(t, err)
	require.EqualValues(t, 1, mdCalls.Load())
	require.Zero(t, unexpected.Load())
}

func TestArkPriceSheetRejectsAmbiguousRates(t *testing.T) {
	const split = "|模型 |输出视频分辨率 |在线推理单价<br>输入不含视频<br>元/M token |在线推理单价<br>输入包含视频<br>元/M token |"
	for _, bad := range []string{
		strings.Replace(arkMarkdownSheet, "||1080p", "\n"+split+"\n|Doubao-Seedance-2.5|1080p", 1),
		strings.Replace(arkMarkdownSheet, "||1080p", "|Another|1080p", 1),
		strings.Replace(arkMarkdownSheet, "||4K", "||8K", 1),
		strings.Replace(arkMarkdownSheet, "|31 |19 |", "|31 | |", 1),
		strings.Replace(arkMarkdownSheet, "### 按 token 单价", "### 价格示例", 1),
		arkMarkdownSheet + "\n\n" + arkMarkdownSheet,
	} {
		_, err := parseSeedancePricing([]byte(bad), seedance25ID, seedancePricingURL)
		require.Error(t, err)
	}
	_, err := seedProRates(arkPriceTables([]byte(strings.Replace(arkMarkdownSheet, "在线推理（常规）", "批量推理", 1))), "doubao-seed-2.1-pro", seedancePricingURL)
	require.Error(t, err)
}

func TestGeminiConflictingStandardsDoNotOverwrite(t *testing.T) {
	first, _, _ := strings.Cut(googleDecemberTable, "\n")
	conflict := strings.Replace(first, "$1.50", "$99", 1)
	const input = "<tr><td>Input price</td>"
	for _, doc := range []string{
		googleDecemberTable + conflict,
		conflict + googleDecemberTable,
		strings.Replace(googleDecemberTable, input, input+"<td>-</td><td></td></tr>"+input, 1),
	} {
		got := parseGeminiPricing([]byte(doc), map[string]bool{"gemini-helium": true, "gemini-nano-banana-3": true}, geminiPricingURL)
		require.NotContains(t, got, "gemini-helium")
		require.Len(t, got["gemini-nano-banana-3"].OfficialPricing.Tiers, 3)
	}
}
