package model

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const MaxCleanupChannels = 100
const MaxCleanupModels = 500

var ErrCleanupChanged = errors.New("channel model cleanup changed")
var ErrCleanupLarge = errors.New("channel cleanup record too large")
var ErrCleanupEmpty = errors.New("channel would have no models")

// One row per committed batch. No keys, addresses, headers, or raw settings.
type ChannelModelCleanup struct {
	ID        int    `json:"id"`
	ActorID   int    `json:"-" gorm:"index"`
	ReviewID  string `json:"-" gorm:"size:32;not null;uniqueIndex"`
	Mode      string `json:"mode" gorm:"size:12"`
	CreatedAt int64  `json:"created_at" gorm:"bigint"`
	UndoneAt  int64  `json:"undone_at" gorm:"bigint;default:0"`
	Changes   string `json:"-" gorm:"type:text;not null"`
}

type CleanupTarget struct {
	ID      int      `json:"id"`
	Models  []string `json:"models"`
	Version string   `json:"version"`
}

type CleanupImpact struct {
	Group string `json:"group"`
	Model string `json:"model"`
}

type removedBinding struct {
	Name        string `json:"name"`
	Position    int    `json:"position"`
	AddedIgnore bool   `json:"added_ignore,omitempty"`
}
type cleanupChange struct {
	ID      int              `json:"id"`
	After   string           `json:"after"`
	Removed []removedBinding `json:"removed"`
}

// Bind a review to the current provider, owner and routing configuration. Do
// not send the settings themselves to the client. Poll timestamps, balances,
// usage counters and pending suggestions are deliberately not edit conflicts.
func (ch *Channel) CleanupVersion() string {
	settings := ch.GetOtherSettings()
	data, _ := common.Marshal([]any{
		ch.Id, ch.CreatedTime, ch.CreatedBy, ch.Name, ch.Status, ch.Models, ch.Group, ch.ModelMapping, ch.TestModel,
		ch.Type, ch.BaseURL, ch.Key, ch.HeaderOverride, ch.Setting, ch.ParamOverride, ch.Other, ch.OpenAIOrganization,
		ch.ChannelInfo.IsMultiKey, settings.UpstreamModelUpdateCheckEnabled, settings.UpstreamModelUpdateAutoSyncEnabled,
		settings.UpstreamModelUpdateIgnoredModels,
	})
	return common.GenerateHMAC("channel-cleanup:v1:" + string(data))
}

// Protect virtual aliases, independent tool endpoints, and the configured test
// model. Never interpret malformed mappings or settings as an empty object.
func (ch *Channel) CleanupProtected() (map[string]bool, error) {
	protected := map[string]bool{}
	if raw := strings.TrimSpace(ch.GetModelMapping()); raw != "" {
		var mapping map[string]string
		if common.UnmarshalJsonStr(raw, &mapping) != nil || mapping == nil {
			return nil, ErrCleanupChanged
		}
		for from := range mapping {
			protected[strings.TrimSpace(from)] = true
		}
	}
	if ch.TestModel != nil {
		protected[strings.TrimSpace(*ch.TestModel)] = true
	}
	if ch.OtherSettings != "" {
		var settings dto.ChannelOtherSettings
		if common.UnmarshalJsonStr(ch.OtherSettings, &settings) != nil || strings.TrimSpace(ch.OtherSettings) == "null" {
			return nil, ErrCleanupChanged
		}
	}
	seen := map[string]bool{}
	for _, name := range ch.GetModels() {
		if strings.TrimSpace(name) != name || name == "" || seen[name] || len(name) > 255 {
			return nil, ErrCleanupChanged
		}
		seen[name] = true
		if common.DeepSeekToolPath(name) != "" || constant.IsHiddenModel(name) || strings.HasPrefix(name, "regex:") || strings.Contains(name, "*") {
			protected[name] = true
		}
	}
	return protected, nil
}

func CleanupChannels(ctx context.Context, ids []int, owner *int) ([]*Channel, error) {
	return readCleanupChannels(DB.WithContext(ctx), ids, owner, false)
}
func readCleanupChannels(db *gorm.DB, ids []int, owner *int, lock bool) ([]*Channel, error) {
	if len(ids) == 0 || len(ids) > MaxCleanupChannels || (owner != nil && *owner <= 0) {
		return nil, ErrChannelScope
	}
	var rows []*Channel
	q := applyChannelOwnerFilter(db.Model(&Channel{}), owner).Where("id IN ?", ids).Order("id")
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) != len(ids) {
		return nil, ErrChannelScope
	}
	return rows, nil
}

