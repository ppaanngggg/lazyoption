package server

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"lazyoption/internal/app"
	"lazyoption/internal/engine"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

func TestHandleEvents_SSEStream(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	cfgMgr, err := settings.NewManager(st)
	if err != nil {
		t.Fatalf("settings.NewManager: %v", err)
	}

	srv, err := New(st, cfgMgr)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	svc := srv.Service()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/events", nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("GET /api/events: %v", err)
	}
	defer resp.Body.Close()

	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("Content-Type = %q, want text/event-stream", ct)
	}

	reader := bufio.NewReader(resp.Body)
	// Read initial ": connected" comment line.
	line, err := reader.ReadString('\n')
	if err != nil || !strings.HasPrefix(line, ": connected") {
		t.Fatalf("initial SSE line = %q (err=%v), want ': connected'", line, err)
	}

	// Trigger an out-of-band mutation directly on app.Service (as MCP does).
	icSpec, _ := engine.BuildPreset("iron_condor", engine.PresetOptions{Symbols: []string{"SPY"}, MinDTE: 0, MaxDTE: 0})
	created, err := svc.CreateStrategy(store.StrategyRecord{
		Name:    "MCP Created IC",
		Enabled: true,
		Spec:    icSpec,
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	var gotEventName, gotData string
	for {
		l, rErr := reader.ReadString('\n')
		if rErr != nil {
			t.Fatalf("reading SSE stream: %v", rErr)
		}
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "event:") {
			gotEventName = strings.TrimSpace(strings.TrimPrefix(l, "event:"))
		} else if strings.HasPrefix(l, "data:") {
			gotData = strings.TrimSpace(strings.TrimPrefix(l, "data:"))
			break
		}
	}

	if gotEventName != "change" {
		t.Fatalf("SSE event name = %q, want 'change'", gotEventName)
	}
	var evt app.Event
	if err := json.Unmarshal([]byte(gotData), &evt); err != nil {
		t.Fatalf("unmarshal SSE payload %q: %v", gotData, err)
	}
	if evt.Topic != app.TopicStrategies || evt.Action != "created" || evt.ResourceID != created.ID {
		t.Fatalf("unexpected SSE event payload: %+v", evt)
	}
}

func TestServer_GracefulShutdownClosesSSEAndMCPStreams(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	cfgMgr, err := settings.NewManager(st)
	if err != nil {
		t.Fatalf("settings.NewManager: %v", err)
	}

	srv, err := New(st, cfgMgr)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	// Mount a mock MCP handler that keeps GET /mcp open until r.Context() is cancelled.
	mcpConnected := make(chan struct{})
	srv.MountMCP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			close(mcpConnected)
			<-r.Context().Done()
			return
		}
		w.WriteHeader(http.StatusOK)
	}))

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	httpServer := &http.Server{Handler: srv.Handler()}
	httpServer.RegisterOnShutdown(srv.CloseStreams)

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- httpServer.Serve(ln)
	}()

	baseURL := "http://" + ln.Addr().String()
	client := &http.Client{}

	// Open active SSE connection on /api/events.
	sseResp, err := client.Get(baseURL + "/api/events")
	if err != nil {
		t.Fatalf("GET /api/events: %v", err)
	}
	defer sseResp.Body.Close()

	reader := bufio.NewReader(sseResp.Body)
	if line, err := reader.ReadString('\n'); err != nil || !strings.HasPrefix(line, ": connected") {
		t.Fatalf("initial SSE line = %q (err=%v), want ': connected'", line, err)
	}

	// Open active streaming GET connection on /mcp.
	mcpResp, err := client.Get(baseURL + "/mcp")
	if err != nil {
		t.Fatalf("GET /mcp: %v", err)
	}
	defer mcpResp.Body.Close()
	select {
	case <-mcpConnected:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for GET /mcp stream to connect")
	}

	// Graceful shutdown must complete promptly without hitting the deadline.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		t.Fatalf("httpServer.Shutdown failed with active streams: %v", err)
	}
	if err := <-serveErr; err != nil && err != http.ErrServerClosed {
		t.Fatalf("httpServer.Serve error: %v", err)
	}
}
