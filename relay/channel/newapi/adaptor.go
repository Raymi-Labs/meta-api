// New API gateways can serve both client protocols at the same base URL.
package newapi

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/relay/channel"
	"github.com/QuantumNous/new-api/relay/channel/claude"
	"github.com/QuantumNous/new-api/relay/channel/openai"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

type Adaptor struct {
	// Reuse native Messages conversion and the unsupported endpoint defaults.
	claude.Adaptor
}

func (a *Adaptor) GetRequestURL(info *relaycommon.RelayInfo) (string, error) {
	base := strings.TrimSuffix(strings.TrimRight(info.ChannelBaseUrl, "/"), "/v1")
	if base == "" {
		return "", errors.New("New API channel requires a base URL")
	}
	switch {
	case info.RelayFormat == types.RelayFormatClaude && info.RelayMode == relayconstant.RelayModeClaudeCountTokens:
		return a.Adaptor.GetRequestURL(info)
	case info.RelayFormat == types.RelayFormatClaude:
		path := "/v1/messages"
		if info.IsClaudeBetaQuery || info.ChannelOtherSettings.ClaudeBetaQuery {
			path += "?beta=true"
		}
		return base + path, nil
	case info.RelayFormat == types.RelayFormatOpenAI && info.RelayMode == relayconstant.RelayModeChatCompletions:
		return base + "/v1/chat/completions", nil
	default:
		return "", errors.New("New API channel supports only Chat Completions and Messages")
	}
}

func (a *Adaptor) SetupRequestHeader(c *gin.Context, headers *http.Header, info *relaycommon.RelayInfo) error {
	if info.RelayFormat == types.RelayFormatClaude {
		if err := a.Adaptor.SetupRequestHeader(c, headers, info); err != nil {
			return err
		}
	} else {
		channel.SetupApiRequestHeader(info, c, headers)
	}
	headers.Set("Authorization", "Bearer "+info.ApiKey)
	return nil
}

func (a *Adaptor) ConvertOpenAIRequest(_ *gin.Context, _ *relaycommon.RelayInfo, request *dto.GeneralOpenAIRequest) (any, error) {
	if request == nil {
		return nil, errors.New("request is nil")
	}
	return request, nil
}

func (a *Adaptor) ConvertRerankRequest(*gin.Context, int, dto.RerankRequest) (any, error) {
	return nil, errors.New("rerank is not supported")
}

func (a *Adaptor) DoRequest(c *gin.Context, info *relaycommon.RelayInfo, body io.Reader) (any, error) {
	return channel.DoApiRequest(a, c, info, body)
}

func (a *Adaptor) DoResponse(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) (any, *types.NewAPIError) {
	if info.RelayFormat == types.RelayFormatClaude {
		return a.Adaptor.DoResponse(c, resp, info)
	}
	return (&openai.Adaptor{}).DoResponse(c, resp, info)
}

func (a *Adaptor) GetChannelName() string { return "New API" }
func (a *Adaptor) GetModelList() []string { return []string{} }
