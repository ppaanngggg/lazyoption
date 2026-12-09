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
	"syscall"
	"time"

	"lazyoption/internal/scheduler"
	"lazyoption/internal/server"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

func main() {
	host := flag.String("host", "127.0.0.1", "HTTP bind host")
	port := flag.Int("port", 8080, "HTTP bind port")
	dataDir := flag.String("data", "./data", "Directory for SQLite database")
	headless := flag.Bool("headless", false, "Do not automatically open the browser")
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

	sched := scheduler.New()
	sched.Start()
	defer sched.Stop()

	srv, err := server.New(st, cfgMgr, sched)
	if err != nil {
		log.Fatalf("init server: %v", err)
	}
	srv.StartSupervisor(context.Background())
	defer srv.StopSupervisor()

	addr := net.JoinHostPort(*host, fmt.Sprintf("%d", *port))
	httpServer := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("listen %s: %v", addr, err)
	}

	url := fmt.Sprintf("http://%s", addr)
	log.Printf("LazyOption v%s listening on %s", server.Version, url)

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
