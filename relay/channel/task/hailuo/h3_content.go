package hailuo

import (
	"encoding/base64"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"
)

type h3Item struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	ImageURL *h3URL `json:"image_url,omitempty"`
	VideoURL *h3URL `json:"video_url,omitempty"`
	AudioURL *h3URL `json:"audio_url,omitempty"`
	Role     string `json:"role,omitempty"`
}

type h3URL struct {
	URL string `json:"url"`
}

type h3Inputs struct {
	Items                  []h3Item
	Images, Videos, Frames int
}

func validH3Source(source, kind string) bool {
	if strings.HasPrefix(source, "data:") {
		header, data, ok := strings.Cut(source, ",")
		var formats []string
		var limit int64
		switch kind {
		case "image_url":
			formats = []string{"image/jpeg", "image/jpg", "image/png", "image/webp", "image/heic", "image/heif"}
			limit = 30 << 20
		case "video_url":
			formats = []string{"video/mp4"}
			limit = 50 << 20
		case "audio_url":
			formats = []string{"audio/mpeg", "audio/mp3", "audio/wav", "audio/x-wav"}
			limit = 15 << 20
		}
		mime, b64 := strings.CutSuffix(strings.TrimPrefix(header, "data:"), ";base64")
		if !ok || !b64 || !slices.Contains(formats, mime) || int64(len(data)) > (limit+2)/3*4 {
			return false
		}
		n, err := io.Copy(io.Discard, base64.NewDecoder(base64.StdEncoding, strings.NewReader(data)))
		return err == nil && n > 0 && n <= limit
	}
	u, err := url.Parse(source)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil
}

// Only the mapped H3 adapter interprets MiniMax roles. The gateway never
// downloads user-supplied media or resolves another tenant's MiniMax file ID.
func h3Content(raw map[string]any) (h3Inputs, error) {
	var in h3Inputs
	prompt, hasPrompt := raw["prompt"].(string)
	if _, exists := raw["prompt"]; exists && !hasPrompt {
		return in, fmt.Errorf("prompt must be a string")
	}
	items, hasContent := raw["content"].([]any)
	if _, exists := raw["content"]; exists && (!hasContent || len(items) == 0 || len(items) > 16) {
		return in, fmt.Errorf("invalid H3 content array")
	}
	for _, key := range []string{"image", "input_reference"} {
		v, exists := raw[key]
		if !exists {
			continue
		}
		if _, withImages := raw["images"]; withImages || hasContent || len(items) > 0 {
			return in, fmt.Errorf("use only one H3 media source")
		}
		if obj, ok := v.(map[string]any); ok && len(obj) == 1 {
			v = obj["url"]
		}
		items = []any{map[string]any{"type": "image_url", "image_url": map[string]any{"url": v}, "role": "first_frame"}}
	}
	if refs, exists := raw["images"]; exists {
		images, ok := refs.([]any)
		if !ok || len(images) == 0 || len(images) > 9 || hasContent {
			return in, fmt.Errorf("use images (1-9 reference images) or native content")
		}
		for _, image := range images {
			items = append(items, map[string]any{"type": "image_url", "image_url": map[string]any{"url": image}, "role": "reference_image"})
		}
	}
	counts := map[string]int{}
	for _, value := range items {
		item, ok := value.(map[string]any)
		kind, _ := item["type"].(string)
		if !ok {
			return in, fmt.Errorf("invalid H3 content item")
		}
		if kind == "text" {
			t, ok := item["text"].(string)
			if !ok || len(item) != 2 || counts["text"] != 0 || (hasPrompt && prompt != t) {
				return in, fmt.Errorf("invalid or conflicting H3 text")
			}
			counts["text"]++
			prompt = t
			in.Items = append(in.Items, h3Item{Type: "text", Text: t})
			continue
		}
		obj, _ := item[kind].(map[string]any)
		source, _ := obj["url"].(string)
		role, hasRole := item["role"].(string)
		expected := 2
		if _, exists := item["role"]; exists {
			expected++
			if !hasRole || role == "" {
				return in, fmt.Errorf("invalid H3 media role")
			}
		}
		if len(item) != expected || len(obj) != 1 || !slices.Contains([]string{"image_url", "video_url", "audio_url"}, kind) || !validH3Source(source, kind) {
			return in, fmt.Errorf("invalid H3 media item or unsupported URL source")
		}
		media := h3Item{Type: kind, Role: role}
		switch kind {
		case "image_url":
			if !hasRole {
				role = "first_frame"
				media.Role = role
				counts["implicit_frame"]++
			}
			if !slices.Contains([]string{"reference_image", "first_frame", "last_frame"}, role) {
				return in, fmt.Errorf("invalid H3 image role")
			}
			media.ImageURL = &h3URL{source}
			in.Images++
			if role != "reference_image" {
				in.Frames++
			}
		case "video_url":
			if role != "reference_video" {
				return in, fmt.Errorf("video_url requires reference_video role")
			}
			media.VideoURL = &h3URL{source}
			in.Videos++
		case "audio_url":
			if role != "reference_audio" {
				return in, fmt.Errorf("audio_url requires reference_audio role")
			}
			media.AudioURL = &h3URL{source}
		}
		counts[role]++
		in.Items = append(in.Items, media)
	}
	if strings.TrimSpace(prompt) == "" || utf8.RuneCountInString(prompt) > 7000 {
		return in, fmt.Errorf("H3 requires a non-empty prompt of at most 7000 characters")
	}
	if counts["text"] == 0 {
		in.Items = append([]h3Item{{Type: "text", Text: prompt}}, in.Items...)
	}
	if counts["reference_image"] > 9 || in.Videos > 3 || counts["reference_audio"] > 3 || counts["first_frame"] > 1 || counts["last_frame"] > 1 || (counts["implicit_frame"] > 0 && in.Images != 1) {
		return in, fmt.Errorf("H3 media count exceeds the allowed role combination")
	}
	if in.Frames > 0 && counts["reference_image"]+in.Videos+counts["reference_audio"] > 0 {
		return in, fmt.Errorf("H3 first/last frames cannot be combined with reference media")
	}
	return in, nil
}
