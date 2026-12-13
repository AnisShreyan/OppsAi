//go:build linux

package agent

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/platform"
)

const caddyRoutes = "/config/apps/http/servers/oppsai/routes"
const maxCaddyRoutes = 64

var routeProof = regexp.MustCompile(`^[A-Z2-7]{26}$`)

type caddyProxy struct {
	client  *http.Client
	gateway string
	suffix  string
}

type caddyRoute struct {
	Match []struct {
		Host []string `json:"host"`
	} `json:"match"`
	Handle []struct {
		Handler   string `json:"handler"`
		Upstreams []struct {
			Dial string `json:"dial"`
		} `json:"upstreams"`
		Headers struct {
			Request struct {
				Set map[string][]string `json:"set"`
			} `json:"request"`
		} `json:"headers"`
	} `json:"handle"`
	Terminal bool `json:"terminal"`
}

func newCaddyProxy(cfg Config) (*caddyProxy, error) {
	if cfg.ProxySocket == "" && cfg.ProxyGateway == "" && cfg.ProxyDomainSuffix == "" {
		return nil, nil
	}
	host, port, err := net.SplitHostPort(cfg.ProxyGateway)
	number, numberErr := strconv.Atoi(port)
	if err != nil || numberErr != nil || number < 1024 || number > 65535 || host != "127.0.0.1" ||
		!filepath.IsAbs(cfg.ProxySocket) || filepath.Clean(cfg.ProxySocket) != cfg.ProxySocket ||
		!platform.ValidDomain(cfg.ProxyDomainSuffix) {
		return nil, errors.New("Caddy management requires a Unix socket, a loopback gateway, and a project domain suffix")
	}
	proxy, err := getIdentity(cfg.ProxyUser)
	if err != nil {
		return nil, err
	}
	transport := &http.Transport{
		DisableKeepAlives: true, MaxResponseHeaderBytes: 8 << 10,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			info, err := os.Lstat(cfg.ProxySocket)
			if err != nil || info.Mode()&os.ModeSocket == 0 || info.Mode().Perm()&0007 != 0 {
				return nil, ErrUnavailable
			}
			connection, err := (&net.Dialer{}).DialContext(ctx, "unix", cfg.ProxySocket)
			if err != nil {
				return nil, err
			}
			uid, err := peerUID(connection.(*net.UnixConn))
			if err != nil || uid != proxy.uid {
				_ = connection.Close()
				return nil, ErrForbidden
			}
			return connection, nil
		},
	}
	client := &http.Client{
		Transport: transport, Timeout: 8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return &caddyProxy{client: client, gateway: cfg.ProxyGateway, suffix: cfg.ProxyDomainSuffix}, nil
}

