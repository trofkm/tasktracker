// Package app wires the store, HTTP API, and server lifecycle.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"strconv"
	"sync"
	"time"

	"tasktracker/internal/api"
	"tasktracker/internal/store"
	"tasktracker/internal/watch"
	"tasktracker/internal/web"
)

const (
	shutdownTimeout   = 5 * time.Second
	readHeaderTimeout = 5 * time.Second
	idleTimeout       = 60 * time.Second
)

// Config carries the process-level settings for one server run.
type Config struct {
	Root      string
	Addr      string
	Open      bool
	MaxUpload int64
}

// Serve loads the task tree and serves it until ctx is cancelled.
func Serve(ctx context.Context, cfg Config) error {
	if cfg.Addr == "" {
		return errors.New("listen address is empty")
	}
	if cfg.MaxUpload <= 0 {
		return errors.New("max upload must be positive")
	}

	hub := api.NewHub()
	defer hub.Close()
	tasks := store.New(cfg.Root, store.WithChangeListener(hub.Publish))
	if err := tasks.Reload(); err != nil {
		return fmt.Errorf("load task tree: %w", err)
	}

	watcher := watch.New(cfg.Root, tasks)
	runCtx, cancel := context.WithCancel(ctx)
	var watcherDone sync.WaitGroup
	defer watcherDone.Wait()
	// Cancel before waiting: a serve error leaves ctx alive, and the watcher
	// only stops when its own context is cancelled.
	defer cancel()
	watcherDone.Go(func() {
		if err := watcher.Run(runCtx); err != nil {
			slog.Error("watch task tree", "error", err)
		}
	})

	listener, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.Addr, err)
	}

	port, err := listenerPort(listener)
	if err != nil {
		if closeErr := listener.Close(); closeErr != nil {
			return fmt.Errorf("%w (close listener: %v)", err, closeErr)
		}
		return err
	}

	if isWildcard(listener) {
		slog.Warn("binding to all interfaces; Host header validation still accepts loopback only", "addr", listener.Addr().String())
	}

	server := &http.Server{
		Handler: api.New(api.Config{
			Store:          tasks,
			Events:         hub,
			AllowedHosts:   loopbackHosts(port),
			AllowedOrigins: loopbackOrigins(port),
			MaxUpload:      cfg.MaxUpload,
			Assets:         web.Dist(),
		}),
		ReadHeaderTimeout: readHeaderTimeout,
		IdleTimeout:       idleTimeout,
	}

	if cfg.Open {
		openBrowser(serverURL(port))
	}
	slog.Info("task tracker listening", "url", serverURL(port), "root", cfg.Root)

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- server.Serve(listener)
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		hub.Close()
		if err := server.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shutdown server: %w", err)
		}
		return nil
	case err := <-serveErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("serve: %w", err)
	}
}

// serverURL advertises loopback: the host guard accepts no other host.
func serverURL(port int) string {
	return "http://127.0.0.1:" + strconv.Itoa(port)
}

func listenerPort(listener net.Listener) (int, error) {
	addr, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		return 0, fmt.Errorf("unexpected listener address %T", listener.Addr())
	}
	return addr.Port, nil
}

func isWildcard(listener net.Listener) bool {
	addr, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		return false
	}
	return addr.IP.IsUnspecified()
}

// loopbackHosts is the only accepted Host set. A wildcard bind does not widen
// it: the check exists to reject DNS-rebinding requests from web pages.
func loopbackHosts(port int) []string {
	suffix := ":" + strconv.Itoa(port)
	return []string{"127.0.0.1" + suffix, "localhost" + suffix}
}

func loopbackOrigins(port int) []string {
	hosts := loopbackHosts(port)
	origins := make([]string, len(hosts))
	for index, host := range hosts {
		origins[index] = "http://" + host
	}
	return origins
}

func openBrowser(url string) {
	var command *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		command = exec.Command("open", url)
	case "windows":
		command = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		command = exec.Command("xdg-open", url)
	}
	if err := command.Start(); err != nil {
		slog.Warn("open browser", "error", err)
		return
	}
	go func() {
		if err := command.Wait(); err != nil {
			slog.Warn("browser process", "error", err)
		}
	}()
}
