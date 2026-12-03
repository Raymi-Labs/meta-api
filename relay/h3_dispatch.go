package relay

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel"
	"github.com/QuantumNous/new-api/relay/channel/task/hailuo"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// Freeze the exact priced bytes, selected endpoint and resolved headers. A
// channel edit between acceptance and dispatch must not redirect a saved key.
type h3Dispatch struct {
	URL, Host, Proxy string
	Header           http.Header
	HeaderTimeout    int
	Body             []byte
}

func prepareH3Dispatch(c *gin.Context, info *relaycommon.RelayInfo, a channel.TaskAdaptor, body []byte) ([]byte, error) {
	if !common.HasPersistentCryptoSecret() {
		return nil, errors.New("asynchronous video storage requires a persistent server encryption secret")
	}
	u, err := a.BuildRequestURL(info)
	if err != nil {
		return nil, err
	}
	r, err := http.NewRequest(http.MethodPost, u, nil)
	if err != nil {
		return nil, errors.New("invalid video destination")
	}
	if err = a.BuildRequestHeader(c, r, info); err != nil {
		return nil, err
	}
	if err = channel.ApplyHeaderOverride(info, c, r); err != nil {
		return nil, err
	}
	wire, err := common.Marshal(h3Dispatch{URL: u, Host: r.Host, Proxy: info.ChannelSetting.Proxy, Header: r.Header, HeaderTimeout: info.ChannelSetting.NonStreamResponseHeaderTimeoutSec, Body: body})
	if err != nil {
		return nil, err
	}
	cipher, nonce, err := common.EncryptSensitiveData(wire, "h3-dispatch-"+info.PublicTaskID)
	if err != nil {
		return nil, err
	}
	return append(nonce, cipher...), nil
}

func (d *h3Dispatch) submit(ctx context.Context) (string, []byte, bool, error) {
	c, err := service.GetHttpClientWithProxy(d.Proxy)
	if err != nil {
		return "", nil, true, errors.New("video transport configuration failed")
	}
	if d.HeaderTimeout == 0 {
		d.HeaderTimeout = 600
	}
	if d.HeaderTimeout > 0 && d.HeaderTimeout <= 600 {
		c, err = service.WithResponseHeaderTimeout(c, time.Duration(d.HeaderTimeout)*time.Second)
		if err != nil {
			return "", nil, true, errors.New("video timeout configuration failed")
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.URL, bytes.NewReader(d.Body))
	if err != nil {
		return "", nil, true, errors.New("invalid video destination")
	}
	req.Host = d.Host
	req.Header = d.Header
	req.GetBody = nil
	client := *c
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return "", nil, false, errors.New("video submission acknowledgement unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		definite := false
		switch resp.StatusCode {
		case 400, 401, 403, 404, 413, 415, 422:
			definite = true
		}
		return "", nil, definite, fmt.Errorf("video provider returned HTTP %d", resp.StatusCode)
	}
	const maxReply = 1 << 20
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxReply+1))
	if err != nil || len(b) > maxReply {
		return "", nil, false, errors.New("incomplete video acknowledgement")
	}
	id, data, parseErr := hailuo.ParseSubmitResponse(b, true)
	if parseErr != nil {
		return "", nil, false, errors.New("video provider acceptance unconfirmed")
	}
	return id, data, false, nil
}

func DispatchH3Task(t *model.Task) error {
	payload, err := model.ReadVideoSubmissionPayload(t.TaskID)
	if err != nil {
		return err
	}
	if len(payload) < 12 {
		return errors.New("missing encrypted video submission")
	}
	wire, err := common.DecryptSensitiveData(payload[12:], payload[:12], "h3-dispatch-"+t.TaskID)
	if err != nil {
		return errors.New("video submission decryption failed")
	}
	var d h3Dispatch
	if err = common.Unmarshal(wire, &d); err != nil {
		return errors.New("invalid persisted video submission")
	}
	if err = model.TransitionVideoSubmission(t.TaskID, model.VideoReady, model.VideoSending); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()
	upstream, data, definite, sendErr := d.submit(ctx)
	next := model.VideoDelivered
	switch {
	case sendErr == nil:
		t.PrivateData.UpstreamTaskID = upstream
		t.Data = data
		t.Status = model.TaskStatusSubmitted
	case definite:
		next = model.VideoRefundPending
		t.Status = model.TaskStatusFailure
		t.Progress = "100%"
		t.FinishTime = time.Now().Unix()
		t.FailReason = "Video submission rejected"
		if t.EnterpriseId > 0 {
			t.EnterpriseBillingPending = true
			t.EnterpriseFinalQuota = 0
		}
	default:
		t.Status = model.TaskStatusVideoReview
		next = model.VideoUncertain
	}
	if err = model.FinishVideoSubmission(t, next); err != nil {
		return err
	}
	if definite {
		if err := service.CompleteRejectedVideoRefund(t); err != nil {
			return err
		}
	}
	return sendErr
}
