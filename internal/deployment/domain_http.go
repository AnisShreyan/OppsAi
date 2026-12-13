package deployment

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/api"
	"github.com/AnisShreyan/OppsAi/internal/platform"
	"github.com/go-chi/chi/v5"
)

type DomainHandler struct {
	Deployment        Handler
	Manager           platform.DomainManager
	Suffix            string
	Ingress           []string
	ExcludedListeners []string
}

type domainStatus struct {
	Host      string     `json:"host,omitempty"`
	Proxy     string     `json:"proxy"`
	Status    string     `json:"status"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
}

func (h DomainHandler) configured() bool {
	return h.Manager != nil && platform.ValidDomain(h.Suffix) && len(h.Ingress) != 0
}

func (h DomainHandler) Available(ctx context.Context) bool {
	if !h.configured() {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	_, err := h.Manager.Domain(ctx, platform.DomainRequest{Action: "capabilities"})
	return err == nil
}

func (h DomainHandler) Routes(router chi.Router) {
	router.Get("/projects/{id}/domain", h.handle)
	router.Put("/projects/{id}/domain", h.handle)
	router.Delete("/projects/{id}/domain", h.handle)
}

func (h DomainHandler) allowed(host string) bool {
	return platform.ValidDomain(host) && strings.HasSuffix(host, "."+h.Suffix)
}

func (h DomainHandler) handle(w http.ResponseWriter, r *http.Request) {
	id, _, runtime, err := h.Deployment.lookupProject(r)
	if err != nil {
		deploymentError(w, err)
		return
	}
	if !h.configured() {
		api.Error(w, http.StatusServiceUnavailable, "project domains require a configured Caddy server and ingress addresses")
		return
	}
	request := platform.DomainRequest{Action: "status", ID: id}
	switch r.Method {
	case http.MethodPut:
		var input struct{ Host string }
		if !api.Decode(w, r, &input) {
			return
		}
		input.Host = strings.ToLower(strings.TrimSpace(input.Host))
		if !h.allowed(input.Host) {
			api.Error(w, http.StatusBadRequest, "use a hostname under the configured project domain suffix")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
		defer cancel()
		if _, err := h.resolve(ctx, input.Host); err != nil {
			api.Error(w, http.StatusUnprocessableEntity, "the hostname must resolve only to configured ingress addresses")
			return
		}
		if !h.ready(ctx, id, runtime) {
			api.Error(w, http.StatusConflict, "deploy a healthy release before configuring the domain")
			return
		}
		request.Action, request.Host = "configure", input.Host
	case http.MethodDelete:
		request.Action = "remove"
	}
	route, err := h.Manager.Domain(r.Context(), request)
	if request.Action != "status" {
		outcome := "success"
		if err != nil {
			outcome = "failed"
		}
		h.Deployment.record(r, "deployment.domain."+request.Action, id, outcome)
	}
	if err != nil {
		if errors.Is(err, platform.ErrDomainConflict) {
			api.Error(w, http.StatusConflict, err.Error())
		} else {
			api.Error(w, http.StatusServiceUnavailable, "the managed Caddy route list is unavailable")
		}
		return
	}
	if request.Action == "remove" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	status := domainStatus{Host: route.Host, Proxy: "caddy", Status: "unconfigured"}
	if h.allowed(route.Host) {
		status.Status = "pending"
		ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
		defer cancel()
		if addresses, err := h.resolve(ctx, route.Host); err == nil {
			status.ExpiresAt = verifyDomain(ctx, route, addresses)
			if status.ExpiresAt != nil {
				status.Status = "verified"
			}
		} else {
			status.Status = "dns-unverified"
		}
	}
	api.JSON(w, http.StatusOK, status)
}

func (h DomainHandler) resolve(ctx context.Context, host string) ([]string, error) {
	// Use an absolute name so local DNS search domains cannot substitute a host.
	addresses, err := net.DefaultResolver.LookupIPAddr(ctx, host+".")
	if err != nil || len(addresses) == 0 || len(addresses) > 8 {
		return nil, errors.New("hostname has no usable ingress addresses")
	}
	result := make([]string, 0, len(addresses))
	for _, address := range addresses {
		if !slices.ContainsFunc(h.Ingress, func(allowed string) bool { return address.IP.Equal(net.ParseIP(allowed)) }) {
			return nil, errors.New("hostname points outside configured ingress")
		}
		result = append(result, address.IP.String())
	}
	return result, nil
}

func verifyDomain(ctx context.Context, route platform.DomainRoute, addresses []string) *time.Time {
	var earliest time.Time
	for _, address := range addresses {
		expiry := verifyIngress(ctx, route, address)
		if expiry.IsZero() {
			return nil
		}
		if earliest.IsZero() || expiry.Before(earliest) {
			earliest = expiry
		}
	}
	return &earliest
}

func verifyIngress(ctx context.Context, route platform.DomainRoute, address string) time.Time {
	client := http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, DisableKeepAlives: true,
			MaxResponseHeaderBytes: 8 << 10,
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(address, "443"))
			},
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+route.Host+platform.DomainProofPath, nil)
	if err != nil {
		return time.Time{}
	}
	res, err := client.Do(req)
	if err != nil {
		return time.Time{}
	}
	defer res.Body.Close()
	proof, err := io.ReadAll(io.LimitReader(res.Body, 128))
	if err != nil || res.StatusCode != http.StatusOK || res.TLS == nil ||
		len(res.TLS.VerifiedChains) == 0 || subtle.ConstantTimeCompare(proof, []byte(route.Proof)) != 1 {
		return time.Time{}
	}
	return res.TLS.PeerCertificates[0].NotAfter
}

func (h DomainHandler) ready(ctx context.Context, id, runtime string) bool {
	if runtime == "static" {
		dir := h.Deployment.projectDirectory(id)
		current, err := loadState(dir)
		return err == nil && current.Active != "" && validateRelease(filepath.Join(dir, "releases", current.Active)) == nil
	}
	if h.Deployment.Workloads == nil {
		return false
	}
	result, err := h.Deployment.Workloads.Workload(ctx, platform.WorkloadRequest{Action: "status", ID: id})
	return err == nil && result.Running && result.Verified
}

// Gateway serves only the project selected by the protected Caddy route.
func (h DomainHandler) Gateway() http.Handler {
	lookupSlots := make(chan struct{}, 8)
	transport := &http.Transport{DisableKeepAlives: true, ResponseHeaderTimeout: 15 * time.Second, MaxResponseHeaderBytes: 64 << 10}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(platform.DomainProjectHeader)
		if !projectIDPattern.MatchString(id) || !h.allowed(strings.ToLower(r.Host)) {
			http.NotFound(w, r)
			return
		}
		proofPath := r.URL.Path == platform.DomainProofPath
		var runtime string
		var result platform.WorkloadResult
		var ready bool
		err := func() error {
			select {
			case lookupSlots <- struct{}{}:
				defer func() { <-lookupSlots }()
			default:
				return platform.ErrWorkloadBusy
			}
			ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			defer cancel()
			if err := h.Deployment.DB.QueryRowContext(ctx, "SELECT runtime FROM projects WHERE id=?", id).Scan(&runtime); err != nil {
				return err
			}
			if proofPath {
				ready = h.ready(ctx, id, runtime)
			} else if runtime != "static" && h.Deployment.Workloads != nil {
				var err error
				result, err = h.Deployment.Workloads.Workload(ctx, platform.WorkloadRequest{Action: "endpoint", ID: id})
				return err
			}
			return nil
		}()
		if err != nil {
			http.Error(w, "project unavailable", http.StatusServiceUnavailable)
			return
		}
		if proofPath {
			proof := r.Header.Get(platform.DomainProofHeader)
			if !ready || len(proof) != 26 || r.Method != http.MethodGet {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = io.WriteString(w, proof)
			return
		}
		if runtime == "static" {
			if encodedSeparator(r.URL.RawPath) {
				http.NotFound(w, r)
				return
			}
			h.Deployment.serveStatic(w, r, id, strings.TrimPrefix(r.URL.Path, "/"), true)
			return
		}
		port := strconv.Itoa(result.Port)
		if !result.Running || result.Port < 1024 || result.Port > 65535 ||
			slices.ContainsFunc(h.ExcludedListeners, func(listener string) bool {
				_, excluded, _ := net.SplitHostPort(listener)
				return excluded == port
			}) {
			http.Error(w, "project unavailable", http.StatusServiceUnavailable)
			return
		}
		proxy := httputil.ReverseProxy{
			Transport: transport,
			Rewrite: func(p *httputil.ProxyRequest) {
				p.Out.URL.Scheme = "http"
				p.Out.URL.Host = "127.0.0.1:" + port
				p.Out.Header.Del(platform.DomainProjectHeader)
				p.Out.Header.Del(platform.DomainProofHeader)
				p.Out.Header.Set("X-Forwarded-Host", p.In.Host)
				p.Out.Header.Set("X-Forwarded-Proto", "https")
			},
		}
		proxy.ServeHTTP(w, r)
	})
}
