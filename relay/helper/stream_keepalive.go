package helper

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

type streamKeepAliveWriter struct {
	gin.ResponseWriter
	mu          sync.Mutex
	cancel      context.CancelFunc
	done        chan struct{}
	pingContext *gin.Context
	format      types.RelayFormat
	evidence    *keepAliveEvidence
}

// Only this wrapper's successful pings count as proof. The same evidence is
// handed to a replacement wrapper after its predecessor has been joined.
type keepAliveEvidence struct {
	unsafe bool
	ping   bool
	size   int
}

const requestKeepAliveWriterKey = "request_keepalive_writer"

// DefaultInitialStreamPingDelay is the grace before the first request-level
// heartbeat commits HTTP 200. Production streaming 400s mostly return within
// 1-3s, so a 3s grace keeps them as native HTTP 400 instead of 200 SSE errors,
// while staying below the ~4s idle cutoff observed for some callers. The steady
// interval (MaxPingInterval) is unaffected.
// Note: .agents/notes/implemented/bug-fix/2026-12-09-claude-error-status-and-keepalive-grace.md
const DefaultInitialStreamPingDelay = 3 * time.Second

// initialStreamPingDelay is a variable only so tests can shorten real waits.
var initialStreamPingDelay = DefaultInitialStreamPingDelay

// initialStreamPingWait never returns a non-positive wait: a zero timer would
// commit HTTP 200 immediately and defeat the grace for prompt failures.
func initialStreamPingWait(period time.Duration) time.Duration {
	if period <= 0 {
		period = NormalizeStreamPingInterval(period)
	}
	delay := initialStreamPingDelay
	if delay <= 0 {
		delay = DefaultInitialStreamPingDelay
	}
	return min(period, delay)
}

func requestKeepAliveWriter(c *gin.Context) *streamKeepAliveWriter {
	value, _ := c.Get(requestKeepAliveWriterKey)
	writer, _ := value.(*streamKeepAliveWriter)
	return writer
}

func (w *streamKeepAliveWriter) ping() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ResponseWriter.Size() != w.evidence.size || w.ResponseWriter.Status() != http.StatusOK || (w.format != types.RelayFormatClaude && w.format != types.RelayFormatOpenAI) {
		w.evidence.unsafe = true
	}
	var err error
	if w.format == types.RelayFormatClaude {
		err = ClaudePingData(w.pingContext)
	} else {
		err = PingData(w.pingContext)
	}
	if err != nil {
		w.evidence.unsafe = true
	} else {
		w.evidence.ping = true
	}
	w.evidence.size = w.ResponseWriter.Size()
	return err
}

func (w *streamKeepAliveWriter) stop()                       { w.cancel(); <-w.done }
func (w *streamKeepAliveWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Header returns a mutable map. Join the pinger before handing it to the caller,
// since its first Write may still be committing those same headers. Pings use
// the original writer directly and therefore never wait on themselves.
func (w *streamKeepAliveWriter) Header() http.Header { w.stop(); return w.ResponseWriter.Header() }
func (w *streamKeepAliveWriter) Write(data []byte) (int, error) {
	w.stop()
	w.evidence.unsafe = true
	return w.ResponseWriter.Write(data)
}
func (w *streamKeepAliveWriter) WriteString(data string) (int, error) {
	w.stop()
	w.evidence.unsafe = true
	return w.ResponseWriter.WriteString(data)
}
func (w *streamKeepAliveWriter) WriteHeader(code int) {
	w.stop()
	w.evidence.unsafe = true
	w.ResponseWriter.WriteHeader(code)
}
func (w *streamKeepAliveWriter) WriteHeaderNow() {
	w.stop()
	w.evidence.unsafe = true
	w.ResponseWriter.WriteHeaderNow()
}
func (w *streamKeepAliveWriter) Flush() { _ = w.FlushError() }
func (w *streamKeepAliveWriter) FlushError() error {
	w.stop()
	w.evidence.unsafe = true
	return flushStreamWriter(w.ResponseWriter)
}
func (w *streamKeepAliveWriter) Status() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.ResponseWriter.Status()
}
func (w *streamKeepAliveWriter) Size() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.ResponseWriter.Size()
}
func (w *streamKeepAliveWriter) Written() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.ResponseWriter.Written()
}

// StopStreamKeepAlive joins request-level heartbeats before any protocol writer
// changes headers or starts its own stream. It is safe to call more than once.
func StopStreamKeepAlive(c *gin.Context) {
	if c == nil {
		return
	}
	if writer, ok := c.Writer.(*streamKeepAliveWriter); ok {
		writer.stop()
	} else if writer := requestKeepAliveWriter(c); writer != nil {
		writer.stop()
	}
}

