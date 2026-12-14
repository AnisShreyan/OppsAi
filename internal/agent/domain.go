package agent

import (
	"context"

	"github.com/AnisShreyan/OppsAi/internal/platform"
)

func (client *Client) Domain(ctx context.Context, req platform.DomainRequest) (platform.DomainRoute, error) {
	if !req.Valid() {
		return platform.DomainRoute{}, ErrForbidden
	}
	reply, _, err := client.exchange(ctx, request{Op: "domain", Domain: &req}, false)
	if err != nil {
		return platform.DomainRoute{}, err
	}
	if reply.Domain == nil {
		return platform.DomainRoute{}, ErrUnavailable
	}
	return *reply.Domain, nil
}
