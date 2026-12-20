package ai

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/AnisShreyan/OppsAi/internal/api"
)

type ReasoningOption struct {
	ReasoningEffort string `json:"reasoningEffort"`
	Description     string `json:"description"`
}

type ModelOption struct {
	ID                        string            `json:"id"`
	Model                     string            `json:"model"`
	DisplayName               string            `json:"displayName"`
	Description               string            `json:"description"`
	IsDefault                 bool              `json:"isDefault"`
	DefaultReasoningEffort    string            `json:"defaultReasoningEffort,omitempty"`
	SupportedReasoningEfforts []ReasoningOption `json:"supportedReasoningEfforts,omitempty"`
	Hidden                    bool              `json:"hidden,omitempty"`
}

type modelListReply struct {
	Data       []ModelOption `json:"data"`
	NextCursor *string       `json:"nextCursor"`
}

func (c *Codex) Models(parent context.Context) ([]ModelOption, error) {
	models := []ModelOption{}
	err := c.withRPC(parent, false, func(ctx context.Context, p *process) error {
		var cursor *string
		for range 3 {
			params := map[string]any{"includeHidden": false, "limit": 50}
			if cursor != nil && *cursor != "" {
				params["cursor"] = *cursor
			}
			var reply modelListReply
			if err := p.call(ctx, "model/list", params, &reply); err != nil {
				return err
			}
			for _, item := range reply.Data {
				if item.Hidden || item.ID == "" && item.Model == "" {
					continue
				}
				if item.Model == "" {
					item.Model = item.ID
				}
				if item.ID == "" {
					item.ID = item.Model
				}
				if item.DisplayName == "" {
					item.DisplayName = item.Model
				}
				item.Hidden = false
				models = append(models, item)
			}
			if reply.NextCursor == nil || *reply.NextCursor == "" {
				break
			}
			cursor = reply.NextCursor
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(models, func(a, b ModelOption) int {
		if a.IsDefault != b.IsDefault {
			if a.IsDefault {
				return -1
			}
			return 1
		}
		if a.DisplayName < b.DisplayName {
			return -1
		}
		if a.DisplayName > b.DisplayName {
			return 1
		}
		return 0
	})
	return models, nil
}

func (h Handler) models(w http.ResponseWriter, r *http.Request) {
	provider, ok := h.Provider.(interface {
		Models(context.Context) ([]ModelOption, error)
	})
	if !ok {
		api.Error(w, http.StatusServiceUnavailable, "Codex models are unavailable")
		return
	}
	models, err := provider.Models(r.Context())
	switch {
	case errors.Is(err, errDisconnected), errors.Is(err, errBusy):
		api.Error(w, http.StatusConflict, err.Error())
	case err != nil:
		api.Error(w, http.StatusServiceUnavailable, "Codex could not list available models.")
	default:
		api.JSON(w, http.StatusOK, models)
	}
}
