package helper

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
)

const (
	InitialScannerBufferSize    = 64 << 10
	DefaultMaxScannerBufferSize = 64 << 20
	DefaultPingInterval         = 5 * time.Second
	MaxPingInterval             = 5 * time.Second
	DefaultStreamingTimeout     = 300 * time.Second
	firstEffectiveOutputTimeout = 600 * time.Second
)

func getScannerBufferSize() int {
	if constant.StreamScannerMaxBufferMB > 0 {
		return constant.StreamScannerMaxBufferMB << 20
	}
	return DefaultMaxScannerBufferSize
}

func NewStreamScanner(reader io.Reader) *bufio.Scanner {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, InitialScannerBufferSize), getScannerBufferSize())
	return scanner
}

func NormalizeStreamPingInterval(interval time.Duration) time.Duration {
	if interval <= 0 {
		return DefaultPingInterval
	}
	if interval > MaxPingInterval {
		return MaxPingInterval
	}
	return interval
}

func GetStreamPingConfig(info *relaycommon.RelayInfo) (bool, time.Duration) {
	if info != nil && info.DisablePing {
		return false, 0
	}
	generalSettings := operation_setting.GetGeneralSetting()
	if generalSettings == nil || !generalSettings.PingIntervalEnabled {
		return false, 0
	}
	return true, NormalizeStreamPingInterval(time.Duration(generalSettings.PingIntervalSeconds) * time.Second)
}

// StreamScannerOptions adds protocol-aware effective-output progress tracking.
// The existing line idle timeout remains active independently.
type StreamScannerOptions struct {
	FirstOutput     func(string) bool
	EffectiveOutput func(string) bool
	// A Chat finish_reason can precede usage and [DONE] by an arbitrary
	// interval. Stop routing warnings while waiting for that metadata.
	Completed func() bool
}

type scannedStreamLine struct {
	text string
	err  error
}

// StreamScannerHandler owns all downstream writes on the caller goroutine.
// Its only worker reads the upstream; closing the body and joining that worker
// before returning prevents access to a Gin context after it is recycled.
func StreamScannerHandler(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo, dataHandler func(data string) bool) {
	StreamScannerWithFirstOutput(c, resp, info, nil, dataHandler)
}

func StreamScannerWithFirstOutput(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo, firstOutput func(string) bool, dataHandler func(data string) bool) {
	StreamScannerWithOptions(c, resp, info, StreamScannerOptions{FirstOutput: firstOutput}, dataHandler)
}

// The override is local to the injected Go request context. It cannot leak
// into concurrent requests, and is never read from headers or request bodies.
type streamStallTestKey struct{}

func WithStreamStallTimeoutForTesting(ctx context.Context, timeout time.Duration) context.Context {
	return context.WithValue(ctx, streamStallTestKey{}, timeout)
}

