package ssl

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/url"
	"time"
)

type Certificate struct {
	ExpiresAt time.Time
	Invalid   bool
}

func Probe(ctx context.Context, origin string) (Certificate, error) {
	return probe(ctx, origin, nil)
}

func probe(ctx context.Context, origin string, roots *x509.CertPool) (Certificate, error) {
	endpoint, err := url.Parse(origin)
	if err != nil || endpoint.Scheme != "https" || endpoint.Hostname() == "" || endpoint.User != nil {
		return Certificate{}, errors.New("expected an HTTPS origin")
	}
	port := endpoint.Port()
	if port == "" {
		port = "443"
	}
	client := tls.Dialer{Config: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots, ServerName: endpoint.Hostname()}}
	connection, err := client.DialContext(ctx, "tcp", net.JoinHostPort(endpoint.Hostname(), port))
	if err != nil {
		var verification *tls.CertificateVerificationError
		if errors.As(err, &verification) {
			status := Certificate{Invalid: true}
			if len(verification.UnverifiedCertificates) > 0 {
				status.ExpiresAt = verification.UnverifiedCertificates[0].NotAfter
			}
			return status, nil
		}
		return Certificate{}, err
	}
	defer connection.Close()
	state := connection.(*tls.Conn).ConnectionState()
	if len(state.PeerCertificates) == 0 {
		return Certificate{}, errors.New("TLS endpoint returned no certificate")
	}
	return Certificate{ExpiresAt: state.PeerCertificates[0].NotAfter}, nil
}
