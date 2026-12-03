package outputbudget

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWireBudgetBoundaries(t *testing.T) {
	const path, model = "/v1/responses", "gpt-6.2-sol"
	// Tool arguments and quoted prompt content do not set a request budget.
	require.Nil(t, CheckJSON(path, model, []byte(`{"input":[{"max_output_tokens":899905181}],"max_output_tokens":128000}`)))
	require.Nil(t, CheckJSON("/v1/embeddings", model, []byte(`{"max_output_tokens":899905181}`)))
	decimal := strings.Repeat("9", 128)
	err := CheckJSON(path, model, []byte(`{"max_output_tokens":`+decimal+`}`))
	require.NotNil(t, err)
	require.Contains(t, err.Error(), "128 位")
	require.Contains(t, err.Error(), "128000")
	require.NotContains(t, err.Error(), decimal)
}

func TestSkippedLegacyLimitRequiresValidPositiveCompletion(t *testing.T) {
	const path, model = "/v1/chat/completions", "gpt-6.2-sol"
	for _, primary := range []string{"0", "null", "128001", "-1", "2.5"} {
		body := []byte(`{"max_tokens":200000,"max_completion_tokens":` + primary + `}`)
		require.NotNil(t, CheckJSON(path, model, body), primary)
	}
	for _, invalid := range []string{`"max_tokens":1073741824`, `"max_tokens":18446744073709551616`, `"max_tokens":200000,"MAX_TOKENS":8`} {
		err, pending := inspectJSON(path, model, []byte(`{`+invalid+`,"max_completion_tokens":8192}`))
		require.NotNil(t, err)
		require.Nil(t, pending)
	}
	err, pending := inspectJSON(path, model, []byte(`{"max_tokens":200000,"max_completion_tokens":8192}`))
	require.Nil(t, err)
	require.NotNil(t, pending)
	require.Equal(t, "max_tokens", pending.ToOpenAIError().Param)
}
