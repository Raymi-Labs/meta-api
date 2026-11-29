package controller

import (
	"reflect"
	"strconv"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay"
	"github.com/QuantumNous/new-api/relay/channel"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/gin-gonic/gin"
)

const mediaProfileVersion = 1

// A profile is published only when every route the gateway may pick declares the same one.
func visibleMediaProfiles(groups, names []string) (map[string]*dto.MediaProfile, error) {
	routes, err := model.EnabledModelChannels(groups, names)
	if err != nil {
		return nil, err
	}
	profiles := make(map[string]*dto.MediaProfile)
	for _, name := range names {
		if profile := sharedMediaProfile(name, routes[name]); profile != nil {
			profiles[name] = profile
		}
	}
	return profiles, nil
}

func sharedMediaProfile(name string, channels []*model.Channel) *dto.MediaProfile {
	var shared *dto.MediaProfile
	for _, ch := range channels {
		profile := channelMediaProfile(ch, name)
		if profile == nil || (shared != nil && !reflect.DeepEqual(shared, profile)) {
			return nil
		}
		shared = profile
	}
	return shared
}

func channelMediaProfile(ch *model.Channel, name string) *dto.MediaProfile {
	provider, ok := relay.GetTaskAdaptor(constant.TaskPlatform(strconv.Itoa(ch.Type))).(channel.MediaProfileProvider)
	if !ok {
		return nil
	}
	// Resolve the upstream name with the relay's own mapping rules.
	ctx := &gin.Context{}
	ctx.Set("model_mapping", ch.GetModelMapping())
	info := &relaycommon.RelayInfo{OriginModelName: name, ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: name}}
	if helper.ModelMappedHelper(ctx, info, nil) != nil {
		return nil
	}
	profile := provider.MediaProfile(info.UpstreamModelName)
	if profile.Validate() != nil {
		return nil
	}
	return profile
}
