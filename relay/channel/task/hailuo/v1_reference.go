package hailuo

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
)

func (a *TaskAdaptor) v1Request(c *gin.Context, info *relaycommon.RelayInfo, raw map[string]any) (*VideoRequest, error) {
	if _, exists := raw["content"]; exists {
		return nil, fmt.Errorf("content-array video requests require an H3 upstream model")
	}
	metadata, err := v1Metadata(raw["metadata"])
	if err != nil {
		return nil, err
	}
	if c.Request != nil && c.ContentType() == gin.MIMEMultipartPOSTForm {
		for _, key := range []string{"generate_audio", "extra", "ratio"} {
			if _, ok := raw[key]; ok {
				return nil, fmt.Errorf("%s is not supported by Hailuo V1 uploads", key)
			}
		}
		for k := range metadata {
			switch k {
			case "prompt", "duration", "resolution", "prompt_optimizer", "fast_pretreatment", "aigc_watermark", "input_reference", "images", "image", "first_frame_image", "last_frame_image", "subject_reference":
			default:
				return nil, fmt.Errorf("unsupported Hailuo V1 upload metadata field")
			}
		}
	}
	var req relaycommon.TaskSubmitReq
	if err := relaycommon.DecodeNativeVideoFields(raw, constant.ChannelTypeMiniMax, &req); err != nil {
		return nil, err
	}
	if req.Seconds != "" {
		seconds, err := strconv.Atoi(req.Seconds)
		if err != nil || seconds <= 0 || (req.Duration != 0 && req.Duration != seconds) {
			return nil, fmt.Errorf("invalid or conflicting Hailuo seconds/duration")
		}
		req.Duration = seconds
	}
	photos := make(map[string]any)
	// The native decoder already merged V1 frame/subject fields (and detected
	// conflicting metadata). Keep its scalar options, including explicit false.
	for k, v := range req.Metadata {
		key := strings.ToLower(k)
		switch key {
		case "content", "image_url", "reference_images", "reference_image":
			return nil, fmt.Errorf("unsupported Hailuo image field; use images or native V1 roles")
		case "image", "images", "input_reference", "first_frame_image", "last_frame_image", "subject_reference":
			if _, dup := photos[key]; dup {
				return nil, fmt.Errorf("duplicate Hailuo photo field")
			}
			photos[key] = v
			delete(req.Metadata, k)
		}
	}
	for _, key := range []string{"image", "images", "input_reference"} {
		if v, exists := raw[key]; exists {
			if _, dup := photos[key]; dup {
				return nil, fmt.Errorf("duplicate Hailuo photo field")
			}
			photos[key] = v
		}
	}
	if err := relaycommon.ValidateAndStoreTaskRequest(c, info, constant.TaskActionGenerate, req); err != nil {
		return nil, err.Error
	}
	body, err := a.convertToRequestPayload(&req, info)
	if err != nil {
		return nil, err
	}
	if len(photos) > 0 {
		body.Resolution = strings.ToUpper(strings.TrimSpace(body.Resolution))
	}
	if err := applyV1Photos(photos, body); err != nil {
		return nil, err
	}
	return body, nil
}

func v1Metadata(v any) (map[string]any, error) {
	switch m := v.(type) {
	case nil:
		return nil, nil
	case map[string]any:
		return m, nil
	case string:
		var obj map[string]any
		if err := common.UnmarshalJsonStr(m, &obj); err == nil && obj != nil {
			return obj, nil
		}
	}
	return nil, fmt.Errorf("Hailuo metadata must contain a JSON object")
}

func applyV1Photos(raw map[string]any, body *VideoRequest) error {
	if len(raw) == 0 {
		return nil
	}
	limit := 1
	if body.Model == "MiniMax-Hailuo-02" {
		limit = 2
	}
	photos, err := unifiedPhotos(raw, limit)
	if err != nil {
		return err
	}
	first, hasFirst := raw["first_frame_image"]
	last, hasLast := raw["last_frame_image"]
	subject, hasSubject := raw["subject_reference"]
	if len(photos) > 0 && (hasFirst || hasLast || hasSubject) {
		return fmt.Errorf("use either unified or native Hailuo image fields")
	}
	if hasSubject {
		if hasFirst || hasLast || body.Model != "S2V-01" {
			return fmt.Errorf("subject_reference requires S2V-01 and cannot be mixed with frames")
		}
		items, ok := subject.([]any)
		if !ok || len(items) != 1 {
			return fmt.Errorf("S2V-01 requires one character reference")
		}
		item, ok := items[0].(map[string]any)
		imgs, _ := item["image"].([]any)
		if !ok || len(item) != 2 || item["type"] != "character" || len(imgs) != 1 {
			return fmt.Errorf("S2V-01 requires a character with one image")
		}
		s, ok := imgs[0].(string)
		if !ok {
			return fmt.Errorf("invalid S2V-01 image")
		}
		photos = []string{s}
	} else if hasFirst || hasLast {
		if body.Model == "S2V-01" {
			return fmt.Errorf("S2V-01 accepts a character reference, not a frame")
		}
		// Hailuo-02 supports a last frame on its own as well as a pair.
		if hasLast && body.Model != "MiniMax-Hailuo-02" {
			return fmt.Errorf("last_frame_image requires MiniMax-Hailuo-02")
		}
		if hasFirst {
			s, ok := first.(string)
			if !ok {
				return fmt.Errorf("invalid first_frame_image")
			}
			photos = append(photos, s)
		}
		if hasLast {
			s, ok := last.(string)
			if !ok {
				return fmt.Errorf("invalid last_frame_image")
			}
			photos = append(photos, s)
		}
	}
	switch body.Model {
	case "MiniMax-Hailuo-02":
		if len(photos) > 2 {
			return fmt.Errorf("MiniMax-Hailuo-02 accepts at most a first and a last frame")
		}
		if hasLast && !hasFirst {
			body.LastFrameImage = photos[0]
		} else {
			body.FirstFrameImage = photos[0]
			if len(photos) == 2 {
				body.LastFrameImage = photos[1]
			}
		}
	case "MiniMax-Hailuo-2.3", "MiniMax-Hailuo-2.3-Fast", "I2V-01", "I2V-01-live", "I2V-01-Director":
		if len(photos) != 1 {
			return fmt.Errorf("this Hailuo model accepts exactly one first-frame image")
		}
		body.FirstFrameImage = photos[0]
	case "S2V-01":
		if len(photos) != 1 {
			return fmt.Errorf("S2V-01 accepts one character reference")
		}
		body.SubjectReference = []SubjectReference{{Type: "character", Image: photos}}
	default:
		return fmt.Errorf("this Hailuo model does not support image input")
	}
	config := GetModelConfig(body.Model)
	// The legacy I2V/S2V image-input profiles use the 720P output tier.
	if !strings.HasPrefix(body.Model, "MiniMax-Hailuo-") && body.Resolution != Resolution720P {
		return fmt.Errorf("legacy I2V/S2V photo requests require 720P")
	}
	if body.Duration == nil || !containsInt(config.SupportedDurations, *body.Duration) || !contains(config.SupportedResolutions, body.Resolution) ||
		(body.Resolution == Resolution1080P && *body.Duration != 6) || (body.LastFrameImage != "" && body.Resolution == Resolution512P) {
		return fmt.Errorf("unsupported Hailuo duration or resolution for these photos")
	}
	budget := int64(maxMiniMaxBodyBytes)
	for _, s := range photos {
		if err := validateMiniMaxPhoto(s, false, &budget); err != nil {
			return err
		}
	}
	return nil
}
