package model

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Review is distinct from the effective status. A confirmed deadline works
// without a scheduler, a healthy provider or a write at the instant of expiry.
const (
	RetirementPending   = "pending"
	RetirementApproved  = "approved"
	RetirementIgnored   = "ignored"
	RetirementScheduled = "scheduled"
	RetirementActive    = "retired"
)

var ErrRetirementConflict = errors.New("retirement decision is stale or invalid")

type ModelRetirement struct {
	ID           int    `json:"id"`
	ModelName    string `json:"model_name" gorm:"size:191;uniqueIndex;not null"`
	Source       string `json:"source" gorm:"type:text;not null"`
	OfficialDate string `json:"official_date" gorm:"size:10;not null"`
	Replacement  string `json:"replacement" gorm:"size:191"`
	Review       string `json:"review" gorm:"size:16;index;not null"`
	EffectiveAt  int64  `json:"effective_at" gorm:"bigint;not null"`
	Revision     int    `json:"revision" gorm:"not null"`
	UpdatedAt    int64  `json:"updated_at" gorm:"bigint"`
}

type ModelRetirementEvent struct {
	ID           int    `json:"id"`
	RetirementID int    `json:"retirement_id" gorm:"index"`
	ActorID      int    `json:"actor_id"`
	Action       string `json:"action" gorm:"size:24"`
	Revision     int    `json:"revision"`
	EffectiveAt  int64  `json:"effective_at" gorm:"bigint"`
	CreatedAt    int64  `json:"created_at" gorm:"bigint"`
}

type RetirementSourceCheck struct {
	Source    string `json:"source" gorm:"primaryKey;size:191"`
	CheckedAt int64  `json:"checked_at" gorm:"bigint"`
	Success   bool   `json:"success"`
}

func (r ModelRetirement) Status(now int64) string {
	if r.Review != RetirementApproved {
		return r.Review
	}
	if r.EffectiveAt > now {
		return RetirementScheduled
	}
	return RetirementActive
}

// Insert only: a repeated scan must not resurrect ignored entries or move a
// confirmed deadline. The original evidence remains available after restore.
func ProposeRetirement(r ModelRetirement, actor int) (bool, error) {
	r.ID, r.Revision, r.Review, r.EffectiveAt = 0, 1, RetirementPending, 0
	if r.ModelName == "" || r.Source == "" || (actor != 0 && r.OfficialDate == "") ||
		common.DeepSeekToolPath(r.ModelName) != "" {
		return false, ErrRetirementConflict
	}
	created := false
	err := DB.Transaction(func(tx *gorm.DB) error {
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&r)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 || r.ID == 0 {
			return nil
		}
		created = true
		return tx.Create(&ModelRetirementEvent{RetirementID: r.ID, Revision: 1, ActorID: actor, Action: "propose"}).Error
	})
	return created && err == nil, err
}

// Keep a complete selection within the parameter budget of a single SQLite
// IN clause. Never silently truncate a review or split it into commits.
const MaxRetirementSelection = 900

type RetirementTarget struct {
	ID       int `json:"id"`
	Revision int `json:"revision"`
}

type RetirementSelection []RetirementTarget

func (targets RetirementSelection) Valid() bool {
	if len(targets) == 0 || len(targets) > MaxRetirementSelection {
		return false
	}
	seen := make(map[int]bool, len(targets))
	for _, t := range targets {
		if t.ID <= 0 || t.Revision <= 0 || seen[t.ID] {
			return false
		}
		seen[t.ID] = true
	}
	return true
}

func DecideRetirement(id, revision, actor int, action string, at, now int64) error {
	return DecideRetirements(RetirementSelection{{ID: id, Revision: revision}}, actor, action, at, now)
}

// All decisions have one deadline and commit with their per-model audit rows.
func DecideRetirements(targets RetirementSelection, actor int, action string, at, now int64) error {
	if actor <= 0 || !targets.Valid() {
		return ErrRetirementConflict
	}
	from, to := RetirementPending, RetirementIgnored
	switch action {
	case "approve":
		if at <= now || at > now+10*366*86400 {
			return ErrRetirementConflict
		}
		to = RetirementApproved
	case "retire_now":
		at = now
		to = RetirementApproved
	case "ignore":
		at = 0
	case "reopen":
		from, to, at = RetirementIgnored, RetirementPending, 0
	case "cancel", "restore":
		from, to, at = RetirementApproved, RetirementIgnored, 0
	default:
		return ErrRetirementConflict
	}
	// Group by revision to avoid one database round trip per item while still
	// checking each submitted (ID, revision) pair. Acquire in a stable order.
	ids := map[int][]int{}
	var versions []int
	events := make([]ModelRetirementEvent, 0, len(targets))
	for _, target := range targets {
		if len(ids[target.Revision]) == 0 {
			versions = append(versions, target.Revision)
		}
		ids[target.Revision] = append(ids[target.Revision], target.ID)
		events = append(events, ModelRetirementEvent{RetirementID: target.ID, Revision: target.Revision + 1, ActorID: actor, Action: action, EffectiveAt: at, CreatedAt: now})
	}
	slices.Sort(versions)
	return DB.Transaction(func(tx *gorm.DB) error {
		for _, revision := range versions {
			batch := ids[revision]
			slices.Sort(batch)
			q := tx.Model(&ModelRetirement{}).Where("id IN ? AND revision = ? AND review = ?", batch, revision, from)
			if action == "cancel" {
				q = q.Where("effective_at > ?", now)
			}
			if action == "restore" {
				q = q.Where("effective_at <= ?", now)
			}
			result := q.Updates(map[string]any{"effective_at": at, "review": to, "revision": revision + 1, "updated_at": now})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != int64(len(batch)) {
				return ErrRetirementConflict
			}
		}
		return tx.CreateInBatches(&events, 100).Error
	})
}

