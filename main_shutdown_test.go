package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
)

func TestResolveShutdownTimeout(t *testing.T) {
	var warnings bytes.Buffer
	previous := common.ErrorLogWriter
	common.ErrorLogWriter = &warnings
	defer func() { common.ErrorLogWriter = previous }()
	for _, tc := range []struct {
		raw     string
		seconds int
		warn    bool
	}{
		{"", 30, false}, {" \t", 30, false}, {"1", 1, false}, {" 300 ", 300, false}, {"3600", 3600, false},
		{"oops", 30, true}, {"1.5", 30, true}, {"0", 30, true}, {"-8", 30, true}, {"3601", 3600, true}, {"99999999999999999999999", 3600, true}, {"99999999999999999999999ms", 30, true},
	} {
		warnings.Reset()
		if got := resolveShutdownTimeout(tc.raw); got != time.Duration(tc.seconds)*time.Second || (warnings.Len() > 0) != tc.warn {
			t.Errorf("raw=%q: %s; warning=%q", tc.raw, got, warnings.String())
		}
	}
}

func TestShutdownDrainsSSEBeforeReleaseAndFinalWrites(t *testing.T) {
	finish := make(chan struct{})
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_ = (common.CustomEvent{Data: "data: first"}).Render(w)
		w.(http.Flusher).Flush()
		select {
		case <-finish:
			_ = (common.CustomEvent{Data: "data: [DONE]"}).Render(w)
		case <-r.Context().Done():
		}
	}))
	draining := make(chan struct{})
	server.Config.RegisterOnShutdown(func() { close(draining) })
	server.Start()
	defer server.Close()
	client := server.Client()
	client.Timeout = 4 * time.Second
	resp, err := client.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	flushed := make(chan struct{})
	var steps []string
	add := func(name string) func() { return func() { steps = append(steps, name) } }
	withDeadline := func(name string, max time.Duration) func(context.Context) error {
		return func(ctx context.Context) error {
			d, ok := ctx.Deadline()
			if !ok || time.Until(d) <= 0 || time.Until(d) > max {
				t.Errorf("%s deadline %v", name, d)
			}
			add(name)()
			return nil
		}
	}
	go func() {
		defer close(flushed)
		shutdownApplication(3*time.Second, shutdownSteps{
			shutdownHTTP: func(ctx context.Context) error {
				if err := server.Config.Shutdown(ctx); err != nil {
					t.Error(err)
				}
				add("shutdown")()
				return nil
			},
			cancelLease:  add("cancel"),
			releaseLease: func(ctx context.Context) { _ = withDeadline("release", 3*time.Second)(ctx) },
			flushBatch:   add("batch"),
			flushQuota:   add("quota"),
			flushHealth:  withDeadline("group", 5*time.Second),
			flushRoute:   withDeadline("route", 5*time.Second),
			closeDB:      func() error { add("close")(); return nil },
		})
	}()
	<-draining
	select {
	case <-flushed:
		t.Error("cleanup completed while SSE was open")
	default:
	}
	close(finish)
	body, err := io.ReadAll(resp.Body)
	if err != nil || string(body) != "data: first\n\ndata: [DONE]\n\n" {
		t.Errorf("SSE %q: %v", body, err)
	}
	<-flushed
	if !reflect.DeepEqual(steps, []string{"shutdown", "cancel", "release", "batch", "quota", "group", "route", "close"}) {
		t.Fatalf("shutdown order: %v", steps)
	}
}
