package ai

import (
	"context"
	"errors"
)

func (c *Codex) Structured(ctx context.Context, prompt string, schema map[string]any) (string, error) {
	var final string
	if err := c.turn(ctx, prompt, "", schema, &final, true, func(Event) error { return nil }); err != nil {
		return "", err
	}
	if len(final) == 0 || len(final) > 4096 {
		return "", errors.New("missing or oversized structured assistant response")
	}
	return final, nil
}

func (c *Codex) ProjectDraft(ctx context.Context, prompt string, schema map[string]any) (string, error) {
	var final string
	if err := c.turn(ctx, prompt, "", schema, &final, false, func(Event) error { return nil }); err != nil {
		return "", err
	}
	if len(final) == 0 || len(final) > 128<<10 {
		return "", errors.New("missing or oversized project draft")
	}
	return final, nil
}
