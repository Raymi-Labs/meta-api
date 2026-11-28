package claude

import (
	"encoding/json"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestClaudeConversionPreservesSchemaPayload(t *testing.T) {
	schema := `{"type":"object","properties":{"reasoning":{"type":"string"},"answer":{"type":"integer","minimum":9007199254740993}},"required":["reasoning","answer"]}`
	var request dto.GeneralOpenAIRequest
	require.NoError(t, common.Unmarshal([]byte(`{"model":"claude-test","max_tokens":1024,"messages":[{"role":"user","content":"answer"}],"tools":[{"type":"function","function":{"name":"answer","parameters":`+schema+`}}]}`), &request))
	converted, err := RequestOpenAI2ClaudeMessage(nil, request)
	require.NoError(t, err)
	encoded, err := common.Marshal(converted)
	require.NoError(t, err)
	require.Equal(t, schema, gjson.GetBytes(encoded, "tools.0.input_schema").Raw)
	// Normalization adds missing defaults without disturbing existing properties.
	raw := []byte(`{"properties":{"z":{"type":"integer","maximum":9007199254740993},"a":{"type":"string"}}}`)
	require.NoError(t, common.Unmarshal(append(append([]byte(`{"parameters":`), raw...), '}'), &request.Tools[0].Function))
	converted, err = RequestOpenAI2ClaudeMessage(nil, request)
	require.NoError(t, err)
	encoded, err = common.Marshal(converted)
	require.NoError(t, err)
	require.Equal(t, gjson.GetBytes(raw, "properties").Raw, gjson.GetBytes(encoded, "tools.0.input_schema.properties").Raw)
	require.Equal(t, "object", gjson.GetBytes(encoded, "tools.0.input_schema.type").String())
}

func TestClaudeConversionFlattensTopLevelSchemaUnions(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "no union keeps original bytes",
			in:   `{"type":"object","properties":{"z":{"type":"string"},"a":{"type":"integer","anyOf":[{"minimum":1}]}},"required":["z"]}`,
			want: `{"type":"object","properties":{"z":{"type":"string"},"a":{"type":"integer","anyOf":[{"minimum":1}]}},"required":["z"]}`,
		},
		{
			name: "oneOf required intersection",
			in:   `{"description":"Update","oneOf":[{"properties":{"id":{"type":"string"},"name":{"type":"string"}},"required":["id","name"]},{"properties":{"id":{"type":"string"},"enabled":{"type":"boolean"}},"required":["id","enabled"]}],"additionalProperties":false}`,
			want: `{"description":"Update","additionalProperties":false,"type":"object","properties":{"id":{"type":"string"},"name":{"type":"string"},"enabled":{"type":"boolean"}},"required":["id"]}`,
		},
		{
			name: "different duplicate properties become nested anyOf",
			in:   `{"anyOf":[{"properties":{"when":{"type":"string"}}},{"properties":{"when":{"type":"integer"}}},{"properties":{"when":{ "type" : "string" }}}]}`,
			want: `{"type":"object","properties":{"when":{"anyOf":[{"type":"string"},{"type":"integer"}]}}}`,
		},
		{
			name: "allOf required union",
			in:   `{"type":"object","required":["mode"],"properties":{"mode":{"type":"string"}},"allOf":[{"properties":{"a":{"type":"string"}},"required":["a"]},{"properties":{"b":{"type":"string"}},"required":["b","a"]}]}`,
			want: `{"type":"object","required":["mode","a","b"],"properties":{"mode":{"type":"string"},"a":{"type":"string"},"b":{"type":"string"}}}`,
		},
		{
			name: "empty intersection drops required",
			in:   `{"oneOf":[{"properties":{"id":{"type":"string"}},"required":["id"]},{"required":["id"]},{"type":"object"}]}`,
			want: `{"type":"object","properties":{"id":{"type":"string"}}}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := functionParametersToClaudeInputSchema(json.RawMessage(tt.in))
			require.Equal(t, tt.want, string(got.(json.RawMessage)))
		})
	}
}

func TestClaudeMapSchemaUnionFlatteningDoesNotMutateSource(t *testing.T) {
	parameters := map[string]any{
		"oneOf": []any{
			map[string]any{"properties": map[string]any{"id": map[string]any{"type": "string"}}, "required": []any{"id"}},
			map[string]any{"properties": map[string]any{"name": map[string]any{"type": "string"}}, "required": []any{"name"}},
		},
	}
	schema := functionParametersToClaudeInputSchema(parameters).(map[string]any)
	require.Contains(t, parameters, "oneOf")
	require.NotContains(t, schema, "oneOf")
	require.Equal(t, "object", schema["type"])
	require.NotContains(t, schema, "required")
}
