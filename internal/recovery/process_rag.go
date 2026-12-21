package recovery

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/api"
	"github.com/AnisShreyan/OppsAi/internal/platform"
	"github.com/AnisShreyan/OppsAi/internal/rag"
	"github.com/AnisShreyan/OppsAi/internal/services"
)

var validProjectFolder = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

type ProcessTarget struct {
	Name        string   `json:"name"`
	Kind        string   `json:"kind"`
	Status      string   `json:"status"`
	PID         int      `json:"pid,omitempty"`
	Ports       []string `json:"ports,omitempty"`
	ProjectPath string   `json:"projectPath,omitempty"`
	Stack       string   `json:"stack,omitempty"`
	Manageable  bool     `json:"manageable"`
}

type ProcessCapabilities struct {
	ManageableSystemd bool   `json:"manageableSystemd"`
	CanStart          bool   `json:"canStart"`
	CanRestart        bool   `json:"canRestart"`
	CanCatalog        bool   `json:"canCatalog"`
	CanWorkerRepair   bool   `json:"canWorkerRepair"`
	CanWorkload       bool   `json:"canWorkload"`
	ProjectID         string `json:"projectId,omitempty"`
	ProjectRuntime    string `json:"projectRuntime,omitempty"`
}

type processRAGReport struct {
	rag.Result
	Capabilities ProcessCapabilities `json:"capabilities"`
	logEvidence  string
	logStatus    string
	repairIndex  int
	diagState    *platform.ServiceDiagnostic
}

func validProcessTarget(t *ProcessTarget) bool {
	t.Name = strings.TrimSpace(t.Name)
	t.Kind = strings.TrimSpace(t.Kind)
	t.Status = strings.TrimSpace(t.Status)
	t.ProjectPath = strings.TrimSpace(t.ProjectPath)
	t.Stack = strings.TrimSpace(t.Stack)
	if t.Name == "" || len(t.Name) > 200 || strings.ContainsAny(t.Name, "\x00\r\n") {
		return false
	}
	switch t.Kind {
	case "systemd", "docker", "podman", "process", "listener":
	default:
		return false
	}
	if len(t.Status) > 64 || len(t.Stack) > 128 || len(t.Ports) > 32 {
		return false
	}
	if t.ProjectPath != "" && !validProjectFolder.MatchString(t.ProjectPath) {
		return false
	}
	return true
}

func isPodmanWorkerUnit(target ProcessTarget) bool {
	return target.Kind == "systemd" &&
		(target.Name == "podman-restart.service" || target.Name == "oppsai-deploy-ready.service")
}

