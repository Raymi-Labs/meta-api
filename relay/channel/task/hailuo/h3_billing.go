package hailuo

import (
	"fmt"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

// Remote reference-video length is known only to MiniMax. Take the published
// aggregate limit as the hold and settle from the authenticated query response.
func referencePrice(req *h3Request) (*relaycommon.H3ReferencePrice, error) {
	images, videos := 0, 0
	for _, item := range req.Content {
		if item.ImageURL != nil {
			images++
		}
		if item.VideoURL != nil {
			videos++
		}
	}
	if images+videos == 0 {
		return nil, nil
	}
	prices := ratio_setting.GetH3VideoInputPrices(req.Model)
	quote := &relaycommon.H3ReferencePrice{}
	if images > 0 {
		if prices == nil || prices.ImageUSDPerImage == nil || prices.FreeImagesPerTask == nil {
			return nil, fmt.Errorf("H3 image input price is not configured for %s", req.Model)
		}
		quote.ImageUSD = float64(max(0, images-*prices.FreeImagesPerTask)) * (*prices.ImageUSDPerImage)
	}
	if videos > 0 {
		if prices == nil || prices.VideoUSDPerSecond[req.Resolution] == nil {
			return nil, fmt.Errorf("H3 video input price is not configured for %s %s", req.Model, req.Resolution)
		}
		quote.VideoUSDPerSecond = *prices.VideoUSDPerSecond[req.Resolution]
	}
	return quote, nil
}
