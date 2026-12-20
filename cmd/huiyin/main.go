package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/xuufaa/huiyin/internal/config"
	"github.com/xuufaa/huiyin/internal/exporter"
	"github.com/xuufaa/huiyin/internal/notify"
	"github.com/xuufaa/huiyin/internal/store"
	"github.com/xuufaa/huiyin/internal/telegrambot"
	"github.com/xuufaa/huiyin/internal/turnstile"
	"github.com/xuufaa/huiyin/internal/web"
)

var version = "dev"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) < 2 {
		return fmt.Errorf("usage: huiyin <serve|migrate|backup|export|hash-admin-password|version>")
	}
	switch os.Args[1] {
	case "version":
		fmt.Printf("huiyin %s\n", version)
		return nil
	case "migrate":
		return runMigrate()
	case "backup":
		return runBackup(os.Args[2:])
	case "export":
		return runExport(os.Args[2:])
	case "hash-admin-password":
		return runHashAdminPassword(os.Args[2:])
	case "serve":
		return runServe()
	default:
		return fmt.Errorf("unknown command %q; expected serve, migrate, backup, export, hash-admin-password, or version", os.Args[1])
	}
}

func runMigrate() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	database, err := store.Open(ctx, cfg.DatabasePath)
	if err != nil {
		return err
	}
	defer database.Close()
	if err := database.Migrate(ctx); err != nil {
		return err
	}
	if err := database.EnsureChannels(ctx, cfg.Channels); err != nil {
		return err
	}
	fmt.Println("database migrations applied")
	return nil
}

func runBackup(args []string) error {
	flags := flag.NewFlagSet("backup", flag.ContinueOnError)
	destination := flags.String("output", "", "new backup file path")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*destination) == "" {
		return fmt.Errorf("backup requires --output <new-file-path>")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if _, err := os.Stat(cfg.DatabasePath); err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("source database does not exist")
		}
		return fmt.Errorf("inspect source database: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	database, err := store.Open(ctx, cfg.DatabasePath)
	if err != nil {
		return err
	}
	defer database.Close()
	if err := database.Backup(ctx, *destination); err != nil {
		return err
	}
	fmt.Printf("backup written to %s\n", *destination)
	return nil
}

func runExport(args []string) error {
	flags := flag.NewFlagSet("export", flag.ContinueOnError)
	format := flags.String("format", "", "export format: csv or json")
	destination := flags.String("output", "", "new export file path")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("export does not accept positional arguments")
	}
	if strings.TrimSpace(*destination) == "" {
		return fmt.Errorf("export requires --output <new-file-path>")
	}
	normalizedFormat := strings.ToLower(strings.TrimSpace(*format))
	if normalizedFormat != exporter.FormatCSV && normalizedFormat != exporter.FormatJSON {
		return fmt.Errorf("export requires --format csv or --format json")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	info, err := os.Stat(cfg.DatabasePath)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("source database does not exist")
		}
		return fmt.Errorf("inspect source database: %w", err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("source database is not a regular file")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	database, err := store.OpenReadOnly(ctx, cfg.DatabasePath)
	if err != nil {
		return err
	}
	defer database.Close()
	if err := exporter.WriteFile(ctx, database, normalizedFormat, *destination); err != nil {
		return err
	}
	fmt.Printf("export written to %s\n", *destination)
	return nil
}

func runServe() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if err := cfg.ValidateServe(); err != nil {
		return err
	}

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	database, err := store.Open(ctx, cfg.DatabasePath)
	if err != nil {
		return err
	}
	defer database.Close()
	if err := database.Migrate(ctx); err != nil {
		return err
	}
	if err := database.EnsureChannels(ctx, cfg.Channels); err != nil {
		return err
	}
	telegramAPI := notify.NewTelegram(cfg.TelegramBotToken)
	telegramProcessor := telegrambot.NewProcessor(database, cfg.TelegramAdminIDs, telegramAPI, logger)
	var telegramWebhook http.Handler
	if !cfg.TelegramPolling {
		telegramWebhook = telegramProcessor.Webhook(cfg.TelegramWebhookSecret)
	}
	handler, err := web.NewHandler(cfg, database, turnstile.NewClient(cfg.TurnstileSecret, cfg.TurnstileHostname), telegramWebhook, logger)
	if err != nil {
		return err
	}

	server := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 * 1024,
	}
	listener, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.ListenAddr, err)
	}
	if !cfg.TelegramPolling {
		webhookCtx, cancelWebhook := context.WithTimeout(ctx, 10*time.Second)
		err := telegramAPI.SetWebhook(webhookCtx, cfg.TelegramWebhookURL, cfg.TelegramWebhookSecret)
		cancelWebhook()
		if err != nil {
			_ = listener.Close()
			return fmt.Errorf("configure Telegram webhook: %w", err)
		}
	}

	workerCtx, cancelWorker := context.WithCancel(ctx)
	defer cancelWorker()
	var workers sync.WaitGroup
	workers.Add(1)
	go func() {
		defer workers.Done()
		notify.RunOutbox(workerCtx, database, telegramAPI, logger)
	}()
	if cfg.TelegramPolling {
		workers.Add(1)
		go func() {
			defer workers.Done()
			telegramProcessor.RunPolling(workerCtx, telegramAPI)
		}()
	}

	serverErrors := make(chan error, 1)
	go func() {
		logger.Info("Huiyin server starting", "address", cfg.ListenAddr)
		if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
			serverErrors <- err
		}
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			_ = server.Close()
			cancelWorker()
			workers.Wait()
			return fmt.Errorf("shut down HTTP server: %w", err)
		}
		cancelWorker()
		workers.Wait()
		logger.Info("Huiyin server stopped")
		return nil
	case err := <-serverErrors:
		cancelWorker()
		workers.Wait()
		return fmt.Errorf("HTTP server failed: %w", err)
	}
}
