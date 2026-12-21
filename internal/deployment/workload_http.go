package deployment

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/api"
	"github.com/AnisShreyan/OppsAi/internal/platform"
	"github.com/go-chi/chi/v5"
)

type operations struct {
	mu     sync.Mutex
	active map[string]context.CancelFunc
}

func (o *operations) begin(ctx context.Context, id string) (context.Context, func(), bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.active[id] != nil {
		return nil, nil, false
	}
	if o.active == nil {
		o.active = make(map[string]context.CancelFunc)
	}
	work, cancel := context.WithTimeout(ctx, 5*time.Minute+5*time.Second)
	o.active[id] = cancel
	return work, func() {
		cancel()
		o.mu.Lock()
		defer o.mu.Unlock()
		delete(o.active, id)
	}, true
}

func (o *operations) cancel(id string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if cancel := o.active[id]; cancel != nil {
		cancel()
		return true
	}
	return false
}

func (h Handler) WorkloadAvailable(ctx context.Context) bool {
	if h.Workloads == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	_, err := h.Workloads.Workload(ctx, platform.WorkloadRequest{Action: "capabilities"})
	return err == nil
}

func (h Handler) lookupProject(r *http.Request) (id, folder, runtime string, err error) {
	id = chi.URLParam(r, "id")
	if !projectIDPattern.MatchString(id) {
		err = sql.ErrNoRows
		return
	}
	err = h.DB.QueryRowContext(r.Context(), "SELECT path,runtime FROM projects WHERE id=?", id).Scan(&folder, &runtime)
	if err == nil && !projectPath.MatchString(folder) {
		err = sql.ErrNoRows
	}
	return
}

func loadConfiguration(ctx context.Context, db *sql.DB, id string) (platform.WorkloadConfig, map[string]string, error) {
	var configuration platform.WorkloadConfig
	environment := make(map[string]string)
	var config, env string
	err := db.QueryRowContext(ctx, "SELECT configuration,environment FROM project_deployment_config WHERE project_id=?", id).Scan(&config, &env)
	if errors.Is(err, sql.ErrNoRows) {
		return configuration, environment, nil
	}
	if err != nil {
		return configuration, nil, err
	}
	err = errors.Join(json.Unmarshal([]byte(config), &configuration), json.Unmarshal([]byte(env), &environment))
	return configuration, environment, err
}

func suggestedConfig(config platform.WorkloadConfig, runtime string) platform.WorkloadConfig {
	if config.Runtime != "" {
		return config
	}
	config = platform.WorkloadConfig{Runtime: runtime, Port: 8080, HealthPath: "/"}
	if !config.Valid() {
		config.Runtime = ""
	}
	return config
}

func (h Handler) configuration(w http.ResponseWriter, r *http.Request) {
	id, _, runtime, err := h.lookupProject(r)
	if err != nil {
		deploymentError(w, err)
		return
	}
	if r.Method == http.MethodGet {
		config, _, err := loadConfiguration(r.Context(), h.DB, id)
		if err != nil {
			workloadError(w, err)
			return
		}
		api.JSON(w, http.StatusOK, suggestedConfig(config, runtime))
		return
	}
	var config platform.WorkloadConfig
	if !api.Decode(w, r, &config) {
		return
	}
	if runtime == "static" || runtime == "compose" || !config.Valid() {
		workloadError(w, platform.ErrWorkloadInvalid)
		return
	}
	value, err := json.Marshal(config)
	if err == nil {
		_, err = h.DB.ExecContext(r.Context(), `INSERT INTO project_deployment_config(project_id,configuration) VALUES(?,?)
			ON CONFLICT(project_id) DO UPDATE SET configuration=excluded.configuration`, id, string(value))
	}
	if err != nil {
		workloadError(w, err)
		return
	}
	h.record(r, "deployment.configure", id, "success")
	api.JSON(w, http.StatusOK, config)
}

