package hailuo

import (
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
)

func isH3Family(name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	return name == "minimax-h3" || strings.HasPrefix(name, "minimax-h3-")
}

func validH3TaskID(id string) bool {
	if id == "" {
		return false
	}
	for _, r := range id {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

type h3Request struct {
	Model         string            `json:"model"`
	Content       []h3Item          `json:"content"`
	Duration      int               `json:"duration"`
	Resolution    string            `json:"resolution"`
	Ratio         string            `json:"ratio"`
	GenerateAudio *bool             `json:"generate_audio,omitempty"`
	Watermark     *bool             `json:"aigc_watermark,omitempty"`
	Extra         map[string]string `json:"extra,omitempty"`
}

// One table drives both normalizeH3 and the published MediaProfile.
type h3Spec struct {
	resolutions []string
	minDuration int
}

var h3Specs = map[string]h3Spec{
	"MiniMax-H3":           {resolutions: []string{"768P", "2K"}, minDuration: 4},
	"MiniMax-H3-Highspeed": {resolutions: []string{"480P", "768P"}, minDuration: 4},
	"MiniMax-H3-Lite":      {resolutions: []string{"480P", "768P"}, minDuration: 4},
	"MiniMax-H3-Max":       {resolutions: []string{"480P", "768P"}, minDuration: 5},
}

var h3Ratios = []string{"21:9", "16:9", "4:3", "1:1", "3:4", "9:16"}

const h3MaxDuration = 15

// Legacy V1 requests are not validated here, so only H3 publishes a profile.
func (a *TaskAdaptor) MediaProfile(upstreamModel string) *dto.MediaProfile {
	spec, ok := h3Specs[upstreamModel]
	if !ok {
		return nil
	}
	reference := dto.MediaReference{Mode: "none"}
	if prices := ratio_setting.GetH3VideoInputPrices(upstreamModel); prices != nil && prices.ImageUSDPerImage != nil {
		reference = dto.MediaReference{Mode: "optional", Field: "images", MaxCount: 9, List: true}
	}
	return &dto.MediaProfile{
		Kind:        "video",
		Duration:    &dto.MediaIntegerOption{Field: "duration", Encoding: "number", Min: spec.minDuration, Max: h3MaxDuration, Default: spec.minDuration},
		Resolution:  &dto.MediaChoiceOption{Field: "resolution", Values: slices.Clone(spec.resolutions), Default: "768P"},
		AspectRatio: &dto.MediaChoiceOption{Field: "ratio", Values: slices.Clone(h3Ratios), Default: "16:9"},
		Reference:   reference,
	}
}

func normalizeH3(raw map[string]any, upstreamModel string) (*h3Request, error) {
	spec, ok := h3Specs[upstreamModel]
	if !ok {
		return nil, fmt.Errorf("unsupported H3 model")
	}
	minDuration, resolutions := spec.minDuration, spec.resolutions
	allowed := map[string]bool{"image": true, "input_reference": true, "images": true, "aigc_watermark": true, "extra": true, "generate_audio": true, "model": true, "prompt": true, "content": true, "duration": true, "seconds": true, "resolution": true, "size": true, "ratio": true, "aspect_ratio": true, "metadata": true}
	for key := range raw {
		if !allowed[key] {
			return nil, fmt.Errorf("H3 parameter %q is not supported by the H3 gateway", key)
		}
	}
	// Merge only scalar aliases. A conflicting value is an error, never an
	// override of a priced field. Do not mutate the incoming body across retries.
	fields := make(map[string]any)
	for key, value := range raw {
		if key != "metadata" {
			fields[key] = value
		}
	}
	if value, exists := raw["metadata"]; exists {
		metadata, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("H3 metadata must be an object")
		}
		for key, value := range metadata {
			if !contains([]string{"duration", "seconds", "resolution", "size", "ratio", "aspect_ratio"}, key) {
				return nil, fmt.Errorf("H3 metadata field %q is not supported", key)
			}
			if old, exists := fields[key]; exists && fmt.Sprint(old) != fmt.Sprint(value) {
				return nil, fmt.Errorf("H3 metadata conflicts with %s", key)
			}
			fields[key] = value
		}
	}
	inputs, err := h3Content(raw)
	if err != nil {
		return nil, err
	}
	duration := 0
	for _, key := range []string{"duration", "seconds"} {
		value, exists := fields[key]
		if !exists {
			continue
		}
		var n int
		switch v := value.(type) {
		case float64:
			if math.IsNaN(v) || math.IsInf(v, 0) || v != math.Trunc(v) || v < float64(minDuration) || v > h3MaxDuration {
				return nil, fmt.Errorf("H3 duration must be an integer between %d and %d seconds", minDuration, h3MaxDuration)
			}
			n = int(v)
		case string:
			if key != "seconds" {
				return nil, fmt.Errorf("H3 duration must be a JSON integer")
			}
			n, err = strconv.Atoi(v)
			if err != nil || n < minDuration || n > h3MaxDuration {
				return nil, fmt.Errorf("H3 seconds must be an integer between %d and %d", minDuration, h3MaxDuration)
			}
		default:
			return nil, fmt.Errorf("invalid H3 duration type")
		}
		if duration != 0 && duration != n {
			return nil, fmt.Errorf("H3 seconds conflicts with duration")
		}
		duration = n
	}
	if duration == 0 {
		return nil, fmt.Errorf("H3 duration is required; no implicit billable default")
	}
	resolveString := func(keys []string, uppercase bool) (string, error) {
		result := ""
		for _, key := range keys {
			value, exists := fields[key]
			if !exists {
				continue
			}
			text, ok := value.(string)
			if !ok || strings.TrimSpace(text) == "" {
				return "", fmt.Errorf("H3 %s must be a non-empty string", key)
			}
			text = strings.TrimSpace(text)
			if uppercase {
				text = strings.ToUpper(text)
			}
			if result != "" && result != text {
				return "", fmt.Errorf("conflicting H3 %s aliases", keys[0])
			}
			result = text
		}
		return result, nil
	}
	ratio, err := resolveString([]string{"ratio", "aspect_ratio"}, false)
	if err != nil {
		return nil, err
	}
	if ratio != "" && ratio != "adaptive" && !contains(h3Ratios, ratio) {
		return nil, fmt.Errorf("unsupported H3 ratio")
	}
	resolutionKeys := []string{"resolution", "size"}
	if size, ok := fields["size"].(string); ok && strings.Contains(strings.ToLower(size), "x") {
		res, _ := fields["resolution"].(string)
		if !contains(h3Ratios, ratio) || !matchesH3PixelSize(size, res, ratio) {
			return nil, fmt.Errorf("H3 pixel size must match the explicit resolution and ratio")
		}
		resolutionKeys = []string{"resolution"}
	}
	resolution, err := resolveString(resolutionKeys, true)
	if err != nil {
		return nil, err
	}
	if !contains(resolutions, resolution) {
		return nil, fmt.Errorf("unsupported H3 resolution for model; allowed: %s", strings.Join(resolutions, ", "))
	}
	switch {
	case len(inputs.Items) == 1:
		if !contains(h3Ratios, ratio) {
			return nil, fmt.Errorf("H3 text-to-video requires an explicit ratio")
		}
	case inputs.Frames > 0:
		ratio = "adaptive"
	case ratio == "" || ratio == "adaptive":
		if upstreamModel == "MiniMax-H3-Lite" {
			return nil, fmt.Errorf("H3 Lite reference inputs require an explicit ratio")
		}
		ratio = "adaptive"
	}
	req := &h3Request{Model: upstreamModel, Content: inputs.Items, Duration: duration, Resolution: resolution, Ratio: ratio}
	for field, target := range map[string]**bool{"generate_audio": &req.GenerateAudio, "aigc_watermark": &req.Watermark} {
		if v, exists := raw[field]; exists {
			flag, ok := v.(bool)
			if !ok {
				return nil, fmt.Errorf("%s must be boolean", field)
			}
			*target = &flag
		}
	}
	if value, exists := raw["extra"]; exists {
		extra, ok := value.(map[string]any)
		mode, _ := extra["prompt_expansion_mode"].(string)
		if !ok || upstreamModel != "MiniMax-H3-Max" || (len(extra) != 0 && (len(extra) != 1 || !contains([]string{"disabled", "balanced", "quality"}, mode))) {
			return nil, fmt.Errorf("invalid H3 Max extra options")
		}
		if mode != "" {
			req.Extra = map[string]string{"prompt_expansion_mode": mode}
		}
	}
	return req, nil
}

// Treat only sub-pixel rounding as equivalent (e.g. 854x480 for 16:9).
// Do not guess the pixel dimensions of the provider's 2K tier.
func matchesH3PixelSize(size, resolution, ratio string) bool {
	pair := func(s, sep string) (int64, int64) {
		x, y, _ := strings.Cut(s, sep)
		a, e1 := strconv.ParseUint(x, 10, 16)
		b, e2 := strconv.ParseUint(y, 10, 16)
		if e1 != nil || e2 != nil || a == 0 || b == 0 {
			return 0, 0
		}
		return int64(a), int64(b)
	}
	w, h := pair(strings.ToLower(size), "x")
	a, b := pair(ratio, ":")
	if w == 0 || a == 0 || !strings.EqualFold(resolution, strconv.FormatInt(min(w, h), 10)+"P") {
		return false
	}
	d := w*b - h*a
	return -min(a, b) < d && d < min(a, b)
}

// PrepareTaskRequest runs after model mapping, before billing/any paid request.
func (a *TaskAdaptor) PrepareTaskRequest(c *gin.Context, info *relaycommon.RelayInfo) error {
	a.h3Body = nil
	raw, err := a.requestFields(c)
	if err != nil {
		return err
	}
	if !isH3Family(info.UpstreamModelName) {
		if _, exists := raw["content"]; exists {
			return fmt.Errorf("content-array video requests require an H3 upstream model")
		}
		return nil
	}
	if c.ContentType() != gin.MIMEJSON && c.ContentType() != gin.MIMEMultipartPOSTForm {
		return fmt.Errorf("H3 requires application/json or multipart/form-data")
	}
	payload, err := normalizeH3(raw, info.UpstreamModelName)
	if err != nil {
		return err
	}
	if _, expr := billing_setting.GetTieredExpr(info.OriginModelName); !expr {
		price, configured := ratio_setting.GetModelPrice(info.OriginModelName, false)
		if !configured {
			return fmt.Errorf("H3 requires an explicit task price or billing expression for the requested model")
		}
		if math.IsNaN(price) || math.IsInf(price, 0) || price < 0 || price > 1000000 {
			return fmt.Errorf("H3 fixed task price must be finite and between 0 and 1000000 USD")
		}
	}
	info.H3ReferencePrice, err = referencePrice(payload)
	if err != nil {
		return err
	}
	a.h3Body, err = common.Marshal(payload)
	if err != nil {
		return err
	}
	if len(a.h3Body) > maxMiniMaxBodyBytes {
		a.h3Body = nil
		return fmt.Errorf("encoded H3 request exceeds 64 MiB")
	}
	info.BillingRequestInput = &billingexpr.RequestInput{Body: append([]byte(nil), a.h3Body...), Headers: info.RequestHeaders, EvaluationAt: info.StartTime}
	return nil
}

type h3TaskResponse struct {
	Task *struct {
		ID       string `json:"id"`
		Status   string `json:"status"`
		Modality string `json:"modality"`
		Usage    struct {
			InputSeconds *int `json:"input_seconds"`
		} `json:"usage"`
		Content struct {
			URL string `json:"url"`
		} `json:"content"`
		Error *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	} `json:"task"`
	Error any `json:"error"`
}

func (a *TaskAdaptor) parseH3Result(body []byte) (*relaycommon.TaskInfo, error) {
	var response h3TaskResponse
	if err := common.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("invalid H3 query JSON")
	}
	task := response.Task
	if response.Error != nil || task == nil || task.ID == "" || (a.h3TaskID != "" && task.ID != a.h3TaskID) {
		return nil, fmt.Errorf("invalid H3 task response or mismatched task ID")
	}
	result := &relaycommon.TaskInfo{TaskID: task.ID}
	switch task.Status {
	case "queued":
		result.Status = model.TaskStatusQueued
		result.Progress = "20%"
	case "running":
		result.Status = model.TaskStatusInProgress
		result.Progress = "50%"
	case "succeeded":
		if task.Error != nil || (task.Modality != "" && task.Modality != "video") {
			return nil, fmt.Errorf("H3 success response is not a video result")
		}
		u, err := url.Parse(task.Content.URL)
		if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
			return nil, fmt.Errorf("H3 success response missing valid video URL")
		}
		result.Status = model.TaskStatusSuccess
		result.Progress = "100%"
		result.Url = task.Content.URL
		result.InputVideoSeconds = task.Usage.InputSeconds
	case "failed", "cancelled":
		result.Status = model.TaskStatusFailure
		result.Progress = "100%"
		result.Reason = "H3 task " + task.Status
		if task.Error != nil && task.Error.Code != "" {
			result.Reason += " (" + task.Error.Code + ")"
		}
	default:
		return nil, fmt.Errorf("unknown H3 task status")
	}
	// H3 usage tokens are not language tokens. Do not trigger generic token
	// settlement on top of the configured output-duration/fixed task charge.
	return result, nil
}
