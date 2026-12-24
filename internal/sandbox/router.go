package sandbox

import (
	"context"
	"errors"
)

var ErrUnbound = errors.New("workspace has no node binding")

// Router receives only the authorized owner and the ledger's volume UUID.
// The client selected at admission owns the whole command, including host calls.
type Router struct {
	Workspace func(ctx context.Context, owner, volume string, fresh bool) (*Client, error)
	Remove    func(ctx context.Context, owner, volume string, grant Grant) error
}

func Local(c *Client) *Router {
	return &Router{
		Workspace: func(context.Context, string, string, bool) (*Client, error) { return c, nil },
		Remove: func(ctx context.Context, _, volume string, grant Grant) error {
			return c.DeleteVolume(ctx, volume, grant)
		},
	}
}
