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
	"os/signal"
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
	mcpEnabled := flag.Bool("mcp", true, "Enable Streamable HTTP MCP endpoint at /mcp")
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
		srv.MountMCP(mcpserver.NewHTTPHandler(svc))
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