// One immutable schedule per process, including future deadlines. No DB or
// network lookup is allowed inside a channel filter or a catalog loop.
type retirementSchedule struct {
	models  map[string]int64
	aliases map[string]int64
}

var retirementRules atomic.Pointer[retirementSchedule]
var retirementRefresh sync.Mutex

func RefreshRetirements(ctx context.Context) error {
	retirementRefresh.Lock()
	defer retirementRefresh.Unlock()
	var rows []ModelRetirement
	if err := DB.WithContext(ctx).Select("model_name", "effective_at").Where("review = ?", RetirementApproved).Find(&rows).Error; err != nil {
		return err
	}
	next := retirementSchedule{models: make(map[string]int64, len(rows))}
	for _, r := range rows {
		next.models[r.ModelName] = r.EffectiveAt
	}
	if len(next.models) > 0 {
		var routes []Channel
		if err := DB.WithContext(ctx).Select("models", "model_mapping").Where("status = ?", common.ChannelStatusEnabled).Find(&routes).Error; err != nil {
			return err
		}
		next.aliases = retirementCatalogAliases(routes, next.models)
	}
	retirementRules.Store(&next)
	return nil
}

func WatchRetirements(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			read, cancel := context.WithTimeout(ctx, 4*time.Second)
			err := RefreshRetirements(read)
			cancel()
			if err != nil && ctx.Err() == nil {
				common.SysError("model retirement refresh failed; retaining last schedule")
			}
		}
	}
}

func HasRetirementRules() bool {
	p := retirementRules.Load()
	return p != nil && len(p.models) > 0
}

// Avoid per-user log queries when there is no upcoming retirement.
func HasUpcomingRetirements(now int64) bool {
	p := retirementRules.Load()
	if p == nil {
		return false
	}
	for _, at := range p.models {
		if at > now && at <= now+7*86400 {
			return true
		}
	}
	return false
}

// Never use wildcard pricing/name rules for a retirement. An exact version
// does not retire its family. Qualified provider IDs are common mapping targets.
func retirementNames(name string) []string {
	name = strings.TrimSpace(name)
	ids := []string{name}
	if base, ok := strings.CutSuffix(name, ratio_setting.CompactModelSuffix); ok {
		ids = append(ids, base)
		name = base
	}
	if ns, id, ok := strings.Cut(name, "/"); ok {
		switch ns {
		case "anthropic", "openai", "google", "models", "deepseek", "x-ai", "qwen", "moonshotai", "minimax", "z-ai":
			ids = append(ids, id)
		}
	}
	return ids
}

func RetirementTime(name string) int64 {
	p := retirementRules.Load()
	if p == nil || len(p.models) == 0 {
		return 0
	}
	at := p.aliases[name]
	for _, id := range retirementNames(name) {
		if t := p.models[id]; t > 0 && (at == 0 || t < at) {
			at = t
		}
	}
	return at
}

func ModelRetired(name string) bool {
	at := RetirementTime(name)
	return at > 0 && time.Now().Unix() >= at
}

func mappedRetirementTime(mapping map[string]string, name string, rules map[string]int64) int64 {
	var at int64
	id := strings.TrimSpace(name)
	for i := 0; i <= len(mapping); i++ {
		for _, key := range retirementNames(id) {
			if t := rules[key]; t > 0 && (at == 0 || t < at) {
				at = t
			}
		}
		next := mapping[id]
		if i == 0 && next == "" {
			next = mapping[strings.TrimSuffix(id, ratio_setting.CompactModelSuffix)]
		}
		if next == "" || next == id {
			break
		}
		id = next
	}
	return at
}

func retirementMapping(ch *Channel) map[string]string {
	if ch == nil {
		return nil
	}
	raw := ch.GetModelMapping()
	if raw == "" || raw == "{}" {
		return nil
	}
	var mapping map[string]string
	if common.UnmarshalJsonStr(raw, &mapping) != nil {
		return nil
	}
	return mapping
}

// Hide an alias only once the last enabled route for it is retired. A mixed
// alias retains the other channels; the actual selected mapping is rechecked.
func retirementCatalogAliases(routes []Channel, rules map[string]int64) map[string]int64 {
	aliases := map[string]int64{}
	for i := range routes {
		mapping := retirementMapping(&routes[i])
		for _, name := range routes[i].GetModels() {
			name = strings.TrimSpace(name)
			at := mappedRetirementTime(mapping, name, rules)
			old, seen := aliases[name]
			if !seen || at == 0 || old != 0 && at > old {
				aliases[name] = at
			}
		}
	}
	return aliases
}

func ChannelModelRetired(ch *Channel, name string) bool {
	p := retirementRules.Load()
	if p == nil || len(p.models) == 0 {
		return false
	}
	at := mappedRetirementTime(retirementMapping(ch), name, p.models)
	return at > 0 && time.Now().Unix() >= at
}

// ChannelReferenceFilter checks the entire review set with a single mapping
// parse per channel, including channels that serve several selected models.
func ChannelReferenceFilter(targets []string) ChannelFilter {
	rules := make(map[string]int64, len(targets))
	for _, target := range targets {
		rules[target] = 1
	}
	return func(ch *Channel) bool {
		mapping := retirementMapping(ch)
		for _, name := range ch.GetModels() {
			if mappedRetirementTime(mapping, name, rules) > 0 {
				return true
			}
		}
		return false
	}
}
