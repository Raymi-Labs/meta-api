package controller

import (
	"bytes"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/model"
	"golang.org/x/net/html"
)

const deepSeekToolPricingURL = "https://api-docs.deepseek.com/zh-cn/quick_start/pricing/"

const arkPricingMarkdownURL = "https://docs.volcengine.com/docs/zh/ark/model-pricing.md"

// Match the official link element, not a URL mentioned in a script or example.
func arkMarkdownAlternate(data []byte) bool {
	t := html.NewTokenizer(bytes.NewReader(data))
	alternate := false
	for {
		switch t.Next() {
		case html.ErrorToken:
			return alternate
		case html.StartTagToken, html.SelfClosingTagToken:
			tag, _ := t.TagName()
			switch string(tag) {
			case "table":
				return false
			case "link":
				var rel, typ, href string
				for more := true; more; {
					k, v, next := t.TagAttr()
					more = next
					switch string(k) {
					case "rel":
						rel = string(v)
					case "type":
						typ = string(v)
					case "href":
						href = string(v)
					}
				}
				if rel == "alternate" && typ == "text/markdown" && href == arkPricingMarkdownURL {
					alternate = true
				}
			}
		}
	}
}

// Ark's export escapes hyphens and represents a row-spanned model with a
// leading empty cell. Keep only list-price sections, never the worked examples.
func arkPriceTables(data []byte) [][][]string {
	text := strings.TrimPrefix(string(data), "\ufeff")
	if !strings.Contains(text, "## ") || strings.HasPrefix(strings.TrimSpace(text), "<") {
		return documentTables(data)
	}
	var section, mode string
	var keep bool
	var body strings.Builder
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "## "):
			section, mode, keep = line, "", false
		case strings.HasPrefix(line, "### "):
			mode, keep = line, false
		case strings.HasPrefix(line, "#### "):
			regular := section == "## 大语言模型" && mode == "### 在线推理（常规）"
			video := section == "## 视频生成模型" && mode == "### 按 token 单价"
			keep = line == "#### 计费单价" && (regular || video)
		case keep && strings.HasPrefix(line, "|"):
			// Preserve empty columns: the generic pipe parser strips outer pipes.
			line = strings.ReplaceAll(line, `\-`, "-")
			if strings.HasPrefix(line, "||") {
				line = "| " + line[1:]
			}
			body.WriteString(line)
		}
		body.WriteByte('\n')
	}
	return documentTables([]byte(body.String()))
}

var seedanceVideoHeader = []string{"模型", "输出视频分辨率", "在线推理单价 输入不含视频 元/M token", "在线推理单价 输入包含视频 元/M token"}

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
		video := slices.Equal(header, seedanceVideoHeader)
		matched := false
		for _, r := range table[1:] {
			if len(r) == 0 {
				matched = false
				continue
			}
			continuation := matched
			if r[0] != "" {
				matched = r[0] == label
			}
			if !matched {
				continue
			}
			// Never splice partial tiers across independent tables or intervening SKUs.
			if !continuation && len(rows) > 0 {
				return nil
			}
			// HTML exports can repeat the model followed by an empty cell;
			// the Markdown equivalent omits only the model. Never mutate shared rows.
			if video && continuation && len(r) == 5 && r[0] == label && r[1] == "" {
				r = []string{label, r[2], r[3], r[4]}
			}
			if len(r) != len(header) || (r[0] == "" && !video) {
				return nil
			}
			rows = append(rows, r)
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

func seedProRates(tables [][][]string, id, address string) (model.ModelCapabilityMetadata, error) {
	header := []string{"模型名称", "条件 K token", "输入 非音频 元/M token", "输入 音频 元/M token", "缓存命中 非音频 元/M token", "缓存命中 音频 元/M token", "输出 元/M token", "缓存存储 元/M token/小时"}
	rows := referenceRows(tables, header, "Doubao-Seed-2.1-pro")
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
	label := "Doubao-Seedance-" + strings.TrimPrefix(seedanceModels[id], "doubao-seedance-")
	if id == seedance25FlashID {
		label = "Doubao-Seedance-2.5-flash"
	}
	rows := referenceRows(tables, seedanceVideoHeader, label)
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
