package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/AnisShreyan/OppsAi/implementations/go/internal/api"
	"github.com/AnisShreyan/OppsAi/implementations/go/internal/auth"
	"github.com/AnisShreyan/OppsAi/implementations/go/internal/config"
	"github.com/AnisShreyan/OppsAi/implementations/go/internal/database"
	"github.com/AnisShreyan/OppsAi/implementations/go/internal/web"
)

var version = "0.1.0-dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		slog.Error("opps", "error", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: opps {serve|setup|reset-password|version}")
	}
	switch args[0] {
	case "version":
		fmt.Println(version)
		return nil
	case "serve", "setup", "reset-password":
	default:
		return fmt.Errorf("unsupported command %q (use serve, setup, reset-password or version)", args[0])
	}
	if os.Geteuid() == 0 {
		return errors.New("run Opps AI as an unprivileged user")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	startup, cancel := context.WithTimeout(ctx, 15*time.Second)
	db, err := database.Open(startup, cfg.DataDir)
	cancel()
	if err != nil {
		return err
	}
	defer db.Close()

	switch args[0] {
	case "setup":
		token, err := auth.New(db).IssueSetupToken(ctx)
		if err != nil {
			return err
		}
		fmt.Println(token)
		return nil
	case "reset-password":
		return resetPassword(ctx, auth.New(db))
	}

	log := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: cfg.LogLevel}))
	options := api.Options{Address: cfg.Address, DataDir: cfg.DataDir, Version: version,
		DevOrigin: config.DevOrigin()}
	srv := &http.Server{
		Addr: cfg.Address, Handler: api.New(options, db, web.Handler(), log),
		ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 12 * time.Second,
		IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10,
	}
	result := make(chan error, 1)
	go func() {
		log.Info("starting HTTP server", "address", cfg.Address, "version", version)
		result <- srv.ListenAndServe()
	}()
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		stop()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			_ = srv.Close()
			return err
		}
		return nil
	}
}