func (p *caddyProxy) serve(ctx context.Context, req platform.DomainRequest) response {
	if p == nil {
		return response{Error: "unavailable"}
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	route, err := p.apply(ctx, req)
	switch {
	case errors.Is(err, platform.ErrDomainConflict):
		return response{Error: "conflict"}
	case errors.Is(err, ErrForbidden):
		return response{Error: "forbidden"}
	case err != nil:
		return response{Error: "unavailable"}
	default:
		return response{Domain: &route}
	}
}

func (p *caddyProxy) route(id, host, proof string) (json.RawMessage, error) {
	return json.Marshal(map[string]any{
		"match": []any{map[string]any{"host": []string{host}}},
		"handle": []any{map[string]any{
			"handler":   "reverse_proxy",
			"upstreams": []any{map[string]any{"dial": p.gateway}},
			"headers": map[string]any{"request": map[string]any{"set": map[string][]string{
				platform.DomainProjectHeader: {id}, platform.DomainProofHeader: {proof},
			}}},
		}},
		"terminal": true,
	})
}

func (p *caddyProxy) managed(raw json.RawMessage) (string, platform.DomainRoute, bool) {
	var parsed caddyRoute
	if json.Unmarshal(raw, &parsed) != nil || len(parsed.Match) != 1 || len(parsed.Match[0].Host) != 1 ||
		len(parsed.Handle) != 1 {
		return "", platform.DomainRoute{}, false
	}
	host := parsed.Match[0].Host[0]
	headers := parsed.Handle[0].Headers.Request.Set
	ids, proofs := headers[platform.DomainProjectHeader], headers[platform.DomainProofHeader]
	if len(ids) != 1 || len(proofs) != 1 || !routeProof.MatchString(proofs[0]) ||
		!(platform.DomainRequest{Action: "configure", ID: ids[0], Host: host}).Valid() ||
		!strings.HasSuffix(host, "."+p.suffix) {
		return "", platform.DomainRoute{}, false
	}
	expected, err := p.route(ids[0], host, proofs[0])
	var a, b any
	if err != nil || json.Unmarshal(raw, &a) != nil || json.Unmarshal(expected, &b) != nil || !reflect.DeepEqual(a, b) {
		return "", platform.DomainRoute{}, false
	}
	return ids[0], platform.DomainRoute{Host: host, Proof: proofs[0]}, true
}

func (p *caddyProxy) apply(ctx context.Context, req platform.DomainRequest) (platform.DomainRoute, error) {
	var current platform.DomainRoute
	if req.Action == "configure" && !strings.HasSuffix(req.Host, "."+p.suffix) {
		return current, ErrForbidden
	}
	body, etag, err := p.request(ctx, http.MethodGet, "", nil)
	if err != nil || etag == "" {
		return current, ErrUnavailable
	}
	var routes []json.RawMessage
	if json.Unmarshal(body, &routes) != nil || routes == nil || len(routes) > maxCaddyRoutes {
		return current, ErrUnavailable
	}
	index := -1
	owners, domains := make(map[string]bool), make(map[string]bool)
	for i, raw := range routes {
		id, route, ok := p.managed(raw)
		if !ok || owners[id] || domains[route.Host] {
			return current, ErrUnavailable
		}
		owners[id], domains[route.Host] = true, true
		if id == req.ID {
			index, current = i, route
		} else if route.Host == req.Host {
			return current, platform.ErrDomainConflict
		}
	}
	switch req.Action {
	case "status", "capabilities":
		return current, nil
	case "remove":
		if index < 0 {
			return current, nil
		}
		routes = append(routes[:index], routes[index+1:]...)
		current = platform.DomainRoute{}
	case "configure":
		if current.Host == req.Host {
			return current, nil
		}
		if index < 0 && len(routes) >= maxCaddyRoutes {
			return current, platform.ErrDomainConflict
		}
		current = platform.DomainRoute{Host: req.Host, Proof: rand.Text()}
		entry, err := p.route(req.ID, req.Host, current.Proof)
		if err != nil {
			return current, err
		}
		if index < 0 {
			routes = append(routes, entry)
		} else {
			routes[index] = entry
		}
	}
	payload, err := json.Marshal(routes)
	if err != nil {
		return current, err
	}
	_, _, err = p.request(ctx, http.MethodPatch, etag, payload)
	return current, err
}

func (p *caddyProxy) request(ctx context.Context, method, etag string, body []byte) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, method, "http://localhost"+caddyRoutes, bytes.NewReader(body))
	if err != nil {
		return nil, "", err
	}
	if method == http.MethodPatch {
		req.Header.Set("If-Match", etag)
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := p.client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusPreconditionFailed {
		return nil, "", platform.ErrDomainConflict
	}
	if res.StatusCode != http.StatusOK {
		return nil, "", ErrUnavailable
	}
	const max = 128 << 10
	data, err := io.ReadAll(io.LimitReader(res.Body, max+1))
	if len(data) > max {
		return nil, "", ErrUnavailable
	}
	etag = res.Header.Get("Etag")
	if etag == "" {
		etag = res.Trailer.Get("Etag")
	}
	return data, etag, err
}