func (h *Handler) gatherProcessRAG(parent context.Context, target ProcessTarget, query string) processRAGReport {
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()

	var docs []rag.Document
	boosts := map[string]float64{
		"journal.log":            2.0,
		"workload-logs.log":      2.0,
		"repair-catalog.json":    2.1,
		"incidents.json":         1.9,
		"process-state.json":     1.8,
		"project-deployment.json": 1.7,
		"audit-events.json":      1.3,
		"host-inventory.json":    1.3,
	}
	caps := ProcessCapabilities{
		CanWorkerRepair: isPodmanWorkerUnit(target) && h.worker != nil,
	}
	var diagState *platform.ServiceDiagnostic
	logs, logStatus := "", "unavailable"

	if target.Kind == "systemd" && h.manager != nil && unitName.MatchString(target.Name) {
		if diag, err := h.manager.InspectService(ctx, target.Name); err == nil {
			diagState = &diag
			if diag.Manageable && diag.Kind == "systemd" {
				target.Manageable = true
				target.Status = diag.Status
				target.PID = diag.PID
				caps.ManageableSystemd = true
				caps.CanRestart = true
				if h.serviceManager != nil || diag.Status == "failed" {
					caps.CanStart = h.serviceManager != nil
				}
			}
		}
		if target.Manageable {
			caps.ManageableSystemd = true
			caps.CanRestart = true
			caps.CanStart = h.serviceManager != nil
		}
		if h.readLogs != nil && target.Manageable {
			if raw, err := h.readLogs(ctx, target.Name); err == nil {
				logs = services.RedactLogs(raw)
				if strings.TrimSpace(logs) != "" {
					logStatus = "retrieved"
					docs = append(docs, rag.Document{Path: "journal.log", Content: logs})
				} else {
					logStatus = "empty"
				}
			}
		}
	}

	if diagState != nil {
		if b, err := json.MarshalIndent(diagState, "", "  "); err == nil {
			docs = append(docs, rag.Document{Path: "process-state.json", Content: string(b)})
		}
	} else if b, err := json.MarshalIndent(target, "", "  "); err == nil {
		docs = append(docs, rag.Document{Path: "process-state.json", Content: string(b)})
	}

	repairIdx := 0
	if caps.ManageableSystemd {
		repairIdx = h.matchRepair(target.Name, logs)
		var matched []CatalogRepair
		for _, entry := range h.catalog {
			if entry.Unit == target.Name {
				matched = append(matched, entry)
			}
		}
		if len(matched) > 0 {
			if b, err := json.MarshalIndent(matched, "", "  "); err == nil {
				docs = append(docs, rag.Document{Path: "repair-catalog.json", Content: string(b)})
			}
		}
		caps.CanCatalog = repairIdx > 0
	}

	if h.db != nil {
		if target.ProjectPath != "" {
			var pid, pname, pruntime string
			if err := h.db.QueryRowContext(ctx, "SELECT id,name,runtime FROM projects WHERE path=?", target.ProjectPath).Scan(&pid, &pname, &pruntime); err == nil {
				caps.ProjectID = pid
				caps.ProjectRuntime = pruntime
				if h.worker != nil && pruntime != "static" && pruntime != "compose" {
					caps.CanWorkload = true
					if wl, err := h.worker.Workload(ctx, platform.WorkloadRequest{Action: "logs", ID: pid}); err == nil && strings.TrimSpace(wl.Logs) != "" {
						redacted := services.RedactLogs(wl.Logs)
						docs = append(docs, rag.Document{Path: "workload-logs.log", Content: redacted})
						if logs == "" {
							logs = redacted
							logStatus = "retrieved"
						}
					}
				}
				var checkPort int
				var checkPath string
				var checkStatus sql.NullInt64
				deployInfo := map[string]any{"projectId": pid, "name": pname, "runtime": pruntime}
				if err := h.db.QueryRowContext(ctx, "SELECT port,path,http_status FROM project_http_checks WHERE project_id=?", pid).Scan(&checkPort, &checkPath, &checkStatus); err == nil {
					deployInfo["healthCheck"] = map[string]any{"port": checkPort, "path": checkPath, "httpStatus": checkStatus.Int64}
				}
				var jobStatus, jobMessage string
				if err := h.db.QueryRowContext(ctx, "SELECT status,message FROM project_deployment_jobs WHERE project_id=? ORDER BY updated_at DESC LIMIT 1", pid).Scan(&jobStatus, &jobMessage); err == nil {
					deployInfo["latestDeployJob"] = map[string]any{"status": jobStatus, "message": jobMessage}
				}
				if b, err := json.MarshalIndent(deployInfo, "", "  "); err == nil {
					docs = append(docs, rag.Document{Path: "project-deployment.json", Content: string(b)})
				}
			}
		}

		// Pull matching active/recent incidents.
		if rows, err := h.db.QueryContext(ctx, `SELECT id,title,severity,summary,resolved_at FROM incidents
			WHERE fingerprint=? OR title LIKE ? OR summary LIKE ? ORDER BY last_seen DESC LIMIT 10`,
			"service/"+target.Name, "%"+target.Name+"%", "%"+target.Name+"%"); err == nil {
			var incList []map[string]any
			for rows.Next() {
				var id, title, sev, sum string
				var resolved sql.NullInt64
				if rows.Scan(&id, &title, &sev, &sum, &resolved) == nil {
					incList = append(incList, map[string]any{
						"id": id, "title": title, "severity": sev, "summary": sum, "active": !resolved.Valid,
					})
				}
			}
			_ = rows.Close()
			if len(incList) > 0 {
				if b, err := json.MarshalIndent(incList, "", "  "); err == nil {
					docs = append(docs, rag.Document{Path: "incidents.json", Content: string(b)})
				}
			}
		}

		// Pull matching audit entries.
		pattern := "%" + target.Name + "%"
		if target.ProjectPath != "" {
			pattern = "%" + target.ProjectPath + "%"
		}
		if rows, err := h.db.QueryContext(ctx, `SELECT action,target,outcome,occurred_at FROM audit
			WHERE target LIKE ? OR target LIKE ? ORDER BY id DESC LIMIT 15`, "%"+target.Name+"%", pattern); err == nil {
			var audits []map[string]any
			for rows.Next() {
				var act, tgt, out string
				var ts int64
				if rows.Scan(&act, &tgt, &out, &ts) == nil {
					audits = append(audits, map[string]any{
						"action": act, "target": tgt, "outcome": out, "at": time.Unix(ts, 0).UTC().Format(time.RFC3339),
					})
				}
			}
			_ = rows.Close()
			if len(audits) > 0 {
				if b, err := json.MarshalIndent(audits, "", "  "); err == nil {
					docs = append(docs, rag.Document{Path: "audit-events.json", Content: string(b)})
				}
			}
		}
	}

	if h.inventory != nil {
		if items, err := h.inventory(ctx); err == nil && len(items) > 0 {
			var related []platform.InventoryItem
			for _, item := range items {
				if item.Name == target.Name || (target.ProjectPath != "" && item.ProjectPath == target.ProjectPath) || sharesPort(item.Ports, target.Ports) {
					related = append(related, item)
				}
			}
			if len(related) > 0 {
				if b, err := json.MarshalIndent(related, "", "  "); err == nil {
					docs = append(docs, rag.Document{Path: "host-inventory.json", Content: string(b)})
				}
			}
		}
	}

	effectiveQuery := strings.TrimSpace(query)
	if h.projectRAG != nil && target.ProjectPath != "" {
		if pChunks, err := h.projectRAG(ctx, target.ProjectPath, effectiveQuery); err == nil {
			for _, ch := range pChunks {
				p := "project:" + ch.Path
				boosts[p] = 1.4
				docs = append(docs, rag.Document{Path: p, Content: ch.Snippet})
			}
		}
	}

	if effectiveQuery == "" {
		effectiveQuery = target.Name + " " + target.Status + " error fail crash exit permission port timeout"
	}
	res := rag.Retrieve(ctx, docs, effectiveQuery, rag.RetrieveOptions{
		Limit:            12,
		MaxBytes:         36 << 10,
		PriorityBoost:    boosts,
		EmbeddingAddress: h.embeddingAddress,
		EmbeddingModel:   h.embeddingModel,
	})
	res.Query = strings.TrimSpace(query)
	return processRAGReport{
		Result:       res,
		Capabilities: caps,
		logEvidence:  tailBoundedLogs(logs, 12000),
		logStatus:    logStatus,
		repairIndex:  repairIdx,
		diagState:    diagState,
	}
}