// Aggregate only retained consumption events, never a cross-database JOIN.
// A disabled or unavailable log store is unknown, not proof of zero usage.
func CleanupSuccessCounts(ctx context.Context, ids []int, now int64) (map[int]map[string]int64, error) {
	if LOG_DB == nil || !common.LogConsumeEnabled {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var rows []struct {
		ChannelID int
		ModelName string
		Total     int64
	}
	name := "model_name"
	if LOG_DB.Dialector.Name() == "mysql" {
		name = "BINARY model_name"
	}
	err := LOG_DB.WithContext(ctx).Model(&Log{}).
		Select("channel_id, "+name+" AS model_name, COUNT(*) AS total").
		Where("type = ? AND channel_id IN ? AND created_at >= ? AND created_at <= ?", LogTypeConsume, ids, now-7*86400, now).
		Group("channel_id, " + name).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	counts := map[int]map[string]int64{}
	for _, r := range rows {
		if counts[r.ChannelID] == nil {
			counts[r.ChannelID] = map[string]int64{}
		}
		counts[r.ChannelID][r.ModelName] = r.Total
	}
	return counts, nil
}

func checkCleanupTargets(rows []*Channel, targets []CleanupTarget) error {
	if len(rows) == 0 || len(rows) != len(targets) {
		return ErrCleanupChanged
	}
	count := 0
	for i, ch := range rows {
		t := targets[i]
		count += len(t.Models)
		if t.ID != ch.Id || t.Version != ch.CleanupVersion() || len(t.Models) == 0 || count > MaxCleanupModels {
			return ErrCleanupChanged
		}
		blocked, err := ch.CleanupProtected()
		if err != nil {
			return err
		}
		available := map[string]bool{}
		for _, name := range ch.GetModels() {
			available[name] = !blocked[name]
		}
		for _, name := range t.Models {
			if !available[name] {
				return ErrCleanupChanged
			}
			delete(available, name)
		}
		if len(available) == 0 {
			return ErrCleanupEmpty
		}
	}
	return nil
}

// Inspect the combined removal, not one channel at a time. Only return groups
// losing a selected binding, never details of other operators' channels.
func cleanupImpact(db *gorm.DB, targets []CleanupTarget, lock bool) ([]CleanupImpact, error) {
	byModel := map[string]map[int]bool{}
	var names []string
	for _, t := range targets {
		for _, name := range t.Models {
			if byModel[name] == nil {
				byModel[name] = map[int]bool{}
				names = append(names, name)
			}
			byModel[name][t.ID] = true
		}
	}
	enabled := db.Model(&Channel{}).Select("id").Where("status = ?", common.ChannelStatusEnabled)
	var bindings []Ability
	q := db.Model(&Ability{}).Select("channel_id", "model", "group").Where("enabled = ? AND model IN ? AND channel_id IN (?)", true, names, enabled).Order("channel_id, model")
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := q.Find(&bindings).Error; err != nil {
		return nil, err
	}
	removed, kept := map[CleanupImpact]bool{}, map[CleanupImpact]bool{}
	for _, b := range bindings {
		k := CleanupImpact{Group: b.Group, Model: b.Model}
		if byModel[b.Model][b.ChannelId] {
			removed[k] = true
		} else {
			kept[k] = true
		}
	}
	lost := []CleanupImpact{}
	for k := range removed {
		if !kept[k] {
			lost = append(lost, k)
		}
	}
	sort.Slice(lost, func(i, j int) bool {
		if lost[i].Model == lost[j].Model {
			return lost[i].Group < lost[j].Group
		}
		return lost[i].Model < lost[j].Model
	})
	return lost, nil
}

func ReviewCleanup(ctx context.Context, rows []*Channel, targets []CleanupTarget) ([]CleanupImpact, error) {
	if err := checkCleanupTargets(rows, targets); err != nil {
		return nil, err
	}
	return cleanupImpact(DB.WithContext(ctx), targets, false)
}

// Patch only the upstream diff fields. Typed reserialization would silently
// delete settings added by a different server version.
func patchCleanupSettings(ch *Channel, removed []removedBinding, undo bool) error {
	raw := map[string]json.RawMessage{}
	if ch.OtherSettings != "" && (common.UnmarshalJsonStr(ch.OtherSettings, &raw) != nil || raw == nil) {
		return ErrCleanupChanged
	}
	settings := ch.GetOtherSettings()
	drop := map[string]bool{}
	ignored := settings.UpstreamModelUpdateIgnoredModels
	for _, r := range removed {
		if !undo || r.AddedIgnore {
			drop[r.Name] = true
		}
		if !undo && r.AddedIgnore {
			ignored = append(ignored, r.Name)
		}
	}
	filter := func(items []string) []string {
		return slices.DeleteFunc(items, func(s string) bool { return drop[strings.TrimSpace(s)] })
	}
	patch := map[string][]string{}
	if undo {
		ignored = filter(ignored)
	} else {
		patch["upstream_model_update_last_detected_models"] = filter(settings.UpstreamModelUpdateLastDetectedModels)
		patch["upstream_model_update_last_removed_models"] = filter(settings.UpstreamModelUpdateLastRemovedModels)
	}
	patch["upstream_model_update_ignored_models"] = ignored
	for k, v := range patch {
		if len(v) == 0 {
			delete(raw, k)
		} else {
			b, err := common.Marshal(v)
			if err != nil {
				return err
			}
			raw[k] = b
		}
	}
	b, err := common.Marshal(raw)
	if err != nil {
		return err
	}
	ch.OtherSettings = string(b)
	return nil
}

// Do not rebuild unrelated abilities: a channel may have individually paused
// bindings. Undo recreates only the exact removed rows from current channel metadata.
func writeCleanupChannels(tx *gorm.DB, rows []*Channel, changes []cleanupChange, undo bool) error {
	for i, ch := range rows {
		if len(ch.OtherSettings) > 65535 && tx.Dialector.Name() == "mysql" {
			return ErrCleanupLarge
		}
		write := tx.Model(ch).Updates(map[string]any{"models": ch.Models, "settings": ch.OtherSettings})
		if write.Error != nil {
			return write.Error
		}
		if write.RowsAffected != 1 {
			return ErrCleanupChanged
		}
		names := make([]string, 0, len(changes[i].Removed))
		for _, r := range changes[i].Removed {
			names = append(names, r.Name)
		}
		scope := "model IN ?"
		if tx.Dialector.Name() == "mysql" {
			scope = "BINARY model IN ?"
		}
		query := tx.Where("channel_id = ?", ch.Id).Where(scope, names)
		var before []Ability
		if err := query.Clauses(clause.Locking{Strength: "UPDATE"}).Find(&before).Error; err != nil {
			return err
		}
		subset := *ch
		subset.Models = strings.Join(names, ",")
		expected := buildAbilitiesForChannel(&subset)
		if undo {
			if len(before) != 0 {
				return ErrCleanupChanged
			}
			if len(expected) > 0 {
				if err := tx.CreateInBatches(expected, 100).Error; err != nil {
					return err
				}
			}
			continue
		}
		if len(before) != len(expected) {
			return ErrCleanupChanged
		}
		// Do not turn an independently disabled or missing binding into a live
		// one on undo. Inconsistent ability sets require separate maintenance.
		intended := map[CleanupImpact]bool{}
		for _, a := range expected {
			intended[CleanupImpact{Group: a.Group, Model: a.Model}] = a.Enabled
		}
		for _, a := range before {
			if enabled, ok := intended[CleanupImpact{Group: a.Group, Model: a.Model}]; !ok || enabled != a.Enabled {
				return ErrCleanupChanged
			}
		}
		res := tx.Where("channel_id = ?", ch.Id).Where(scope, names).Delete(&Ability{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != int64(len(expected)) {
			return ErrCleanupChanged
		}
	}
	return nil
}

func ApplyCleanup(ctx context.Context, actor int, owner *int, mode, reviewID string, targets []CleanupTarget, expected []CleanupImpact) (int, error) {
	ids := make([]int, 0, len(targets))
	for _, t := range targets {
		ids = append(ids, t.ID)
	}
	batch := ChannelModelCleanup{ActorID: actor, Mode: mode, ReviewID: reviewID}
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		rows, err := readCleanupChannels(tx, ids, owner, true)
		if err != nil {
			return err
		}
		if err = checkCleanupTargets(rows, targets); err != nil {
			return err
		}
		impact, err := cleanupImpact(tx, targets, true)
		if err != nil {
			return err
		}
		if !slices.Equal(impact, expected) {
			return ErrCleanupChanged
		}
		changes := make([]cleanupChange, 0, len(rows))
		for i, ch := range rows {
			selected := map[string]bool{}
			for _, name := range targets[i].Models {
				selected[name] = true
			}
			ignored := map[string]bool{}
			for _, name := range ch.GetOtherSettings().UpstreamModelUpdateIgnoredModels {
				ignored[strings.TrimSpace(name)] = true
			}
			change := cleanupChange{ID: ch.Id}
			var keep []string
			for pos, name := range ch.GetModels() {
				if selected[name] {
					change.Removed = append(change.Removed, removedBinding{Name: name, Position: pos, AddedIgnore: !ignored[name]})
				} else {
					keep = append(keep, name)
				}
			}
			ch.Models = strings.Join(keep, ",")
			if err = patchCleanupSettings(ch, change.Removed, false); err != nil {
				return err
			}
			change.After = ch.CleanupVersion()
			changes = append(changes, change)
		}
		data, err := common.Marshal(changes)
		if err != nil {
			return err
		}
		if len(data) > 64000 {
			return ErrCleanupLarge
		}
		batch.Changes = string(data)
		// Consuming the review in the same transaction prevents replay even after an undo.
		inserted := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&batch)
		if inserted.Error != nil {
			return inserted.Error
		}
		if inserted.RowsAffected != 1 || batch.ID == 0 {
			return ErrCleanupChanged
		}
		return writeCleanupChannels(tx, rows, changes, false)
	})
	return batch.ID, err
}

