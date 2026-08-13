// Command gitviewer runs the service and manages its per-user installation.
// The HTTP composition root remains independently testable.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/carlos-sarmiento/git-view/internal/config"
	"github.com/carlos-sarmiento/git-view/internal/discovery"
	"github.com/carlos-sarmiento/git-view/internal/gitexec"
	"github.com/carlos-sarmiento/git-view/internal/gitservice"
	"github.com/carlos-sarmiento/git-view/internal/gitstate"
	"github.com/carlos-sarmiento/git-view/internal/httpapi"
	"github.com/carlos-sarmiento/git-view/internal/operations"
	"github.com/carlos-sarmiento/git-view/internal/repository"
	"github.com/carlos-sarmiento/git-view/internal/store"
)

var version = "dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		slog.Error("gitviewer command failed", "error", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) > 0 && args[0] == "setup" {
		return runSetup(args[1:])
	}

	flags := flag.NewFlagSet("gitviewer", flag.ContinueOnError)
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage: gitviewer [--config PATH] [--version]")
		fmt.Fprintln(flags.Output(), "       gitviewer setup")
		fmt.Fprintln(flags.Output(), "\nCommands:\n  setup  Create the default config and install the user systemd service")
		fmt.Fprintln(flags.Output(), "\nOptions:")
		flags.PrintDefaults()
	}
	configPath := flags.String("config", "", "path to the required GitViewer configuration")
	showVersion := flags.Bool("version", false, "print the GitViewer version")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *showVersion {
		fmt.Println(version)
		return nil
	}
	if *configPath == "" {
		return fmt.Errorf("--config is required")
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		return err
	}
	runner, err := gitexec.NewRunner(cfg.GitExecutable, cfg.GitOperationTimeout, int(cfg.MaximumDiffBytes), int(cfg.MaximumDiffBytes))
	if err != nil {
		return fmt.Errorf("initialize Git process runner: %w", err)
	}
	database, err := store.Open(context.Background(), cfg.DatabasePath)
	if err != nil {
		return err
	}
	defer database.Close()

	operationManager := operations.NewManager(cfg.GitOperationTimeout)
	defer operationManager.Close()
	operationManager.SetRecordHook(func(record operations.Record) error {
		if err := database.SaveOperation(context.Background(), record); err != nil {
			slog.Error("persist Git operation", "operationId", record.ID, "error", err)
			return err
		}
		return nil
	})
	operationManager.SetRecordBatchHook(func(records []operations.Record) error {
		return database.SaveOperations(context.Background(), records)
	})
	git := gitservice.Service{
		Runner: runner, Reader: gitstate.Reader{Runner: runner}, Detector: gitstate.OperationDetector{},
		Operations: operationManager, MaximumDiffBytes: cfg.MaximumDiffBytes,
		MaximumDiffLines: cfg.MaximumDiffLines, MaximumFileBytes: cfg.MaximumFileViewBytes,
		Classification: gitservice.NewClassificationCache(64),
	}
	scanner := discovery.Scanner{Inspector: repository.IdentityInspector{Runner: runner}, Concurrency: 8}
	api := httpapi.New(cfg, database, scanner, git, operationManager, version)
	defer api.Close()

	// Derive every request context from a cancelable base so shutdown can end
	// long-lived streams (SSE) instead of waiting for the shutdown deadline.
	baseCtx, cancelBase := context.WithCancel(context.Background())
	defer cancelBase()
	httpServer := &http.Server{
		Addr:              cfg.ListenAddress,
		Handler:           api.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       90 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return baseCtx },
	}
	httpServer.RegisterOnShutdown(cancelBase)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	api.StartInitialScan(ctx)
	go func() {
		ticker := time.NewTicker(cfg.FullScanInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				api.StartInitialScan(ctx)
			}
		}
	}()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			slog.Error("GitViewer HTTP shutdown failed", "error", err)
		}
	}()

	slog.Info("GitViewer listening", "listenAddress", cfg.ListenAddress, "repositoryRoots", len(cfg.RepositoryRoots), "version", version)
	err = httpServer.ListenAndServe()
	if err != nil && err != http.ErrServerClosed {
		return fmt.Errorf("serve GitViewer: %w", err)
	}
	return nil
}