// CanAdjustClaudeRequestBeforeOutput joins the pinger and proves that a response
// is uncommitted or contains only successfully written/flushed Claude pings.
// This is deliberately not a general retry predicate. Callers must still prove
// a specific upstream refusal and an eligible, bounded request adjustment.
func CanAdjustClaudeRequestBeforeOutput(c *gin.Context) bool {
	return canReplayBeforeOutput(c, types.RelayFormatClaude)
}

// CanRetryHeaderTimeoutBeforeOutput proves only delivery safety. The caller must
// additionally restrict the transport failure, request semantics and retry budget.
func CanRetryHeaderTimeoutBeforeOutput(c *gin.Context, format types.RelayFormat) bool {
	if format != types.RelayFormatOpenAI && format != types.RelayFormatClaude {
		return false
	}
	return canReplayBeforeOutput(c, format)
}

func canReplayBeforeOutput(c *gin.Context, format types.RelayFormat) bool {
	if c == nil || c.Request == nil || c.Request.Context().Err() != nil || c.Writer == nil {
		return false
	}
	w, ok := c.Writer.(*streamKeepAliveWriter)
	if !ok {
		if previous := requestKeepAliveWriter(c); previous != nil {
			previous.stop()
			// An unknown replacement cannot inherit positive proof, and must
			// not erase a failed zero-byte ping whose writer is uncommitted.
			previous.evidence.unsafe = true
			return false
		}
		return !c.Writer.Written()
	}
	w.stop()
	return w.format == format && c.Request.Context().Err() == nil && !w.evidence.unsafe &&
		(!w.ResponseWriter.Written() || w.format == format && w.evidence.ping) &&
		w.ResponseWriter.Status() == http.StatusOK &&
		w.ResponseWriter.Size() == w.evidence.size
}

// StartStreamKeepAlive covers preparation and retry gaps. Nested HTTP attempts
// borrow an active request heartbeat, so returning from one attempt cannot stop
// it. The first heartbeat waits min(period, initialStreamPingDelay), preserving
// ordinary JSON errors and HTTP status for requests that fail promptly.
func StartStreamKeepAlive(c *gin.Context, interval time.Duration, format types.RelayFormat) func() {
	if c == nil || c.Writer == nil || c.Request == nil || c.Request.Context().Err() != nil {
		return func() {}
	}
	var evidence *keepAliveEvidence
	if previous, ok := c.Writer.(*streamKeepAliveWriter); ok {
		select {
		case <-previous.done:
			evidence = previous.evidence
			if previous.format != format {
				evidence.unsafe = true
			}
			c.Writer = previous.ResponseWriter
		default:
			return func() {}
		}
	} else if previous := requestKeepAliveWriter(c); previous != nil {
		previous.stop()
		evidence = previous.evidence
		// Preserve negative evidence for the whole request, even if another
		// component replaced the writer. Unknown wrappers are never proof.
		evidence.unsafe = true
	}
	if evidence == nil {
		evidence = &keepAliveEvidence{unsafe: c.Writer.Written(), size: c.Writer.Size()}
	}
	SetEventStreamHeaders(c)
	ctx, cancel := context.WithTimeout(c.Request.Context(), 120*time.Minute)
	pingContext := c.Copy()
	pingContext.Writer = c.Writer
	w := &streamKeepAliveWriter{ResponseWriter: c.Writer, cancel: cancel, done: make(chan struct{}), pingContext: pingContext, format: format, evidence: evidence}
	c.Writer = w
	c.Set(requestKeepAliveWriterKey, w)
	period := NormalizeStreamPingInterval(interval)
	firstPing := initialStreamPingWait(period)
	go func() {
		defer close(w.done)
		defer cancel()
		defer func() {
			if recovered := recover(); recovered != nil {
				w.evidence.unsafe = true
				logger.LogError(pingContext, "request keepalive panic")
			}
		}()
		ticker := time.NewTimer(firstPing)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if ctx.Err() != nil {
					return
				}
				if err := w.ping(); err != nil {
					return
				}
				ticker.Reset(period)
			}
		}
	}()
	return w.stop
}

// StreamPing writes a ping event to the client, updating the keepalive evidence if available.
func StreamPing(c *gin.Context, format types.RelayFormat) error {
	if w, ok := c.Writer.(*streamKeepAliveWriter); ok {
		return w.ping()
	}
	if format == types.RelayFormatClaude {
		return ClaudePingData(c)
	}
	return PingData(c)
}