func StreamScannerWithOptions(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo, options StreamScannerOptions, dataHandler func(data string) bool) {
	if resp == nil || resp.Body == nil || dataHandler == nil {
		return
	}
	StopStreamKeepAlive(c)
	status := relaycommon.NewStreamStatus()
	if info != nil {
		info.StreamStatus = status
	}
	if info == nil || !info.SuppressStreamResponseHeaders {
		SetEventStreamHeaders(c)
	}

	streamingTimeout := time.Duration(constant.StreamingTimeout) * time.Second
	if streamingTimeout <= 0 {
		streamingTimeout = DefaultStreamingTimeout
	}
	idle := time.NewTimer(streamingTimeout)
	defer idle.Stop()

	var stallTimer *time.Timer
	var stall <-chan time.Time
	var stallTimeout time.Duration
	if options.EffectiveOutput != nil {
		stallTimeout = time.Duration(operation_setting.GetRouteRoutingSetting().StreamStallTimeoutSeconds) * time.Second
		// The first useful delta can follow a long silent reasoning phase.
		// After it arrives, every delta resets this same timer to stallTimeout.
		firstTimeout := firstEffectiveOutputTimeout
		if override, ok := c.Request.Context().Value(streamStallTestKey{}).(time.Duration); ok {
			firstTimeout, stallTimeout = override, override
		}
		if stallTimeout > 0 {
			stallTimer = time.NewTimer(firstTimeout)
			stall = stallTimer.C
			defer stallTimer.Stop()
		}
	}

	var ping <-chan time.Time
	if enabled, interval := GetStreamPingConfig(info); enabled {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		ping = ticker.C
	}

	ctx, cancel := context.WithCancel(context.Background())
	lines := make(chan scannedStreamLine, 10)
	advance := make(chan struct{})
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		defer close(lines)
		send := func(line scannedStreamLine) bool {
			select {
			case lines <- line:
				return true
			case <-ctx.Done():
				return false
			}
		}
		defer func() {
			if recovered := recover(); recovered != nil {
				send(scannedStreamLine{err: fmt.Errorf("scanner panic: %v", recovered)})
			}
		}()
		scanner := NewStreamScanner(resp.Body)
		scanner.Split(bufio.ScanLines)
		for scanner.Scan() {
			if !send(scannedStreamLine{text: scanner.Text()}) {
				return
			}
			// Do not read a cancellation/error ahead of the event currently being
			// handled: its actual write and usage observation own that ordering.
			select {
			case <-advance:
			case <-ctx.Done():
				return
			}
		}
		// Cleanup closes the upstream body to unblock Read. Its resulting read
		// error is not a new upstream failure.
		if err := scanner.Err(); err != nil && ctx.Err() == nil && err != io.EOF {
			send(scannedStreamLine{err: err})
		}
	}()
	defer func() {
		cancel()
		_ = resp.Body.Close()
		<-readerDone
	}()
	defer func() {
		if recovered := recover(); recovered != nil {
			status.SetEndReason(relaycommon.StreamEndReasonPanic, fmt.Errorf("handler panic: %v", recovered))
			status.RecordError(fmt.Sprintf("handler panic: %v", recovered))
			logger.LogError(c, status.Summary())
		}
	}()

	var watch streamWatch
	if info != nil && !info.IsChannelTest {
		watch = watchStream(info, stallTimeout)
		defer watch.stop()
	}

	// Cancellation can race a timer tick or EOF when the peer disconnects.
	endUnlessCanceled := func(reason relaycommon.StreamEndReason) {
		if err := c.Request.Context().Err(); err != nil {
			status.SetEndReason(relaycommon.StreamEndReasonClientGone, err)
		} else {
			status.SetEndReason(reason, nil)
		}
	}
	acknowledge := false
	for {
		if acknowledge {
			advance <- struct{}{}
			acknowledge = false
		}
		select {
		case <-c.Request.Context().Done():
			status.SetEndReason(relaycommon.StreamEndReasonClientGone, c.Request.Context().Err())
			return
		case <-idle.C:
			endUnlessCanceled(relaycommon.StreamEndReasonTimeout)
			return
		case <-stall:
			endUnlessCanceled(relaycommon.StreamEndReasonTimeout)
			return
		case <-watch.alarm:
			watch.check()
		case <-ping:
			started := time.Now()
			err := StreamPing(c, info.RelayFormat)
			watch.excludeHandling(started)
			if err != nil {
				status.SetEndReason(relaycommon.StreamEndReasonPingFail, err)
				return
			}
		case line, ok := <-lines:
			if !ok {
				endUnlessCanceled(relaycommon.StreamEndReasonEOF)
				return
			}
			if line.err != nil {
				if c.Request.Context().Err() != nil || errors.Is(line.err, context.Canceled) {
					status.SetEndReason(relaycommon.StreamEndReasonClientGone, context.Canceled)
				} else {
					status.SetEndReason(relaycommon.StreamEndReasonScannerErr, line.err)
				}
				return
			}
			acknowledge = true
			if !idle.Stop() {
				select {
				case <-idle.C:
				default:
				}
			}
			idle.Reset(streamingTimeout)
			data := strings.TrimSpace(line.text)
			if strings.HasPrefix(data, "data:") {
				data = strings.TrimSpace(strings.TrimPrefix(data, "data:"))
			} else if data != "[DONE]" {
				continue
			}
			if data == "" {
				continue
			}
			if data == "[DONE]" {
				status.SetEndReason(relaycommon.StreamEndReasonDone, nil)
				return
			}
			if info != nil {
				if !info.HasSendResponse() && (options.FirstOutput == nil || options.FirstOutput(data)) {
					info.SetFirstResponseTime()
				}
				info.ReceivedResponseCount++
			}
			if stallTimer != nil && options.EffectiveOutput(data) {
				stallTimer.Reset(stallTimeout)
				if watch.timer != nil {
					watch.progress()
				}
			}
			started := time.Now()
			more := dataHandler(data)
			watch.excludeHandling(started)
			if watch.timer != nil && options.Completed != nil && options.Completed() {
				watch.stop()
			}
			if !more {
				if status.HasDeliveredCompletion() {
					status.SetEndReason(relaycommon.StreamEndReasonDone, nil)
				} else {
					status.SetEndReason(relaycommon.StreamEndReasonHandlerStop, nil)
				}
				return
			}
		}
	}
}
