// Command qrtrail runs the QRTrail server or drives it from the command line.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"qrtrail/internal/api"
	"qrtrail/internal/cli"
	"qrtrail/internal/config"
	"qrtrail/internal/events"
	"qrtrail/internal/jobs"
	"qrtrail/internal/store"
	"qrtrail/internal/web"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "serve" {
		if err := serve(); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println(api.Version)
		return
	}
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}

func serve() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))

	st, err := store.Open(filepath.Join(cfg.DataDir, "qrtrail.db"))
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer st.Close()

	// Root context for the process; cancelled by SIGINT/SIGTERM.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Background workers use their own context so they can finish the HTTP
	// phase first. They are stopped after the listener has drained.
	workCtx, cancelWork := context.WithCancel(context.Background())
	defer cancelWork()

	rec := events.NewRecorder(st, 50000, log)
	recDone := make(chan struct{})
	go func() { rec.Run(workCtx); close(recDone) }()

	runner := jobs.New(st, log)
	if err := runner.Start(workCtx); err != nil {
		return err
	}

	srv := api.New(api.Deps{Config: cfg, Store: st, Recorder: rec, Jobs: runner, Logger: log, Web: web.Assets()})

	// Bind before announcing anything, so a busy port fails loudly and first.
	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.Listen, err)
	}

	users, err := st.CountUsers(ctx)
	if err != nil {
		return err
	}
	if users == 0 {
		tok, err := srv.IssueSetupToken(ctx)
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "\n  QRTrail first-run setup\n  Open %s and enter this one-time setup token (valid 1 hour):\n\n      %s\n\n",
			"http://"+cfg.Listen+"/", tok)
	}

	httpSrv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	errCh := make(chan error, 1)
	go func() { errCh <- httpSrv.Serve(ln) }()
	log.Info("QRTrail listening", "addr", cfg.Listen, "redirect_base_url", cfg.RedirectBaseURL, "data_dir", cfg.DataDir)

	select {
	case <-ctx.Done():
		log.Info("shutdown requested; draining HTTP")
	case err := <-errCh:
		if err != nil && err != http.ErrServerClosed {
			cancelWork()
			<-recDone
			<-runner.Done()
			return err
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		log.Warn("HTTP shutdown incomplete", "error", err)
	}
	cancelWork()
	<-recDone
	<-runner.Done()
	log.Info("stopped", "events_written", rec.Written.Load(),
		"events_dropped", rec.Dropped.Load(), "events_lost_on_write", rec.LostOnWrite.Load())
	return nil
}
