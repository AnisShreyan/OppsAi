package ai

import (
	"context"
	"errors"
)

func (c *Codex) Structured(ctx context.Context, prompt string, schema map[string]any) (string, error) {
	var final string
	if err := c.turn(ctx, prompt, "", "", "", schema, &final, true, func(Event) error { return nil }); err != nil {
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
	if len(final) == 0 || len(final) > 128<<10 {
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
		return "", nil, err
	}
	if len(final) == 0 || len(final) > 128<<10 {
		return "", usage, errors.New("missing or oversized project build proposal")
	}
	return final, usage, nil
}
