package dto

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestMediaProfileValidate(t *testing.T) {
	valid := func() *MediaProfile {
		return &MediaProfile{
			Kind:        "video",
			Duration:    &MediaIntegerOption{Field: "duration", Encoding: "number", Min: 4, Max: 15, Default: 4},
			Resolution:  &MediaChoiceOption{Field: "resolution", Values: []string{"768P", "2K"}, Default: "768P"},
			AspectRatio: &MediaChoiceOption{Field: "metadata.ratio", Values: []string{"16:9", "9:16"}, Default: "16:9"},
			Reference:   MediaReference{Mode: "optional", Field: "images", MaxCount: 4, List: true},
		}
	}
	require.NoError(t, valid().Validate())
	encoded, err := common.Marshal(valid())
	require.NoError(t, err)
	require.JSONEq(t, `{"kind":"video","duration":{"field":"duration","encoding":"number","min":4,"max":15,"default":4},"resolution":{"field":"resolution","values":["768P","2K"],"default":"768P"},"aspectRatio":{"field":"metadata.ratio","values":["16:9","9:16"],"default":"16:9"},"reference":{"mode":"optional","field":"images","maxCount":4,"list":true}}`, string(encoded))

	for name, mutate := range map[string]func(*MediaProfile){
		"image kind": func(p *MediaProfile) { p.Kind = "image" },
		"ratio and size": func(p *MediaProfile) {
			p.Size = &MediaChoiceOption{Field: "size", Values: []string{"1280x720"}, Default: "1280x720"}
		},
		"reserved field":      func(p *MediaProfile) { p.Resolution.Field = "model" },
		"reserved metadata":   func(p *MediaProfile) { p.AspectRatio.Field = "metadata.prompt" },
		"nested field":        func(p *MediaProfile) { p.AspectRatio.Field = "metadata.a.b" },
		"duplicate field":     func(p *MediaProfile) { p.AspectRatio.Field = "resolution" },
		"default not listed":  func(p *MediaProfile) { p.Resolution.Default = "1080P" },
		"duplicate value":     func(p *MediaProfile) { p.Resolution.Values = []string{"2K", "2K"}; p.Resolution.Default = "2K" },
		"unsafe value":        func(p *MediaProfile) { p.Resolution.Values = []string{"2K\n"}; p.Resolution.Default = "2K\n" },
		"unknown encoding":    func(p *MediaProfile) { p.Duration.Encoding = "float" },
		"inverted range":      func(p *MediaProfile) { p.Duration.Min, p.Duration.Max = 15, 4 },
		"unsorted values":     func(p *MediaProfile) { p.Duration.Values = []int{10, 6}; p.Duration.Default = 6 },
		"values out of range": func(p *MediaProfile) { p.Duration.Values = []int{4, 16} },
		"default outside":     func(p *MediaProfile) { p.Duration.Values = []int{6, 10} },
		"none with inputs":    func(p *MediaProfile) { p.Reference = MediaReference{Mode: "none", Field: "images"} },
		"missing input field": func(p *MediaProfile) { p.Reference.Field = "" },
		"single as list":      func(p *MediaProfile) { p.Reference.List = false },
		"unknown mode":        func(p *MediaProfile) { p.Reference.Mode = "first_frame" },
	} {
		profile := valid()
		mutate(profile)
		require.Error(t, profile.Validate(), name)
	}
	var missing *MediaProfile
	require.Error(t, missing.Validate())
}
