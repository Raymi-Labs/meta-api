package model

import (
	"maps"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
)

// Reviewed public model contracts cover catalogs without field-level provenance.
// A subsequent official sync for the same exact ID takes precedence.
var reviewedOutputLimits = map[string]uint64{
	"gpt-6.2-sol": 128000, // https://developers.openai.com/api/docs/models/gpt-6.2-sol
}

type outputLimitSnapshot struct {
	limits  map[string]uint64
	expires time.Time
}

var currentOutputLimits atomic.Pointer[outputLimitSnapshot]
var outputLimitsRefresh sync.Mutex

func invalidateOutputLimits() {
	outputLimitsRefresh.Lock()
	defer outputLimitsRefresh.Unlock()
	currentOutputLimits.Store(nil)
}

// VerifiedOutputTokenLimit returns zero for an unverified public model ID.
// Concurrent readers of a warm cache can finish during its periodic refresh.
func VerifiedOutputTokenLimit(name string) uint64 {
	snapshot := currentOutputLimits.Load()
	if snapshot != nil {
		if time.Now().Before(snapshot.expires) || !outputLimitsRefresh.TryLock() {
			return snapshot.limits[name]
		}
	} else {
		outputLimitsRefresh.Lock()
	}
	defer outputLimitsRefresh.Unlock()
	if snapshot = currentOutputLimits.Load(); snapshot != nil && time.Now().Before(snapshot.expires) {
		return snapshot.limits[name]
	}
	limits, err := loadOutputLimits()
	if err != nil {
		common.SysLog("failed to load verified model output limits: " + err.Error())
		if snapshot != nil {
			limits = snapshot.limits
		}
	}
	currentOutputLimits.Store(&outputLimitSnapshot{limits: limits, expires: time.Now().Add(time.Minute)})
	return limits[name]
}

func loadOutputLimits() (map[string]uint64, error) {
	limits := maps.Clone(reviewedOutputLimits)
	if DB == nil {
		return limits, nil
	}
	var records []Model
	err := DB.Select("model_name", "max_output_tokens", "model_capability_sync_state").
		Where("status = ? AND name_rule = ? AND max_output_tokens > ?", 1, NameRuleExact, 0).Find(&records).Error
	if err != nil {
		return limits, err
	}
	for _, record := range records {
		state := readModelCapabilityState(record.ModelCapabilitySyncState)
		if state.VerifiedOutputModel != record.ModelName || state.MaxOutputTokens == nil || *state.MaxOutputTokens != record.MaxOutputTokens {
			continue
		}
		if source, valid := state.attributeSource("max_output_tokens"); valid && source.Kind == "official" {
			limits[record.ModelName] = uint64(record.MaxOutputTokens)
		}
	}
	return limits, nil
}
