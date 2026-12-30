package controller

import (
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/model"
)

const deepSeekToolPricingURL = "https://api-docs.deepseek.com/zh-cn/quick_start/pricing/"

var cnyDecimal = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?$`)

func cnyRate(cell string) *float64 {
	if !cnyDecimal.MatchString(cell) {
		return nil
	}
	n, err := strconv.ParseFloat(cell, 64)
	if err != nil {
		return nil
	}
	return &n
}

// Require the complete set of conditions, exactly once. Do not consume the
// separate per-second illustration, batch tables, or in-model tool fees.
func referenceRows(tables [][][]string, header []string, label string) [][]string {
	var rows [][]string
	for _, table := range tables {
		if len(table) == 0 || !slices.Equal(table[0], header) {
			continue
		}
		for _, r := range table[1:] {
			if len(r) > 0 && r[0] == label {
				if len(r) != len(header) {
					return nil
				}
				rows = append(rows, r)
			}
		}
	}
	return rows
}

func parseDeepSeekToolPricing(data []byte, id, address string) (model.ModelCapabilityMetadata, error) {
	label := map[string]string{"deepseek-web-search": "Search API（文本与图片搜索）", "deepseek-web-fetch": "Fetch API"}[id]
	rows := referenceRows(documentTables(data), []string{"项目", "计费单位", "价格"}, label)
	if label != "" && len(rows) == 1 && rows[0][1] == "每 1,000 次成功请求" && strings.HasSuffix(rows[0][2], "元") {
		if cost := cnyRate(strings.TrimSuffix(rows[0][2], "元")); cost != nil {
			perRequest := *cost / 1000
			p := model.OfficialPricing{Currency: "CNY", SourceURL: address, Tiers: []model.OfficialPricingTier{{Label: "独立 API · 成功请求", Unit: "request", Price: &perRequest}}}
			return officialPriceEntry("deepseek", address, p), nil
		}
	}
	return model.ModelCapabilityMetadata{}, errors.New("DeepSeek standalone tool price missing or ambiguous")
}

func parseSeedProPricing(data []byte, id, address string) (model.ModelCapabilityMetadata, error) {
	header := []string{"模型名称", "条件 K token", "输入 非音频 元/M token", "输入 音频 元/M token", "缓存命中 非音频 元/M token", "缓存命中 音频 元/M token", "输出 元/M token", "缓存存储 元/M token/小时"}
	rows := referenceRows(documentTables(data), header, "Doubao-Seed-2.1-pro")
	if id == "doubao-seed-2.1-pro" && len(rows) == 1 {
		r := rows[0]
		input, cache, output := cnyRate(r[2]), cnyRate(r[4]), cnyRate(r[6])
		if r[1] == "输入长度 [0, 1024]" && r[3] == "-" && r[5] == "-" && input != nil && cache != nil && output != nil && cnyRate(r[7]) != nil {
			p := model.OfficialPricing{Currency: "CNY", SourceURL: strings.Split(address, "?")[0], Notes: "缓存存储另计，不计入缓存写入单价。", Tiers: []model.OfficialPricingTier{{Label: "常规在线 · 非音频 · ≤ 1024K", Unit: "million_tokens", Input: input, Output: output, CacheRead: cache}}}
			return officialPriceEntry("bytedance", p.SourceURL, p), nil
		}
	}
	return model.ModelCapabilityMetadata{}, errors.New("Seed Pro standard price missing or ambiguous")
}

func seedanceVideoRates(tables [][][]string, id, address string) (model.ModelCapabilityMetadata, error) {
	header := []string{"模型", "输出视频分辨率", "在线推理单价 输入不含视频 元/M token", "在线推理单价 输入包含视频 元/M token"}
	// The current document includes a blank cell underneath the row-spanned
	// model name. Accept only that exact extra cell on continuation rows.
	for _, table := range tables {
		if len(table) == 0 || !slices.Equal(table[0], header) {
			continue
		}
		for i := 2; i < len(table); i++ {
			r := table[i]
			if len(r) == 5 && r[1] == "" && len(table[i-1]) == 4 && r[0] == table[i-1][0] {
				table[i] = []string{r[0], r[2], r[3], r[4]}
			}
		}
	}
	label := "Doubao-Seedance-" + strings.TrimPrefix(seedanceModels[id], "doubao-seedance-")
	if id == seedance25FlashID {
		label = "Doubao-Seedance-2.5-flash"
	}
	rows := referenceRows(tables, header, label)
	expected := []string{"480p、720p"}
	if id == seedance25ID || seedanceModels[id] == "doubao-seedance-2.0" {
		expected = append(expected, "1080p", "4K")
	}
	if len(rows) != len(expected) {
		return model.ModelCapabilityMetadata{}, errors.New("incomplete Seedance resolution table")
	}
	p := model.OfficialPricing{Currency: "CNY", SourceURL: strings.Split(address, "?")[0], Notes: "按实际视频 token 用量计费，输入视频可能影响最低用量。不能直接与按秒价格比较。"}
	for i, r := range rows {
		for j, condition := range []string{"输入不含视频", "输入包含视频"} {
			rate := cnyRate(r[j+2])
			if r[1] != expected[i] || rate == nil {
				return model.ModelCapabilityMetadata{}, errors.New("invalid Seedance resolution or amount")
			}
			p.Tiers = append(p.Tiers, model.OfficialPricingTier{Label: strings.ReplaceAll(r[1], "、", " / ") + " · " + condition, Unit: "million_tokens", Price: rate})
		}
	}
	return officialPriceEntry("bytedance", p.SourceURL, p), nil
}
