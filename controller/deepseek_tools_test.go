package controller

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDeepSeekToolResponseBound(t *testing.T) {
	for _, tc := range []struct {
		name     string
		declared int64
		data     string
		wantErr  bool
	}{
		{"at limit", 4, "1234", false}, {"chunked at limit", -1, "1234", false},
		{"declared over limit", 5, "", true}, {"chunked over limit", -1, "12345", true}, {"actual over limit", 1, "12345", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &http.Response{ContentLength: tc.declared, Body: io.NopCloser(strings.NewReader(tc.data))}
			got, err := readDeepSeekToolResponse(r, 4)
			if tc.wantErr {
				require.Error(t, err)
				require.Nil(t, got)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.data, string(got))
		})
	}
}
