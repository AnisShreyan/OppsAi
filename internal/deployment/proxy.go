package deployment

import (
	"net"
	"net/http"
	"net/http/httputil"
	"slices"
	"strconv"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/platform"
)

func newWorkloadProxyTransport() *http.Transport {
	return &http.Transport{
		DisableKeepAlives:      true,
		ResponseHeaderTimeout:  15 * time.Second,
		MaxResponseHeaderBytes: 64 << 10,
	}
}

func allowedWorkloadPort(port int, running bool, excluded []string) bool {
	if !running || port < 1024 || port > 65535 {
		return false
	}
	text := strconv.Itoa(port)
	return !slices.ContainsFunc(excluded, func(listener string) bool {
		_, excludedPort, _ := net.SplitHostPort(listener)
		return excludedPort == text
	})
}

func serveWorkloadReverseProxy(w http.ResponseWriter, r *http.Request, transport *http.Transport, port int, forwardedProto string) {
	targetHost := "127.0.0.1:" + strconv.Itoa(port)
	proxy := httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(p *httputil.ProxyRequest) {
			p.Out.URL.Scheme = "http"
			p.Out.URL.Host = targetHost
			p.Out.Header.Del(platform.DomainProjectHeader)
			p.Out.Header.Del(platform.DomainProofHeader)
			p.Out.Header.Set("X-Forwarded-Host", p.In.Host)
			p.Out.Header.Set("X-Forwarded-Proto", forwardedProto)
		},
	}
	proxy.ServeHTTP(w, r)
}
