package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/AnisShreyan/OppsAi/internal/agent"
)

func main() {
	var cfg agent.Config
	flag.StringVar(&cfg.Socket, "socket", agent.DefaultSocket, "agent Unix socket")
	flag.StringVar(&cfg.DashboardUser, "dashboard-user", "oppsai", "Linux user permitted to connect")
	flag.StringVar(&cfg.TerminalUser, "terminal-user", "oppsai-shell", "unprivileged browser shell Linux user")
	flag.StringVar(&cfg.TerminalGroup, "terminal-group", "oppsai-projects", "shared project Linux group")
	flag.StringVar(&cfg.ProjectRoot, "project-root", agent.DefaultProject, "root of shared project directories")
	flag.StringVar(&cfg.Units, "units", "/etc/oppsai/managed-units", "root-owned systemd management allowlist")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := agent.Serve(ctx, cfg); err != nil {
		slog.Error("Linux management agent stopped", "error", err)
		os.Exit(1)
	}
}
