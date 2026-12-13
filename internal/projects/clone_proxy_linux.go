//go:build linux

package projects

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"time"
)

const maxGitTraffic = 32 << 20

type cloneProxy struct {
	authority string
	address   string
	auth      string
	deadline  time.Time
	ctx       context.Context
	traffic   atomic.Int64
}

func startCloneProxy(ctx context.Context, host, token string) (*net.TCPListener, *http.Server, error) {
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", host)
	if err != nil || len(addresses) == 0 {
		return nil, nil, errRepository
	}
	for _, address := range addresses {
		if !publicIPv4(address) {
			return nil, nil, errRepository
		}
	}

	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return nil, nil, err
	}
	deadline, _ := ctx.Deadline()
	handler := &cloneProxy{
		authority: net.JoinHostPort(host, "443"),
		address:   netip.AddrPortFrom(addresses[0], 443).String(),
		auth:      "Basic " + base64.StdEncoding.EncodeToString([]byte("oppsai:"+token)),
		deadline:  deadline,
		ctx:       ctx,
	}
	server := &http.Server{
		Handler: handler, ReadHeaderTimeout: 3 * time.Second, MaxHeaderBytes: 4096,
		ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 3 * time.Second,
	}
	go func() { _ = server.Serve(listener) }()
	return listener, server, nil
}

func (p *cloneProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodConnect || !strings.EqualFold(r.Host, p.authority) ||
		subtle.ConstantTimeCompare([]byte(r.Header.Get("Proxy-Authorization")), []byte(p.auth)) != 1 {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	dialer := net.Dialer{Timeout: 5 * time.Second}
	upstream, err := dialer.DialContext(p.ctx, "tcp4", p.address)
	if err != nil {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	defer upstream.Close()

	client, proxySide, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	defer client.Close()
	_ = client.SetDeadline(p.deadline)
	_ = upstream.SetDeadline(p.deadline)
	stop := context.AfterFunc(p.ctx, func() {
		_ = client.Close()
		_ = upstream.Close()
	})
	defer stop()
	if _, err := proxySide.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		return
	}
	if err := proxySide.Flush(); err != nil {
		return
	}

	done := make(chan struct{}, 1)
	go func() {
		_, _ = io.Copy(limitedTunnel{upstream, &p.traffic}, proxySide.Reader)
		_ = client.Close()
		_ = upstream.Close()
		done <- struct{}{}
	}()
	_, _ = io.Copy(limitedTunnel{client, &p.traffic}, upstream)
	_ = upstream.Close()
	_ = client.Close()
	<-done
}

type limitedTunnel struct {
	io.Writer
	total *atomic.Int64
}

func (w limitedTunnel) Write(data []byte) (int, error) {
	if w.total.Add(int64(len(data))) > maxGitTraffic {
		return 0, errors.New("Git transfer limit exceeded")
	}
	return w.Writer.Write(data)
}
