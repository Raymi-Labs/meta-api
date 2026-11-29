package ratio_setting

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestH3VideoInputPriceConfig(t *testing.T) {
	before := H3VideoInputPricesJSON()
	t.Cleanup(func() { require.NoError(t, UpdateH3VideoInputPrices(before)) })
	const name = "MiniMax-H3-Highspeed"
	valid := `{"MiniMax-H3-Highspeed":{"video_usd_per_second":{"480P":1.3,"768P":2},"image_usd_per_image":0,"free_images_per_task":5}}`
	require.NoError(t, UpdateH3VideoInputPrices(valid))
	for _, raw := range []string{
		"null",
		`{"MiniMax-H3":{}}`,
		`{"MiniMax-H3":{"image_usd_per_image":-1,"free_images_per_task":3}}`,
		`{"MiniMax-H3":{"image_usd_per_image":1}}`,
		`{"MiniMax-H3":{"video_usd_per_second":{"480P":null}}}`,
		`{"MiniMax-H3-Image":{"image_usd_per_image":1,"free_images_per_task":0}}`,
	} {
		require.Error(t, UpdateH3VideoInputPrices(raw))
	}
	p := GetH3VideoInputPrices(name)
	require.NotNil(t, p)
	require.Equal(t, 1.3, *p.VideoUSDPerSecond["480P"])
	require.Zero(t, *p.ImageUSDPerImage)
	require.Equal(t, 5, *p.FreeImagesPerTask)
	require.Nil(t, GetH3VideoInputPrices("MiniMax-H3"))
}