// Only the original operator can see or reverse the batch, and only while
// every affected channel is still in that operator's management scope.
type CleanupHistoryItem struct {
	ChannelModelCleanup
	Targets []CleanupHistoryTarget `json:"targets"`
}
type CleanupHistoryTarget struct {
	ID     int      `json:"id"`
	Name   string   `json:"name"`
	Models []string `json:"models"`
}

func CleanupHistory(ctx context.Context, actor int, owner *int) ([]CleanupHistoryItem, error) {
	var batches []ChannelModelCleanup
	if err := DB.WithContext(ctx).Where("actor_id = ?", actor).Order("id DESC").Limit(20).Find(&batches).Error; err != nil {
		return nil, err
	}
	decoded := make([][]cleanupChange, len(batches))
	ids := map[int]bool{}
	for i, b := range batches {
		if err := common.UnmarshalJsonStr(b.Changes, &decoded[i]); err != nil {
			return nil, err
		}
		for _, ch := range decoded[i] {
			ids[ch.ID] = true
		}
	}
	names := map[int]string{}
	list := make([]int, 0, len(ids))
	for id := range ids {
		list = append(list, id)
	}
	for chunk := range slices.Chunk(list, 500) {
		var channels []Channel
		if err := applyChannelOwnerFilter(DB.WithContext(ctx).Model(&Channel{}), owner).Select("id", "name").Where("id IN ?", chunk).Find(&channels).Error; err != nil {
			return nil, err
		}
		for _, ch := range channels {
			names[ch.Id] = ch.Name
		}
	}
	out := []CleanupHistoryItem{}
	for i, b := range batches {
		item := CleanupHistoryItem{ChannelModelCleanup: b}
		for _, ch := range decoded[i] {
			name, ok := names[ch.ID]
			if !ok {
				break
			}
			t := CleanupHistoryTarget{ID: ch.ID, Name: name}
			for _, r := range ch.Removed {
				t.Models = append(t.Models, r.Name)
			}
			item.Targets = append(item.Targets, t)
		}
		if len(item.Targets) == len(decoded[i]) {
			out = append(out, item)
		}
	}
	return out, nil
}

