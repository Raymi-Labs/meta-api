package operation_setting

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStreamStallSetting(t *testing.T) {
	require.Equal(t, 180, GetRouteRoutingSetting().StreamStallTimeoutSeconds)
	old := routeRoutingSetting
	t.Cleanup(func() { routeRoutingSetting = old })
	for input, want := range map[int]int{-1: 0, 0: 0, 1: 30, 29: 30, 30: 30, 181: 181, 600: 600, 601: 600} {
		routeRoutingSetting.StreamStallTimeoutSeconds = input
		require.Equal(t, want, GetRouteRoutingSetting().StreamStallTimeoutSeconds, "input %d", input)
	}
}
