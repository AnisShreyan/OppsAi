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

func (c *Codex) withRPC(parent context.Context, requireChatGPT bool, fn func(context.Context, *process) error) error {
	deadline := time.Now().Add(3 * time.Second)
	for {
		if c.authMu.TryLock() {
			break
		}
		if time.Now().After(deadline) {
			return errBusy
		}
		select {
		case <-parent.Done():
			return parent.Err()
		case <-time.After(15 * time.Millisecond):
		}
	}
	defer c.authMu.Unlock()

	for {
		c.mu.Lock()
		connected := c.connected()
		c.mu.Unlock()
		if !connected && !c.tryRestoreLocked(parent) {
			return errDisconnected
		}
		c.mu.Lock()
		if !c.connected() {
			c.mu.Unlock()
			return errDisconnected
		}
		if requireChatGPT && c.accountType != "chatgpt" {
			c.mu.Unlock()
			return errUsageAccount
		}
		turnDone := c.turnDone
		if turnDone == nil {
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
			return fn(ctx, p)
		}
		c.mu.Unlock()

		remaining := time.Until(deadline)
		if remaining <= 0 {
			return errBusy
		}
		timer := time.NewTimer(remaining)
		select {
		case <-turnDone:
			timer.Stop()
		case <-parent.Done():
			timer.Stop()
			return parent.Err()
		case <-timer.C:
			return errBusy
		}
	}
}

func (c *Codex) usage(parent context.Context) ([]usageBucket, error) {
	var reply usageReply
	if err := c.withRPC(parent, true, func(ctx context.Context, p *process) error {
		return p.call(ctx, "account/rateLimits/read", nil, &reply)
	}); err != nil {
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
