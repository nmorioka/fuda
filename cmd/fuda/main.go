package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"fuda/internal/api"
	"fuda/internal/auth"
	"fuda/internal/config"
	"fuda/internal/eventbus"
	"fuda/internal/mcpserver"
	"fuda/internal/service"
	"fuda/internal/storage"
	"fuda/internal/store/sqlite"
	"fuda/web"
)

func main() {
	var opts config.CLIOptions
	flag.StringVar(&opts.ConfigPath, "config", "", "Path to JSON config file")
	flag.StringVar(&opts.Addr, "addr", "", "HTTP listen address (default 127.0.0.1:8080)")
	flag.StringVar(&opts.DataDir, "data-dir", "", "Base data directory (default ./data)")
	flag.Int64Var(&opts.QuotaMB, "quota-mb", 0, "Storage quota in MiB (default 100)")
	flag.StringVar(&opts.Token, "token", "", "API Bearer token for AI agents (auto-generated if omitted)")
	flag.StringVar(&opts.AgentName, "agent-name", "", "Display name for CLI --token actor (default ai-agent)")
	flag.StringVar(&opts.Scopes, "scopes", "", "Comma-separated scopes for CLI --token (default all scopes)")
	flag.StringVar(&opts.Boards, "boards", "", "Comma-separated board IDs allowed for CLI --token (default all boards)")
	flag.BoolVar(&opts.RequireUIAuth, "require-ui-auth", false, "Require Bearer token authentication for the Web UI as well")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))

	cfg, err := config.Load(opts)
	if err != nil {
		logger.Error("failed to load configuration", "err", err)
		os.Exit(1)
	}

	dbStore, err := sqlite.Open(cfg.DBPath())
	if err != nil {
		logger.Error("failed to open sqlite store", "path", cfg.DBPath(), "err", err)
		os.Exit(1)
	}
	defer dbStore.Close()

	localStorage, err := storage.NewLocalRootStorage(cfg.StorageDir(), cfg.QuotaBytes, cfg.MaxReadBytes)
	if err != nil {
		logger.Error("failed to open sandboxed storage", "path", cfg.StorageDir(), "err", err)
		os.Exit(1)
	}
	defer localStorage.Close()

	bus := eventbus.NewMemoryBus()
	kanbanSvc := service.NewKanbanService(dbStore, dbStore, bus, localStorage)
	storageSvc := service.NewStorageService(localStorage, dbStore, dbStore, bus)
	authenticator := auth.NewAuthenticator(cfg.Tokens)
	mcpSrv := mcpserver.New(kanbanSvc, storageSvc)

	staticFS, err := web.DistFS()
	if err != nil {
		logger.Error("failed to load embedded web UI", "err", err)
		os.Exit(1)
	}

	httpAPI := api.NewServer(api.Options{
		Kanban:          kanbanSvc,
		Storage:         storageSvc,
		Bus:             bus,
		Authenticator:   authenticator,
		MCP:             mcpSrv,
		AllowLocalHuman: cfg.AllowLocalHuman,
		Addr:            cfg.Addr,
		StaticFS:        staticFS,
	})

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           httpAPI.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	printBanner(cfg)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			logger.Error("http server error", "err", err)
			os.Exit(1)
		}
	case <-ctx.Done():
		logger.Info("shutting down fuda...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			logger.Error("graceful shutdown failed", "err", err)
		}
	}
}

func printBanner(cfg *config.Config) {
	url := "http://" + cfg.Addr
	if strings.HasPrefix(cfg.Addr, ":") {
		url = "http://127.0.0.1" + cfg.Addr
	}
	fmt.Printf("\n")
	fmt.Printf("  fuda %s — AI Agent Kanban & Sandboxed Storage\n", mcpserver.ServerVersion)
	fmt.Printf("  ─────────────────────────────────────────────────────\n")
	fmt.Printf("  Web UI:          %s\n", url)
	fmt.Printf("  MCP (HTTP):      %s/mcp\n", url)
	fmt.Printf("  MCP (SSE):       %s/mcp/sse\n", url)
	fmt.Printf("  SQLite DB:       %s\n", cfg.DBPath())
	fmt.Printf("  Sandbox Storage: %s (quota: %d MiB)\n", cfg.StorageDir(), cfg.QuotaBytes/(1024*1024))
	if cfg.GeneratedToken != "" {
		fmt.Printf("\n  [!] Auto-generated API Token (pass --token or --config to persist):\n")
		fmt.Printf("      Authorization: Bearer %s\n", cfg.GeneratedToken)
	} else {
		fmt.Printf("  API Tokens:      %d configured\n", len(cfg.Tokens))
	}
	fmt.Printf("\n")
}
