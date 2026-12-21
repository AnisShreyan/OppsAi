package main

import (
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"path/filepath"
	"sync"

	"github.com/AnisShreyan/OppsAi/internal/agent"
	"github.com/AnisShreyan/OppsAi/internal/ai"
	"github.com/AnisShreyan/OppsAi/internal/api"
	"github.com/AnisShreyan/OppsAi/internal/audit"
	"github.com/AnisShreyan/OppsAi/internal/auth"
	"github.com/AnisShreyan/OppsAi/internal/config"
	"github.com/AnisShreyan/OppsAi/internal/deployment"
	"github.com/AnisShreyan/OppsAi/internal/filesystem"
	"github.com/AnisShreyan/OppsAi/internal/incidents"
	"github.com/AnisShreyan/OppsAi/internal/mcp"
	"github.com/AnisShreyan/OppsAi/internal/monitoring"
	"github.com/AnisShreyan/OppsAi/internal/projects"
	"github.com/AnisShreyan/OppsAi/internal/rag"
	"github.com/AnisShreyan/OppsAi/internal/recovery"
	"github.com/AnisShreyan/OppsAi/internal/services"
	"github.com/AnisShreyan/OppsAi/internal/terminal"
	"github.com/AnisShreyan/OppsAi/web"
	"github.com/go-chi/chi/v5"
)

