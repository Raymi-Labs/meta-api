package helper

import (
	"time"

	routeinsight "github.com/QuantumNous/new-api/pkg/route_insight"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
)

const streamWarningInterval = 30 * time.Second

// The scanner owns the timer and release handle. No background callback can
// outlive a retry or operate on a recycled Gin context.
type streamWatch struct {
	channelID    int
	model, group string
	timer        *time.Timer
	alarm        <-chan time.Time
	deadline     time.Time
	release      func()
}

func watchStream(info *relaycommon.RelayInfo, timeout time.Duration) streamWatch {
	if timeout <= streamWarningInterval || info.StreamRouteModel == "" || info.ChannelMeta == nil || info.ChannelId <= 0 {
		return streamWatch{}
	}
	deadline := time.Now().Add(streamWarningInterval)
	timer := time.NewTimer(streamWarningInterval)
	return streamWatch{channelID: info.ChannelId, model: info.StreamRouteModel, group: info.StreamRouteGroup,
		timer: timer, alarm: timer.C, deadline: deadline}
}

func (w *streamWatch) check() {
	if left := time.Until(w.deadline); left > 0 {
		w.timer.Reset(left)
		return
	}
	w.release = routeinsight.MarkStreamStalled(w.channelID, w.model, w.group)
	w.alarm = nil
}

func (w *streamWatch) progress() {
	if w.release != nil {
		w.release()
		w.release = nil
		w.timer.Reset(streamWarningInterval)
		w.alarm = w.timer.C
	}
	w.deadline = time.Now().Add(streamWarningInterval)
}

// Ignore time spent processing an event or writing to a slow client. Neither
// activity represents waiting for the upstream. The hard timeout is unchanged.
func (w *streamWatch) excludeHandling(start time.Time) {
	if w.alarm != nil {
		w.deadline = w.deadline.Add(time.Since(start))
	}
}

func (w *streamWatch) stop() {
	if w.timer != nil {
		w.timer.Stop()
	}
	if w.release != nil {
		w.release()
	}
	*w = streamWatch{}
}
