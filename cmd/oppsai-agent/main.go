package main

import (
	"context"
	"encoding/json"
	"flag"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/AnisShreyan/OppsAi/internal/agent"
	"github.com/AnisShreyan/OppsAi/internal/deployment"
	"github.com/AnisShreyan/OppsAi/internal/platform"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if len(os.Args) == 6 && os.Args[1] == "--workload-worker" && os.Geteuid() != 0 {
		var request platform.WorkloadRequest
		decoder := json.NewDecoder(io.LimitReader(os.Stdin, 128*1024))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&request) != nil || decoder.Decode(new(any)) != io.EOF {
			os.Exit(1)
		}
		result, err := deployment.RunWorkload(ctx, os.Args[2], os.Args[3], os.Args[4], os.Args[5], request)
		if json.NewEncoder(os.Stdout).Encode(agent.WorkloadOutput(result, err)) != nil {
			os.Exit(1)
		}
		return
	}

	var cfg agent.Config
	flag.StringVar(&cfg.Socket, "socket", agent.DefaultSocket, "agent Unix socket")
	flag.StringVar(&cfg.DashboardUser, "dashboard-user", "oppsai", "Linux user permitted to connect")
	flag.StringVar(&cfg.TerminalUser, "terminal-user", "oppsai-shell", "unprivileged browser shell Linux user")
	flag.StringVar(&cfg.TerminalGroup, "terminal-group", "oppsai-projects", "shared project Linux group")
	flag.StringVar(&cfg.ProjectRoot, "project-root", agent.DefaultProject, "root of shared project directories")
	flag.StringVar(&cfg.Units, "units", "/etc/oppsai/managed-units", "root-owned systemd management allowlist")
	flag.StringVar(&cfg.DeployUser, "deploy-user", "", "dedicated project workload Linux account")
	flag.StringVar(&cfg.DeploySocket, "deploy-socket", "", "dedicated rootless Podman Unix socket")
	flag.StringVar(&cfg.DeployBuildBus, "deploy-build-bus", "", "dedicated systemd user manager bus socket")
	flag.StringVar(&cfg.ProxySocket, "proxy-socket", "", "protected Caddy admin Unix socket")
	flag.StringVar(&cfg.ProxyUser, "proxy-user", "caddy", "Linux identity running Caddy")
	flag.StringVar(&cfg.ProxyGateway, "proxy-gateway", "", "loopback project gateway address")
	flag.StringVar(&cfg.ProxyDomainSuffix, "proxy-domain-suffix", "", "dedicated project hostname suffix")
	flag.Parse()
	if err := agent.Serve(ctx, cfg); err != nil {
		slog.Error("Linux management agent stopped", "error", err)
		os.Exit(1)
	}
}