func sharesPort(a, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	for _, x := range a {
		for _, y := range b {
			if x != "" && x == y {
				return true
			}
		}
	}
	return false
}

func tailBoundedLogs(logs string, maxRunes int) string {
	runes := []rune(strings.TrimSpace(logs))
	if len(runes) > maxRunes {
		return string(runes[len(runes)-maxRunes:])
	}
	return string(runes)
}

func (h *Handler) processRAGHandler(w http.ResponseWriter, r *http.Request) {
	if h.sessionID == nil {
		api.Error(w, http.StatusNotImplemented, "service recovery is unavailable")
		return
	}
	if session, err := h.sessionID(r); err != nil || session == "" {
		api.Error(w, http.StatusUnauthorized, "an active session is required")
		return
	}
	q := r.URL.Query()
	pid, _ := strconv.Atoi(q.Get("pid"))
	var ports []string
	if rawPorts := strings.TrimSpace(q.Get("ports")); rawPorts != "" {
		for _, p := range strings.Split(rawPorts, ",") {
			if p = strings.TrimSpace(p); p != "" {
				ports = append(ports, p)
			}
		}
	}
	target := ProcessTarget{
		Name:        q.Get("name"),
		Kind:        q.Get("kind"),
		Status:      q.Get("status"),
		PID:         pid,
		Ports:       ports,
		ProjectPath: q.Get("projectPath"),
		Manageable:  q.Get("manageable") == "true",
	}
	if !validProcessTarget(&target) {
		api.Error(w, http.StatusBadRequest, "invalid process query parameters")
		return
	}
	search := strings.TrimSpace(q.Get("q"))
	if len(search) > 512 {
		api.Error(w, http.StatusBadRequest, "search query exceeds 512 bytes")
		return
	}
	report := h.gatherProcessRAG(r.Context(), target, search)
	api.JSON(w, http.StatusOK, report)
}
