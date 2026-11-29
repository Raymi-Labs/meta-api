package dto

import (
	"errors"
	"regexp"
	"slices"
	"strings"
)

// MediaProfile is the request contract an adaptor enforces for one upstream model; fields are its exact JSON keys.
type MediaProfile struct {
	Kind        string              `json:"kind"`
	Duration    *MediaIntegerOption `json:"duration,omitempty"`
	Resolution  *MediaChoiceOption  `json:"resolution,omitempty"`
	AspectRatio *MediaChoiceOption  `json:"aspectRatio,omitempty"`
	Size        *MediaChoiceOption  `json:"size,omitempty"`
	Reference   MediaReference      `json:"reference"`
}

type MediaChoiceOption struct {
	Field   string   `json:"field"`
	Values  []string `json:"values"`
	Default string   `json:"default"`
}

// Values, when set, narrow [Min, Max]; Encoding "string" sends the integer as a JSON string.
type MediaIntegerOption struct {
	Field    string `json:"field"`
	Encoding string `json:"encoding"`
	Min      int    `json:"min"`
	Max      int    `json:"max"`
	Values   []int  `json:"values,omitempty"`
	Default  int    `json:"default"`
}

type MediaReference struct {
	Mode     string `json:"mode"`
	Field    string `json:"field,omitempty"`
	MaxCount int    `json:"maxCount,omitempty"`
	// List sends an array even for one image.
	List bool `json:"list,omitempty"`
}

var (
	mediaFieldPattern = regexp.MustCompile(`^(metadata\.)?[a-z][a-z0-9_]{0,63}$`)
	mediaValuePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9:*._-]{0,31}$`)
)

func (p *MediaProfile) Validate() error {
	if p == nil || p.Kind != "video" {
		return errors.New("media profile kind must be video")
	}
	// Clients hold one frame selection: a ratio or a pixel size, never both.
	if p.AspectRatio != nil && p.Size != nil {
		return errors.New("media profile cannot declare both aspect ratio and size")
	}
	fields := map[string]bool{}
	claim := func(field string) error {
		name := strings.TrimPrefix(field, "metadata.")
		if !mediaFieldPattern.MatchString(field) || fields[field] || slices.Contains([]string{"model", "prompt", "content", "metadata"}, name) {
			return errors.New("media profile field is invalid, reserved or duplicated")
		}
		fields[field] = true
		return nil
	}
	if d := p.Duration; d != nil {
		if err := claim(d.Field); err != nil {
			return err
		}
		if (d.Encoding != "number" && d.Encoding != "string") || d.Min < 1 || d.Max < d.Min || d.Max > 3600 {
			return errors.New("media duration range or encoding is invalid")
		}
		if len(d.Values) > 0 && (!slices.IsSorted(d.Values) || len(slices.Compact(slices.Clone(d.Values))) != len(d.Values) || d.Values[0] < d.Min || d.Values[len(d.Values)-1] > d.Max) {
			return errors.New("media duration values must be sorted, unique and within range")
		}
		if d.Default < d.Min || d.Default > d.Max || (len(d.Values) > 0 && !slices.Contains(d.Values, d.Default)) {
			return errors.New("media duration default is not accepted")
		}
	}
	for _, option := range []*MediaChoiceOption{p.Resolution, p.AspectRatio, p.Size} {
		if option == nil {
			continue
		}
		if err := claim(option.Field); err != nil {
			return err
		}
		if len(option.Values) == 0 || len(option.Values) > 64 || !slices.Contains(option.Values, option.Default) {
			return errors.New("media choice values or default are invalid")
		}
		seen := map[string]bool{}
		for _, value := range option.Values {
			if !mediaValuePattern.MatchString(value) || seen[value] {
				return errors.New("media choice value is invalid or duplicated")
			}
			seen[value] = true
		}
	}
	r := p.Reference
	switch r.Mode {
	case "none":
		if r.Field != "" || r.MaxCount != 0 || r.List {
			return errors.New("media reference mode none cannot declare inputs")
		}
	case "optional", "required":
		if err := claim(r.Field); err != nil {
			return err
		}
		if r.MaxCount < 1 || r.MaxCount > 64 || (!r.List && r.MaxCount != 1) {
			return errors.New("media reference count or list encoding is invalid")
		}
	default:
		return errors.New("media reference mode is invalid")
	}
	return nil
}
