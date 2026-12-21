package deployment

import (
	"errors"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"slices"
	"strconv"
	"strings"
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
	proxyWorkload(w, r, transport, port, forwardedProto, "", false)
}

func proxyWorkload(w http.ResponseWriter, r *http.Request, transport *http.Transport, port int, forwardedProto, prefix string, shared bool) {
	targetHost := "127.0.0.1:" + strconv.Itoa(port)
	proxy := httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(p *httputil.ProxyRequest) {
			p.Out.URL.Scheme = "http"
			p.Out.URL.Host = targetHost
			if shared {
				p.Out.Header.Del("Cookie")
				p.Out.Header.Del("Authorization")
				p.Out.Header.Del("Proxy-Authorization")
				p.Out.Header.Del("X-CSRF-Token")
			}
			p.Out.Header.Del(platform.DomainProjectHeader)
			p.Out.Header.Del(platform.DomainProofHeader)
			p.Out.Header.Set("X-Forwarded-Host", p.In.Host)
			p.Out.Header.Set("X-Forwarded-Proto", forwardedProto)
			p.Out.Header.Del("X-Forwarded-Prefix")
			if prefix != "" {
				p.Out.Header.Set("X-Forwarded-Prefix", prefix)
			}
		},
	}
	if prefix != "" || shared {
		proxy.ModifyResponse = func(response *http.Response) error {
			location, err := url.Parse(response.Header.Get("Location"))
			if err == nil && location.Host == "" && location.Scheme == "" && strings.HasPrefix(location.Path, "/") {
				location.Path = prefix + location.Path
				location.RawPath = ""
				response.Header.Set("Location", location.String())
			}
			if shared {
				if response.StatusCode == http.StatusSwitchingProtocols {
					return errors.New("project upgrades are disabled on shared hosting")
				}
				// Only ordinary content and redirects may cross the shared-origin
				// proxy. In particular, applications cannot set dashboard cookies,
				// clear browser state, or issue internal Nginx redirects.
				for name := range response.Header {
					switch strings.ToLower(name) {
					case "content-type", "content-length", "content-encoding", "content-range", "accept-ranges", "location":
					default:
						response.Header.Del(name)
					}
				}
			}
			// Constrain service workers to their default project path scope.
			response.Header.Del("Service-Worker-Allowed")
			return nil
		}
	}
	proxy.ServeHTTP(w, r)
}
