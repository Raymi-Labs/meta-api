package controller

import (
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/relay"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

func relayClaudeCountTokens(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	params := &service.RetryParam{
		Ctx: c, TokenGroup: info.TokenGroup, ModelName: info.OriginModelName,
		AllowedChannels: middleware.GetAllowedTokenChannelIDs(c),
	}
	_, pinned := common.GetContextKey(c, constant.ContextKeyTokenSpecificChannelId)
	var last *types.NewAPIError
	for attempt := 0; ; attempt++ {
		ch, release, err, overloaded := selectChannelWithConcurrency(c, info, params)
		if err != nil {
			if last != nil && !overloaded && err.GetErrorCode() != types.ErrorCodeModelRetired {
				return last
			}
			return err
		}
		last = func() *types.NewAPIError {
			if release != nil {
				defer release()
			}
			addUsedChannel(c, ch.Id)
			return relay.ClaudeCountTokensHelper(c, info)
		}()
		if last == nil {
			return nil
		}
		service.AppendRequestFailureAttempt(c, *types.NewChannelError(ch.Id, ch.Type, ch.Name, ch.ChannelInfo.IsMultiKey, "", ch.GetAutoBan()), last)
		// An unsupported counting endpoint says nothing about generation health.
		// Do not retry invalid input, billing errors or unknown upstream failures.
		switch last.UpstreamStatusCode {
		case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotImplemented:
			if pinned || attempt >= common.RetryTimes || c.Writer.Written() || c.Request.Context().Err() != nil {
				return last
			}
			params.ExcludeChannels = appendUniqueInt(params.ExcludeChannels, ch.Id)
		default:
			return last
		}
	}
}