func UndoCleanup(ctx context.Context, actor int, owner *int, id int) error {
	return DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var b ChannelModelCleanup
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND actor_id = ? AND undone_at = ?", id, actor, 0).First(&b).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrCleanupChanged
		}
		if err != nil {
			return err
		}
		var changes []cleanupChange
		if err = common.UnmarshalJsonStr(b.Changes, &changes); err != nil {
			return err
		}
		ids := make([]int, 0, len(changes))
		for _, ch := range changes {
			ids = append(ids, ch.ID)
		}
		rows, err := readCleanupChannels(tx, ids, owner, true)
		if err != nil {
			return err
		}
		for i, ch := range rows {
			change := changes[i]
			if change.ID != ch.Id || change.After != ch.CleanupVersion() {
				return ErrCleanupChanged
			}
			models := ch.GetModels()
			for _, r := range change.Removed {
				if r.Position < 0 || r.Position > len(models) || slices.Contains(models, r.Name) {
					return ErrCleanupChanged
				}
				models = slices.Insert(models, r.Position, r.Name)
			}
			ch.Models = strings.Join(models, ",")
			if err = patchCleanupSettings(ch, change.Removed, true); err != nil {
				return err
			}
		}
		if err = writeCleanupChannels(tx, rows, changes, true); err != nil {
			return err
		}
		res := tx.Model(&b).Where("undone_at = ?", 0).Update("undone_at", common.GetTimestamp())
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrCleanupChanged
		}
		return nil
	})
}
