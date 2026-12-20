package ai

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/api"
)

type usageWindow struct {
	UsedPercent *float64 `json:"usedPercent"`
	Minutes     *int     `json:"windowDurationMins"`
	ResetsAt    *int64   `json:"resetsAt"`
}

type usageBucket struct {
	ID        string       `json:"limitId"`
	Name      string       `json:"limitName,omitempty"`
	Primary   *usageWindow `json:"primary,omitempty"`
	Secondary *usageWindow `json:"secondary,omitempty"`
}

type usageReply struct {
	Default usageBucket            `json:"rateLimits"`
	Buckets map[string]usageBucket `json:"rateLimitsByLimitId"`
}

var errUsageAccount = errors.New("connect a ChatGPT account to see Codex limits")

func (c *Codex) usage(parent context.Context) ([]usageBucket, error) {
	if !c.authMu.TryLock() {
		return nil, errBusy
	}
	defer c.authMu.Unlock()
	c.mu.Lock()
	if !c.connected() || c.accountType != "chatgpt" {
		c.mu.Unlock()
		return nil, errUsageAccount
	}
	if c.turnDone != nil {
		c.mu.Unlock()
		return nil, errBusy
	}
	p := c.process
	done := make(chan struct{})
	c.turnDone = done
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		close(done)
		c.turnDone = nil
	}()

	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	var reply usageReply
	if err := p.call(ctx, "account/rateLimits/read", nil, &reply); err != nil {
		return nil, err
	}
	return reply.windows(), nil
}

func (r usageReply) windows() []usageBucket {
	result := []usageBucket{}
	if len(r.Buckets) == 0 {
		if r.Default.ID == "" {
			r.Default.ID = "codex"
		}
		r.Buckets = map[string]usageBucket{r.Default.ID: r.Default}
	}
	for id, bucket := range r.Buckets {
		if bucket.Primary == nil && bucket.Secondary == nil {
			continue
		}
		bucket.ID = id
		result = append(result, bucket)
	}
	slices.SortFunc(result, func(a, b usageBucket) int {
		if a.ID == "codex" && b.ID != "codex" {
			return -1
		}
		if a.ID != "codex" && b.ID == "codex" {
			return 1
		}
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	return result
}

func (h Handler) usage(w http.ResponseWriter, r *http.Request) {
	provider, ok := h.Provider.(interface {
		usage(context.Context) ([]usageBucket, error)
	})
	if !ok {
		api.Error(w, http.StatusServiceUnavailable, "Codex limits are unavailable")
		return
	}
	windows, err := provider.usage(r.Context())
	switch {
	case errors.Is(err, errUsageAccount), errors.Is(err, errBusy):
		api.Error(w, http.StatusConflict, err.Error())
	case err != nil:
		api.Error(w, http.StatusServiceUnavailable, "Codex could not report account limits. Try refreshing.")
	default:
		api.JSON(w, http.StatusOK, windows)
	}
}
