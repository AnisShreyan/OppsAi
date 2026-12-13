package monitoring

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/incidents"
	"github.com/AnisShreyan/OppsAi/internal/ssl"
)

func RunTLS(ctx context.Context, store incidents.Store, origins ...string) {
	targets := make(map[string]string)
	for _, origin := range origins {
		if parsed, err := url.Parse(origin); err == nil && parsed.Scheme == "https" && parsed.Host != "" {
			targets[parsed.Host] = origin
		}
	}
	if len(targets) == 0 {
		return
	}
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		probeTLS(ctx, store, targets)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func probeTLS(ctx context.Context, store incidents.Store, targets map[string]string) {
	now := time.Now()
	observations := make([]incidents.Observation, 0, len(targets))
	for host, origin := range targets {
		deadline, cancel := context.WithTimeout(ctx, 4*time.Second)
		cert, err := ssl.Probe(deadline, origin)
		cancel()
		if err != nil {
			continue
		}
		observation := incidents.Observation{
			Key: "tls/" + host, Title: "TLS certificate for " + host, Severity: "warning",
			Active: cert.ExpiresAt.Before(now.Add(21 * 24 * time.Hour)), Summary: "Certificate expires " + cert.ExpiresAt.Format("2006-01-02") + ".",
		}
		if cert.Invalid {
			observation.Severity = "critical"
			observation.Summary = "The HTTPS certificate failed verification using the system trust store."
			observation.Active = true
		} else if observation.Active {
			observation.Summary = fmt.Sprintf("Certificate expires in %d days.", int(cert.ExpiresAt.Sub(now)/(24*time.Hour)))
		}
		observations = append(observations, observation)
	}
	if err := store.Record(ctx, observations, now); err != nil && ctx.Err() == nil {
		slog.Error("could not persist certificate observations", "error", err)
	}
}
