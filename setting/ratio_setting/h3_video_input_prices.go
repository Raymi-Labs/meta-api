package ratio_setting

import (
	"fmt"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/types"
)

const H3VideoInputPricesOption = "H3VideoInputPrices"

// Video inputs are priced by the selected output resolution. Image inputs use
// one marginal price above the per-task allowance, independent of resolution.
type H3VideoInputPrices struct {
	VideoUSDPerSecond map[string]*float64 `json:"video_usd_per_second,omitempty"`
	ImageUSDPerImage  *float64            `json:"image_usd_per_image,omitempty"`
	FreeImagesPerTask *int                `json:"free_images_per_task,omitempty"`
}

var h3InputPrices = types.NewRWMap[string, H3VideoInputPrices]()

func GetH3VideoInputPrices(name string) *H3VideoInputPrices {
	prices, ok := h3InputPrices.Get(name)
	if !ok {
		return nil
	}
	return &prices
}

func H3VideoInputPricesJSON() string {
	return h3InputPrices.MarshalJSONString()
}

func ParseH3VideoInputPrices(raw string) (map[string]H3VideoInputPrices, error) {
	var prices map[string]H3VideoInputPrices
	if err := common.UnmarshalJsonStr(raw, &prices); err != nil {
		return nil, err
	}
	if prices == nil {
		return nil, fmt.Errorf("H3 video input prices must be an object")
	}
	for name, entry := range prices {
		switch name {
		case "MiniMax-H3", "MiniMax-H3-Highspeed", "MiniMax-H3-Lite", "MiniMax-H3-Max":
		default:
			return nil, fmt.Errorf("unsupported H3 video model %q", name)
		}
		if len(entry.VideoUSDPerSecond) == 0 && entry.ImageUSDPerImage == nil {
			return nil, fmt.Errorf("%s: missing input prices", name)
		}
		for resolution, rate := range entry.VideoUSDPerSecond {
			if (resolution != "480P" && resolution != "768P" && resolution != "2K") || rate == nil || *rate < 0 || *rate > 1000000 {
				return nil, fmt.Errorf("%s: invalid video input rate for %s", name, resolution)
			}
		}
		if (entry.ImageUSDPerImage == nil) != (entry.FreeImagesPerTask == nil) ||
			(entry.ImageUSDPerImage != nil && (*entry.ImageUSDPerImage < 0 || *entry.ImageUSDPerImage > 1000000 || *entry.FreeImagesPerTask < 0)) {
			return nil, fmt.Errorf("%s: image input price and free image count must be configured together as non-negative values", name)
		}
	}
	return prices, nil
}

func UpdateH3VideoInputPrices(raw string) error {
	prices, err := ParseH3VideoInputPrices(raw)
	if err == nil {
		h3InputPrices.ReplaceAll(prices)
	}
	return err
}
