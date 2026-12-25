package common

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDecodeJsonStrictDisallowUnknownFields(t *testing.T) {
	type payload struct {
		StartDate string `json:"start_date"`
		EndDate   string `json:"end_date"`
	}

	var ok payload
	require.NoError(t, DecodeJsonStrictDisallowUnknownFields(strings.NewReader(`{"start_date":"2026-12-20","end_date":"2026-12-25"}`), &ok))
	require.Equal(t, payload{StartDate: "2026-12-20", EndDate: "2026-12-25"}, ok)

	for _, raw := range []string{
		"",
		"{",
		`{"start_date":"2026-12-20","end_date":"2026-12-25","user_id":2}`,
		`{"start_date":"2026-12-20","end_date":"2026-12-25"}{}`,
		`{"start_date":123,"end_date":"2026-12-25"}`,
	} {
		var dst payload
		require.Error(t, DecodeJsonStrictDisallowUnknownFields(strings.NewReader(raw), &dst), "raw=%s", raw)
	}
	var dst payload
	require.Error(t, DecodeJsonStrictDisallowUnknownFields(nil, &dst))
}