func application(cfg config.Config, authService *auth.Service, db *sql.DB) ([]applicationListener, func(), error) {
	auditStore := audit.Store{DB: db}
	client := agent.NewClient(cfg.AgentSocket)
	files := filesystem.New(cfg.Workspace, auditStore.Record)
	serviceHandler := services.New(client, auditStore.Record)
	terminalHandler := terminal.New(client, cfg.Origin, func(r *http.Request) bool {
		_, err := authService.Lookup(r)
		return err == nil
	}, auditStore.Record)
	stateDir := filepath.Dir(cfg.Database)
	deploymentHandler := deployment.Handler{DB: db, Workspace: cfg.Workspace, StateDir: stateDir, Origin: cfg.StaticOrigin, SharedOrigin: cfg.SharedProjectOrigin, Audit: auditStore, Workloads: client,
		ExcludedListeners: []string{cfg.Listen, cfg.StaticListen, cfg.ProjectListen},
	}
	deploymentHandler.Init()
	deploymentJobs := deployment.NewJobs(&deploymentHandler)
	deployEnabled := cfg.StaticOrigin != ""
	if deployEnabled {
		if err := deploymentHandler.Validate(cfg.Origin); err != nil {
			return nil, nil, err
		}
	}
	domainHandler := deployment.DomainHandler{Deployment: deploymentHandler, Manager: client,
		Suffix: cfg.ProjectDomainSuffix, Ingress: cfg.ProjectIngressAddresses,
		ExcludedListeners: []string{cfg.Listen, cfg.StaticListen, cfg.ProjectListen},
	}
	projectHandler := projects.Handler{EmbeddingAddress: cfg.EmbeddingAddress, EmbeddingModel: cfg.EmbeddingModel, DB: db, Workspace: cfg.Workspace, PrivateDir: stateDir, Audit: auditStore, DeployEnabled: deployEnabled, WorkloadsAvailable: deploymentHandler.WorkloadAvailable, DomainsAvailable: domainHandler.Available, QueueDeploy: deploymentJobs.Enqueue}
	incidentStore := incidents.Store{DB: db}
	healthChecks := monitoring.NewHTTPChecks(db, auditStore, cfg.Listen, cfg.StaticListen, cfg.ProjectListen)
	recoveryHandler := recovery.New(client, incidentStore.Fingerprint, func(r *http.Request) (string, error) {
		session, err := authService.Lookup(r)
		return session.ID, err
	}, auditStore.RecordChecked)
	recoveryHandler.SetIncidentOpener(incidentStore.OpenServiceFailure)
	monitor := &monitoring.Monitor{
		Workspace: cfg.Workspace, Incidents: incidentStore, Projects: projectHandler.Count,
		Services: func(ctx context.Context) ([]monitoring.ServiceState, error) {
			items, err := serviceHandler.List(ctx)
			if err != nil {
				return nil, err
			}
			result := make([]monitoring.ServiceState, 0, len(items))
			for _, item := range items {
				if item.Kind == "systemd" || item.Kind == "docker" {
					result = append(result, monitoring.ServiceState{Name: item.Name, Status: item.Status, Kind: item.Kind})
				}
			}
			return result, nil
		},
	}
	provider := &ai.Codex{
		Binary: ai.ResolveBinary(cfg.CodexBinary), Directory: filepath.Join(stateDir, "codex-work"),
		AuthDir: filepath.Join(stateDir, "codex-home"), Tools: mcp.Summary{Snapshot: monitor.Snapshot},
	}
	projectHandler.Inventory = client.Inventory
	projectHandler.Generate = provider.ProjectDraft
	projectHandler.Build = func(ctx context.Context, prompt string, schema map[string]any, model, effort string) (string, *projects.BuildUsage, error) {
		raw, usage, err := provider.ProjectBuild(ctx, prompt, schema, model, effort)
		if usage == nil {
			return raw, nil, err
		}
		return raw, &projects.BuildUsage{
			InputTokens: usage.InputTokens, CachedInputTokens: usage.CachedInputTokens,
			OutputTokens: usage.OutputTokens, ReasoningOutputTokens: usage.ReasoningOutputTokens,
			TotalTokens: usage.TotalTokens, ModelContextWindow: usage.ModelContextWindow,
		}, err
	}
	projectHandler.AIConnected = provider.Connected
	recoveryHandler.SetDiagnosisWithModel(provider.StructuredWithModel)
	recoveryHandler.SetLogReader(client.Logs)
	recoveryHandler.SetWorkerManager(client)
	recoveryHandler.SetDB(db)
	recoveryHandler.SetServiceManager(client)
	recoveryHandler.SetInventory(client.Inventory)
	recoveryHandler.SetEmbedding(cfg.EmbeddingAddress, cfg.EmbeddingModel)
	recoveryHandler.SetWorkloadRunner(deploymentHandler.RunWorkloadAction)
	recoveryHandler.SetProjectRAG(func(ctx context.Context, folder, query string) ([]rag.Chunk, error) {
		res, err := projectHandler.RetrieveContext(ctx, folder, query)
		if err != nil {
			return nil, err
		}
		out := make([]rag.Chunk, len(res.Chunks))
		for i, ch := range res.Chunks {
			out[i] = rag.Chunk{Path: ch.Path, StartLine: ch.StartLine, EndLine: ch.EndLine, Score: ch.Score, Snippet: ch.Snippet}
		}
		return out, nil
	})
	if err := recoveryHandler.LoadCatalog("/etc/oppsai/repair-catalog.json"); err != nil {
		slog.Error("Repair catalog unavailable", "error", err)
	}
	assistant := ai.Handler{Provider: provider, Audit: auditStore}
	ctx, stop := context.WithCancel(context.Background())
	var background sync.WaitGroup
	draftJobs := projectHandler.DraftJobs(ctx)
	background.Go(func() { provider.Restore(ctx) })
	background.Go(func() { deploymentJobs.Run(ctx) })
	background.Go(func() { monitor.Run(ctx) })
	if len(cfg.AutoRestartUnits) > 0 {
		background.Go(func() { recoveryHandler.RunAuto(ctx, db, cfg.AutoRestartUnits, auditStore.RecordContext) })
	}
	background.Go(func() { healthChecks.Run(ctx) })
	background.Go(func() { monitoring.RunTLS(ctx, incidentStore, cfg.Origin, cfg.StaticOrigin) })
	handler := api.New(api.Options{
		Database: db, Auth: authService, Origin: cfg.Origin, Version: version, Frontend: web.FS, Overview: monitor.Snapshot,
		Register: func(router chi.Router) {
			files.Routes(router)
			serviceHandler.Routes(router)
			terminalHandler.Routes(router)
			projectHandler.Routes(router)
			draftJobs.Routes(router)
			healthChecks.Routes(router)
			deploymentHandler.Routes(router)
			deploymentJobs.Routes(router)
			domainHandler.Routes(router)
			incidentStore.Routes(router)
			recoveryHandler.Routes(router)
			assistant.Routes(router)
		},
	})
	listeners := []applicationListener{{Address: cfg.Listen, Handler: handler}}
	if deployEnabled {
		listeners = append(listeners, applicationListener{Address: cfg.StaticListen, Handler: deploymentHandler.Static(cfg.Origin)})
	}
	if cfg.ProjectListen != "" {
		listeners = append(listeners, applicationListener{Address: cfg.ProjectListen, Handler: domainHandler.Gateway()})
	}
	return listeners, func() { stop(); draftJobs.Close(); provider.Close(); background.Wait() }, nil
}
