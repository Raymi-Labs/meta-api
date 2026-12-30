package controller

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"gorm.io/gorm/clause"
)

const deepSeekRetirementSource = "https://api-docs.deepseek.com/quick_start/pricing/"

// Only these compile-time URLs are fetched. Review links supplied by an
// administrator are never fetched and cannot configure the outbound client.
var retirementSources = []string{
	"https://developers.openai.com/api/docs/deprecations",
	"https://platform.claude.com/docs/en/about-claude/model-deprecations",
	"https://ai.google.dev/gemini-api/docs/deprecations",
	deepSeekRetirementSource,
}

func officialRetirementLink(raw string) bool {
	if len(raw) > 768 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Path == "" || u.RawQuery != "" {
		return false
	}
	switch u.Host {
	case "developers.openai.com", "platform.openai.com", "platform.claude.com", "docs.anthropic.com", "ai.google.dev", "aistudio.google.com", "cloud.google.com", "api-docs.deepseek.com", "docs.x.ai", "help.aliyun.com", "www.alibabacloud.com", "docs.bigmodel.cn", "docs.z.ai", "platform.minimax.io", "platform.minimaxi.com", "platform.moonshot.cn", "platform.moonshot.ai":
		return true
	}
	return false
}

var retirementID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/-]{0,127}$`)

func retirementDate(value string) string {
	for _, layout := range []string{"2006-01-02", "January 2, 2006", "Jan 2, 2006", "2 January 2006", "2 Jan 2006"} {
		if d, err := time.Parse(layout, strings.Trim(strings.TrimSpace(value), "*`")); err == nil && d.Year() >= 2020 && d.Year() <= 2100 {
			return d.Format("2006-01-02")
		}
	}
	return ""
}

// DeepSeek distinguishes the discontinued versions from the still working
// compatibility names. Only an explicit retirement statement names candidates;
// the release date of the replacement is not a retirement date.
var deepSeekRetiredAliases = regexp.MustCompile(`The legacy names (deepseek-[a-z0-9.-]+) and (deepseek-[a-z0-9.-]+) are still accepted, but the corresponding models have been retired[,.;]`)

// Match named columns, never infer a cutoff from the announcement date,
// unrelated product prose, estimated dates or a disappearing catalog item.
func parseRetirementTable(body []byte, source string) ([]model.ModelRetirement, error) {
	var out []model.ModelRetirement
	if source == deepSeekRetirementSource {
		text := normalizeDocumentText(strings.Join(priceLines(body), " "))
		match := deepSeekRetiredAliases.FindStringSubmatch(text)
		if len(match) != 3 || match[1] == match[2] || !strings.Contains(text, "Use deepseek-flash as the model name.") {
			return nil, errors.New("unverified DeepSeek retirement notice")
		}
		for _, name := range match[1:] {
			if name == "deepseek-flash" || !officialModelID.MatchString(name) {
				return nil, errors.New("ambiguous retirement target")
			}
			out = append(out, model.ModelRetirement{ModelName: name, Source: source, Replacement: "deepseek-flash"})
		}
		return out, nil
	}
	for _, rows := range documentTables(body) {
		id, date, replacement := -1, -1, -1
		for i, cell := range rows[0] {
			switch strings.ToLower(strings.Trim(cell, " *`")) {
			case "model", "model id", "model name", "deprecated model", "model code", "model / system", "deprecated models", "model / endpoint":
				id = i
			case "shutdown date", "retirement date", "shutdown", "shut down date", "date of retirement", "retired on":
				date = i
			case "recommended replacement", "replacement", "recommended migration", "replacement model":
				replacement = i
			}
		}
		if id < 0 || date < 0 {
			continue
		}
		for _, row := range rows[1:] {
			if len(row) != len(rows[0]) {
				continue
			}
			name := strings.Trim(row[id], " *`")
			day := retirementDate(row[date])
			if day == "" || !officialModelID.MatchString(name) {
				continue
			}
			var next string
			if replacement >= 0 {
				n := strings.Trim(row[replacement], " *`")
				if officialModelID.MatchString(n) && n != "-" && n != "None" && n != "N/A" {
					next = n
				}
			}
			out = append(out, model.ModelRetirement{ModelName: name, OfficialDate: day, Source: source, Replacement: next})
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no unambiguous retirement rows")
	}
	return out, nil
}

func retirementCatalog(ctx context.Context) (map[string]bool, error) {
	var ids, active []string
	db := model.DB.WithContext(ctx)
	if err := db.Model(&model.Model{}).Where("name_rule = ?", model.NameRuleExact).Pluck("model_name", &ids).Error; err != nil {
		return nil, err
	}
	if err := db.Model(&model.Ability{}).Distinct("model").Pluck("model", &active).Error; err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, id := range append(ids, active...) {
		if retirementID.MatchString(id) && common.DeepSeekToolPath(id) == "" {
			out[id] = true
		}
	}
	return out, nil
}

const retirementDiscoveryInterval = 7 * 24 * time.Hour

var retirementScanRunning atomic.Bool

// Resume each source's own seven-day interval after startup or master handoff.
// An unavailable or unparseable source is still a check, not a reason to poll
// it again on every deploy. Missing sources are due immediately.
func scanRetirementSources(ctx context.Context, now time.Time, fetch func(context.Context, string) ([]byte, error)) (time.Time, error) {
	if !retirementScanRunning.CompareAndSwap(false, true) {
		return time.Time{}, errors.New("scan running")
	}
	defer retirementScanRunning.Store(false)
	var checks []model.RetirementSourceCheck
	if err := model.DB.WithContext(ctx).Find(&checks).Error; err != nil {
		return time.Time{}, err
	}
	deadlines := make(map[string]time.Time, len(checks))
	for _, check := range checks {
		deadlines[check.Source] = time.Unix(check.CheckedAt, 0).Add(retirementDiscoveryInterval)
	}
	next := now.Truncate(time.Second).Add(retirementDiscoveryInterval)
	var catalog map[string]bool
	for _, src := range retirementSources {
		if due := deadlines[src]; due.After(now) {
			if due.Before(next) {
				next = due
			}
			continue
		}
		if catalog == nil {
			var err error
			catalog, err = retirementCatalog(ctx)
			if err != nil {
				return time.Time{}, err
			}
		}
		body, e := fetch(ctx, src)
		if e == nil {
			var entries []model.ModelRetirement
			entries, e = parseRetirementTable(body, src)
			for _, entry := range entries {
				if !catalog[entry.ModelName] {
					continue
				}
				if _, err := model.ProposeRetirement(entry, 0); err != nil {
					return time.Time{}, err
				}
			}
		}
		check := model.RetirementSourceCheck{Source: src, CheckedAt: now.Unix(), Success: e == nil}
		if err := model.DB.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "source"}}, DoUpdates: clause.AssignmentColumns([]string{"checked_at", "success"})}).Create(&check).Error; err != nil {
			return time.Time{}, err
		}
	}
	return next, nil
}

// Called only under the existing master lease. The schedule itself is loaded
// by every replica, even when public document access is disabled.
func StartRetirementDiscovery() {
	if !common.GetEnvOrDefaultBool("MODEL_RETIREMENT_DISCOVERY_ENABLED", true) {
		return
	}
	go func() {
		for {
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			next, err := scanRetirementSources(ctx, time.Now(), fetchPublicModelDocument)
			cancel()
			if err != nil {
				// A storage failure is not a completed check. Re-read persisted
				// deadlines later instead of re-fetching completed sources.
				common.SysError("model retirement discovery incomplete")
				next = time.Now().Add(time.Hour)
			}
			time.Sleep(time.Until(next))
		}
	}()
}
