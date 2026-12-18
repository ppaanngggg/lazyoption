package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"lazyoption/internal/app"
	"lazyoption/internal/broker/registry"
	"lazyoption/internal/marketdata"
	"lazyoption/internal/marketdata/parquet"
	databentosrc "lazyoption/internal/marketdata/sources/databento"
	indexclosesrc "lazyoption/internal/marketdata/sources/indexclose"
	mcpserver "lazyoption/internal/mcp"
	"lazyoption/internal/rates"
	"lazyoption/internal/server"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

func main() {
	host := flag.String("host", "127.0.0.1", "HTTP bind host")
	port := flag.Int("port", 8080, "HTTP bind port")
	dataDir := flag.String("data", "./data", "Directory for SQLite database")
	headless := flag.Bool("headless", false, "Do not automatically open the browser")
	mcpEnabled := flag.Bool("mcp", true, "Enable Streamable HTTP MCP endpoint at /mcp")
	mcpReadOnly := flag.Bool("mcp-read-only", false, "Restrict MCP endpoint to read-only tools and resources")
	mcpDisableTrading := flag.Bool("mcp-disable-trading", false, "Disable MCP broker trading tools (signal_execute, trade_group_close, order_cancel)")
	authToken := flag.String("auth-token", "", "Require access token for API and MCP requests (or set LAZYOPTION_AUTH_TOKEN)")
	flag.Parse()

	st, err := store.Open(*dataDir)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer st.Close()

	cfgMgr, err := settings.NewManager(st)
	if err != nil {
		log.Fatalf("init settings: %v", err)
	}

	ratesMgr, err := rates.NewManager(st)
	if err != nil {
		log.Fatalf("init rates: %v", err)
	}

	svc := app.New(st, cfgMgr, app.Options{
		DataDir:              *dataDir,
		Rates:                ratesMgr,
		MarketDataFactory:    registry.ResolveMarketData,
		TradingBrokerFactory: registry.ResolveTradingBroker,
		CacheStoreFactory: func(dir string) (marketdata.CacheStore, error) {
			return parquet.Open(dir)
		},
		HistoricalSourceFactory: func(cfg marketdata.SourceConfig) (marketdata.HistoricalSource, error) {
			switch cfg.Provider {
			case "", "databento":
				return databentosrc.New(databentosrc.Config{
					APIKey:  cfg.APIKey,
					BaseURL: cfg.BaseURL,
				}), nil
			default:
				return nil, fmt.Errorf("%w: unsupported historical market data source %q", app.ErrInvalidInput, cfg.Provider)
			}
		},
		IndexCloseFetcher: indexclosesrc.New(indexclosesrc.Config{}),
	})
	resolvedAuthToken := strings.TrimSpace(*authToken)
	if resolvedAuthToken == "" {
		resolvedAuthToken = strings.TrimSpace(os.Getenv("LAZYOPTION_AUTH_TOKEN"))
	}

	srv, err := server.NewWithOptions(svc, server.Options{
		AuthToken: resolvedAuthToken,
	})
	if err != nil {
		log.Fatalf("init server: %v", err)
	}

	if *mcpEnabled {
		srv.MountMCP(mcpserver.NewHTTPHandler(svc, mcpserver.Options{
			ReadOnly:       *mcpReadOnly,
			DisableTrading: *mcpDisableTrading,
		}))
	}

	srv.StartSupervisor(context.Background())
	defer srv.StopSupervisor()

	addr := net.JoinHostPort(*host, fmt.Sprintf("%d", *port))
	httpServer := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	httpServer.RegisterOnShutdown(srv.CloseStreams)

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("listen %s: %v", addr, err)
	}

	url := fmt.Sprintf("http://%s", addr)
	log.Printf("LazyOption v%s listening on %s", server.Version, url)
	if resolvedAuthToken != "" {
		log.Printf("LazyOption auth enabled (Bearer token / session cookie required for /api/* and /mcp)")
	} else if *host != "127.0.0.1" && *host != "localhost" && *host != "::1" {
		log.Printf("WARNING: listening on %s without -auth-token or LAZYOPTION_AUTH_TOKEN", *host)
	}
	if *mcpEnabled {
		log.Printf("LazyOption MCP Streamable HTTP endpoint available at %s/mcp", url)
	}

	if !*headless {
		go openBrowser(url)
	}

	errCh := make(chan error, 1)
	go func() {
		if err := httpServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-sigCh:
		log.Printf("received %s, shutting down...", sig)
	case err := <-errCh:
		if err != nil {
			log.Fatalf("server error: %v", err)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(ctx); err != nil {
		log.Printf("graceful shutdown error: %v", err)
		_ = httpServer.Close()
	}
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "linux":
		cmd = exec.Command("xdg-open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		return
	}
	if err := cmd.Start(); err != nil {
		log.Printf("could not open browser automatically: %v", err)
	}
}
