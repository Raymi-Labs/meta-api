package hailuo

import (
	"fmt"
	"image"
	"net/url"
	"strings"

	"github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
)

// The unified reference fields describe one source, never a list of fallbacks.
func unifiedPhotos(raw map[string]any, limit int) ([]string, error) {
	var photos []string
	for _, key := range []string{"input_reference", "image", "images"} {
		v, ok := raw[key]
		if !ok {
			continue
		}
		if photos != nil {
			return nil, fmt.Errorf("use only one of input_reference, image or images")
		}
		if key == "images" {
			items, ok := v.([]any)
			if !ok || len(items) == 0 || len(items) > limit {
				return nil, fmt.Errorf("images must be a non-empty array of up to %d photos", limit)
			}
			for _, item := range items {
				s, ok := item.(string)
				if !ok || s == "" {
					return nil, fmt.Errorf("images must contain non-empty image URLs or data URIs")
				}
				photos = append(photos, s)
			}
		} else {
			s, ok := v.(string)
			if !ok || s == "" {
				return nil, fmt.Errorf("%s must be an image URL or data URI", key)
			}
			photos = []string{s}
		}
	}
	return photos, nil
}

// Only pass remote URLs through. Provider file handles are tied to a shared
// channel credential, not to the authenticated gateway user.
func validateMiniMaxPhoto(s string, h3 bool, budget *int64) error {
	if strings.HasPrefix(s, "data:") {
		cfg, err := taskcommon.ValidateInlinePhoto(s, budget)
		if err != nil {
			return err
		}
		return miniMaxPhotoDimensions(cfg, h3)
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || strings.TrimSpace(s) != s {
		return fmt.Errorf("use an HTTP(S) image URL without credentials or an image data URI")
	}
	return nil
}

func miniMaxPhotoDimensions(cfg image.Config, h3 bool) error {
	short, long := min(cfg.Width, cfg.Height), max(cfg.Width, cfg.Height)
	if long*2 > short*5 || (h3 && (short < 256 || long > 5760)) || (!h3 && short <= 300) {
		return fmt.Errorf("photo dimensions or aspect ratio outside MiniMax model limits")
	}
	return nil
}
