package controller

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/require"
)

func TestCleanupCatalogEvidence(t *testing.T) {
	for _, tc := range []struct {
		label, body string
		kind        int
		valid       bool
	}{
		{"missing page", `{"data":[{"id":"keep"}],"total":2}`, 1, false},
		{"partial camel case", `{"data":[{"id":"keep"}],"hasMore":true}`, 1, false},
		{"error envelope", `{"data":[{"id":"keep"}],"error":{"message":"private"}}`, 1, false},
		{"empty", `{"data":[]}`, 1, false},
		{"compatible Gemini truncated", `{"data":[{"id":"keep"}],"has_more":true}`, constant.ChannelTypeGemini, false},
		{"native Gemini empty", `{"models":[{"name":"models/keep"},{"name":""}]}`, constant.ChannelTypeGemini, false},
		{"complete", `{"data":[{"id":"keep"}]}`, 1, true},
		{"complete Gemini", `{"models":[{"name":"models/keep"}]}`, constant.ChannelTypeGemini, true},
	} {
		t.Run(tc.label, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.kind == constant.ChannelTypeGemini && strings.Contains(tc.body, `"models"`) && r.URL.Path == "/v1/models" {
					http.NotFound(w, r)
					return
				}
				fmt.Fprint(w, tc.body)
			}))
			defer srv.Close()
			ch := &model.Channel{Type: tc.kind, Status: 1, Id: 1, Name: "fixture", BaseURL: &srv.URL, Models: "keep,gone", Key: "fixture"}
			r := cleanupCandidates(context.Background(), ch, true)
			if tc.valid {
				require.Empty(t, r.Status)
				require.Len(t, r.Candidates, 1)
				require.Equal(t, "gone", r.Candidates[0].Model)
			} else {
				require.Empty(t, r.Candidates)
				require.NotEmpty(t, r.Status)
			}
		})
	}
	ch := &model.Channel{Type: 1, Status: 1, Models: "virtual,test,regex:pattern,deepseek-web-search,codex-auto-review,wildcard-*,ok", ModelMapping: common.GetPointer(`{"virtual":"target"}`), TestModel: common.GetPointer("test")}
	manual := cleanupCandidates(context.Background(), ch, false)
	require.Len(t, manual.Candidates, 1)
	require.Equal(t, 6, manual.Protected)
	ch.ChannelInfo.IsMultiKey = true
	require.Equal(t, "unsupported", cleanupCandidates(context.Background(), ch, true).Status)
	ch.ModelMapping = common.GetPointer(`{broken`)
	require.Equal(t, "invalid", cleanupCandidates(context.Background(), ch, false).Status)
}
