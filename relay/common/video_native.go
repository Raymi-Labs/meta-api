package common

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/gin-gonic/gin"
)

// These adapters already deserialize their provider-specific fields from
// metadata. Accept the wire spelling directly, using the same typed converter.
var videoNativeFields = map[int][]string{
	constant.ChannelTypeAli:         {"input", "parameters"},
	constant.ChannelTypeDoubaoVideo: {"content", "return_last_frame", "service_tier", "execution_expires_after", "generate_audio", "draft", "ratio", "frames", "seed", "camera_fixed", "watermark"},
	constant.ChannelTypeKling:       {"negative_prompt", "cfg_scale", "image_tail", "static_mask", "dynamic_masks", "camera_control", "aspect_ratio"},
	constant.ChannelTypeVidu:        {"seed", "movement_amplitude", "bgm"},
	constant.ChannelTypeJimeng:      {"seed", "frames", "image_urls", "binary_data_base64", "aspect_ratio"},
	constant.ChannelTypeMiniMax:     {"first_frame_image", "last_frame_image", "subject_reference", "prompt_optimizer", "fast_pretreatment", "aigc_watermark", "resolution"},
}

func decodeVideoTask(c *gin.Context, info *RelayInfo, req *TaskSubmitReq) error {
	if info.ChannelMeta == nil || !strings.HasPrefix(c.GetHeader("Content-Type"), "application/json") {
		return common.UnmarshalBodyReusable(c, req)
	}
	ch := info.ChannelType
	if ch == constant.ChannelTypeVolcEngine {
		ch = constant.ChannelTypeDoubaoVideo
	}
	fields := videoNativeFields[ch]
	veo := ch == constant.ChannelTypeGemini || ch == constant.ChannelTypeVertexAi
	if len(fields) == 0 && !veo {
		return common.UnmarshalBodyReusable(c, req)
	}
	var raw map[string]any
	if err := common.UnmarshalBodyReusable(c, &raw); err != nil {
		return err
	}
	return DecodeNativeVideoFields(raw, ch, req)
}

// DecodeNativeVideoFields merges provider fields into the shared task DTO for
// already-decoded inputs (including MiniMax photo uploads), using JSON's rules.
func DecodeNativeVideoFields(raw map[string]any, ch int, req *TaskSubmitReq) error {
	fields := videoNativeFields[ch]
	veo := ch == constant.ChannelTypeGemini || ch == constant.ChannelTypeVertexAi
	if ch == constant.ChannelTypeKling {
		if s, ok := raw["duration"].(string); ok {
			n, err := strconv.Atoi(s)
			if err != nil || n <= 0 {
				return fmt.Errorf("invalid Kling duration")
			}
			raw["duration"] = n
		}
	}
	spec, err := common.Marshal(raw)
	if err != nil {
		return err
	}
	if err := common.Unmarshal(spec, req); err != nil {
		return err
	}
	merge := func(k string, v any) error {
		if req.Metadata == nil {
			req.Metadata = make(map[string]any)
		}
		if prior, exists := req.Metadata[k]; exists && !reflect.DeepEqual(prior, v) {
			return fmt.Errorf("native field %s conflicts with metadata", k)
		}
		req.Metadata[k] = v
		return nil
	}
	for _, k := range fields {
		if v, ok := raw[k]; ok {
			if err := merge(k, v); err != nil {
				return err
			}
		}
	}
	var nativePrompt string
	switch {
	case ch == constant.ChannelTypeAli:
		input, _ := raw["input"].(map[string]any)
		nativePrompt, _ = input["prompt"].(string)
	case ch == constant.ChannelTypeDoubaoVideo:
		items, _ := raw["content"].([]any)
		for _, v := range items {
			item, _ := v.(map[string]any)
			if item["type"] == "text" {
				nativePrompt, _ = item["text"].(string)
				break
			}
		}
	case veo:
		if value, ok := raw["instances"]; ok {
			items, ok := value.([]any)
			if !ok || len(items) != 1 {
				return fmt.Errorf("Veo requires one instance")
			}
			instance, ok := items[0].(map[string]any)
			if !ok {
				return fmt.Errorf("invalid Veo instance")
			}
			nativePrompt, _ = instance["prompt"].(string)
		}
		if v, exists := raw["parameters"]; exists {
			params, ok := v.(map[string]any)
			if !ok {
				return fmt.Errorf("invalid Veo parameters")
			}
			for k, v := range params {
				if err := merge(k, v); err != nil {
					return err
				}
			}
		}
	}
	if nativePrompt != "" {
		if req.Prompt != "" && req.Prompt != nativePrompt {
			return fmt.Errorf("prompt conflicts with provider input")
		}
		req.Prompt = nativePrompt
	}
	return nil
}