func (h Handler) environment(w http.ResponseWriter, r *http.Request) {
	id, _, runtime, err := h.lookupProject(r)
	if err != nil {
		deploymentError(w, err)
		return
	}
	var vars map[string]string
	if r.Method == http.MethodGet {
		_, vars, err = loadConfiguration(r.Context(), h.DB, id)
	} else {
		var input struct {
			Set    map[string]string `json:"set"`
			Remove []string          `json:"remove"`
		}
		if !api.Decode(w, r, &input) {
			return
		}
		if runtime == "static" || runtime == "compose" || !platform.ValidEnvironment(input.Set) || len(input.Remove) > 48 {
			workloadError(w, platform.ErrWorkloadInvalid)
			return
		}
		vars, err = h.updateEnvironment(r.Context(), id, input.Set, input.Remove)
		if err == nil {
			h.record(r, "deployment.environment", id, "success")
		}
	}
	if err != nil {
		workloadError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	names := make([]string, 0, len(vars))
	for key := range vars {
		names = append(names, key)
	}
	slices.Sort(names)
	api.JSON(w, http.StatusOK, map[string][]string{"names": names})
}

func (h Handler) updateEnvironment(ctx context.Context, id string, set map[string]string, remove []string) (map[string]string, error) {
	tx, err := h.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var data string
	err = tx.QueryRowContext(ctx, "SELECT environment FROM project_deployment_config WHERE project_id=?", id).Scan(&data)
	vars := make(map[string]string)
	switch {
	case err == nil:
		if err := json.Unmarshal([]byte(data), &vars); err != nil {
			return nil, err
		}
	case !errors.Is(err, sql.ErrNoRows):
		return nil, err
	}
	for _, key := range remove {
		if !platform.ValidEnvironment(map[string]string{key: ""}) {
			return nil, platform.ErrWorkloadInvalid
		}
		delete(vars, key)
	}
	for key, value := range set {
		vars[key] = value
	}
	if !platform.ValidEnvironment(vars) {
		return nil, platform.ErrWorkloadInvalid
	}
	value, err := json.Marshal(vars)
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO project_deployment_config(project_id,environment) VALUES(?,?)
		ON CONFLICT(project_id) DO UPDATE SET environment=excluded.environment`, id, string(value))
	if err != nil {
		return nil, err
	}
	return vars, tx.Commit()
}

func (h Handler) workload(w http.ResponseWriter, r *http.Request, id, folder, runtime, action string) {
	if runtime == "compose" {
		workloadError(w, platform.ErrWorkloadInvalid)
		return
	}
	if h.Workloads == nil {
		api.Error(w, http.StatusServiceUnavailable, "managed workloads require a configured Linux agent and rootless Podman")
		return
	}
	request := platform.WorkloadRequest{Action: action, ID: id}
	if action == "deploy" {
		config, vars, err := loadConfiguration(r.Context(), h.DB, id)
		if err != nil {
			workloadError(w, err)
			return
		}
		config = suggestedConfig(config, runtime)
		request.Folder, request.Config, request.Environment = folder, &config, vars
	}
	if !request.Valid() {
		workloadError(w, platform.ErrWorkloadInvalid)
		return
	}
	ctx := r.Context()
	if action != "status" && action != "logs" {
		var finish func()
		var ok bool
		ctx, finish, ok = h.operations.begin(ctx, id)
		if !ok {
			workloadError(w, platform.ErrWorkloadBusy)
			return
		}
		defer finish()
	}
	result, err := h.Workloads.Workload(ctx, request)
	if action != "status" && action != "logs" {
		outcome := "success"
		switch {
		case err != nil && errors.Is(ctx.Err(), context.Canceled):
			outcome, err = "canceled", context.Canceled
		case err != nil:
			outcome = "failed"
		}
		h.record(r, "deployment."+action, id, outcome)
	}
	if err != nil {
		workloadError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if action == "logs" {
		api.JSON(w, http.StatusOK, map[string]string{"logs": result.Logs})
		return
	}
	type workloadResponse struct {
		platform.WorkloadResult
		URL string `json:"url,omitempty"`
	}
	var liveURL string
	if result.Verified && allowedWorkloadPort(result.Port, result.Running, h.ExcludedListeners) {
		liveURL = h.workloadLiveURL(id, result.Port)
	}
	api.JSON(w, http.StatusOK, workloadResponse{WorkloadResult: result, URL: liveURL})
}

// RunWorkloadAction executes a typed workload action and returns its live URL when running.
func (h Handler) RunWorkloadAction(ctx context.Context, id, folder, runtime, action string) (platform.WorkloadResult, string, error) {
	if runtime == "static" || runtime == "compose" {
		return platform.WorkloadResult{}, "", platform.ErrWorkloadInvalid
	}
	if h.Workloads == nil {
		return platform.WorkloadResult{}, "", errors.New("workload manager unavailable")
	}
	req := platform.WorkloadRequest{Action: action, ID: id}
	if action == "deploy" {
		cfg, vars, err := loadConfiguration(ctx, h.DB, id)
		if err != nil {
			return platform.WorkloadResult{}, "", err
		}
		cfg = suggestedConfig(cfg, runtime)
		req.Folder, req.Config, req.Environment = folder, &cfg, vars
	}
	if !req.Valid() {
		return platform.WorkloadResult{}, "", platform.ErrWorkloadInvalid
	}
	opCtx, finish, ok := h.operations.begin(ctx, id)
	if !ok {
		return platform.WorkloadResult{}, "", platform.ErrWorkloadBusy
	}
	defer finish()
	result, err := h.Workloads.Workload(opCtx, req)
	if err != nil {
		return platform.WorkloadResult{}, "", err
	}
	var liveURL string
	if result.Running && result.Port > 0 {
		liveURL = h.workloadLiveURL(id, result.Port)
	}
	return result, liveURL, nil
}

func (h Handler) workloadLogs(w http.ResponseWriter, r *http.Request) {
	id, folder, runtime, err := h.lookupProject(r)
	if err != nil {
		deploymentError(w, err)
		return
	}
	if runtime == "static" {
		api.Error(w, http.StatusNotImplemented, "static snapshots have no application logs")
		return
	}
	h.workload(w, r, id, folder, runtime, "logs")
}

func (h Handler) cancelOperation(w http.ResponseWriter, r *http.Request) {
	id, _, _, err := h.lookupProject(r)
	if err != nil {
		deploymentError(w, err)
		return
	}
	if !h.operations.cancel(id) {
		workloadError(w, platform.ErrWorkloadState)
		return
	}
	h.record(r, "deployment.cancel", id, "requested")
	w.WriteHeader(http.StatusAccepted)
}

func (h Handler) record(r *http.Request, action, id, outcome string) {
	if h.Audit.DB != nil {
		h.Audit.Record(r, action, id, outcome)
	}
}

func workloadError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, platform.ErrWorkloadInvalid):
		api.Error(w, http.StatusBadRequest, "check the runtime, container port, HTTP path, environment, and required project files")
	case errors.Is(err, platform.ErrWorkloadBusy), errors.Is(err, platform.ErrWorkloadState):
		api.Error(w, http.StatusConflict, err.Error())
	case errors.Is(err, context.Canceled):
		api.Error(w, http.StatusConflict, "project operation canceled")
	case errors.Is(err, platform.ErrWorkloadHealth):
		api.Error(w, http.StatusUnprocessableEntity, err.Error())
	default:
		api.Error(w, http.StatusServiceUnavailable, "project operation failed or the Linux workload manager is unavailable")
	}
}
