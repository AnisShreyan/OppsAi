package ai

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
)

func (c *Codex) Structured(ctx context.Context, prompt string, schema map[string]any) (string, error) {
	return c.StructuredWithModel(ctx, prompt, schema, "", "")
}

func (c *Codex) StructuredWithModel(ctx context.Context, prompt string, schema map[string]any, model, effort string) (string, error) {
	var final string
	if err := c.turn(ctx, prompt, "", model, effort, schema, &final, true, func(Event) error { return nil }); err != nil {
		return "", err
	}
	if len(final) == 0 || len(final) > 4096 {
		return "", errors.New("missing or oversized structured assistant response")
	}
	return final, nil
}

func (c *Codex) ProjectDraft(ctx context.Context, prompt string, schema map[string]any) (string, error) {
	var final string
	if err := c.turn(ctx, prompt, "", "", "", schema, &final, false, func(Event) error { return nil }); err != nil {
		return "", err
	}
	if len(final) == 0 || len(final) > 256<<10 {
		return "", errors.New("missing or oversized project draft")
	}
	return final, nil
}

func (c *Codex) ProjectBuild(ctx context.Context, prompt string, schema map[string]any, model, effort string) (string, *TokenUsage, error) {
	var final string
	var usage *TokenUsage
	if err := c.turn(ctx, prompt, "", model, effort, schema, &final, false, func(event Event) error {
		if event.Type == "usage" && event.Usage != nil {
			copyUsage := *event.Usage
			usage = &copyUsage
		}
		return nil
	}); err != nil {
		// The turn implementation constructs sanitized errors; it never returns
		// Codex's raw error payload, prompt or credentials.
		slog.Warn("Codex project build failed", "status", BuildErrorStatus(err))
		return "", nil, err
	}
	if len(final) == 0 || len(final) > 256<<10 {
		err := errors.New("missing or oversized project build proposal")
		slog.Warn("Codex project build failed", "error", err, "response_bytes", len(final))
		return "", usage, err
	}
	return final, usage, nil
}

// BuildErrorStatus maps Codex turn errors to accurate client/gateway HTTP codes.
func BuildErrorStatus(err error) int {
	switch {
	case errors.Is(err, errBusy):
		return http.StatusConflict
	case errors.Is(err, errDisconnected), errors.Is(err, errUnavailable):
		return http.StatusServiceUnavailable
	case errors.Is(err, context.DeadlineExceeded):
		return http.StatusRequestTimeout
	case errors.Is(err, context.Canceled):
		return http.StatusConflict
	case errors.Is(err, errProvider):
		return http.StatusBadGateway
	default:
		return http.StatusUnprocessableEntity
	}
}
