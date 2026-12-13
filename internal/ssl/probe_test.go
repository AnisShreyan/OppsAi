package ssl

import (
	"context"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestProbeVerifiesCertificate(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	pool := x509.NewCertPool()
	pool.AddCert(server.Certificate())
	valid, err := probe(ctx, server.URL, pool)
	if err != nil || valid.Invalid || !valid.ExpiresAt.Equal(server.Certificate().NotAfter) {
		t.Fatalf("certificate probe = %+v, %v", valid, err)
	}
	invalid, err := probe(ctx, server.URL, x509.NewCertPool())
	if err != nil || !invalid.Invalid {
		t.Fatalf("invalid certificate probe = %+v, %v", invalid, err)
	}
}
