package sandbox

import (
	"context"
	"errors"

	sandcrab "github.com/core607/sandcrab/sdk/go"
)

// Grant records the node's accepted limits, including across profile changes.
// Zero values mean creation did not return a verified receipt.
type Grant struct {
	ByteLimit, InodeLimit int64
}

func (c *Client) CheckCopies(ctx context.Context) error {
	p := c.profile
	p.RequireVolumes = true
	return c.sdk.CheckOffline(ctx, p)
}

func NewVolumeID() string { return sandcrab.NewID() }

// RetireUnused seals a new binding when allocation was never attempted
// or the provider confirmed the volume ID already existed.
func (c *Client) RetireUnused(id string) error {
	if c.retireUnused == nil {
		return nil
	}
	return c.retireUnused(id)
}

func (c *Client) CreateVolume(ctx context.Context, id string) (Grant, error) {
	ctx, cancel := context.WithTimeout(ctx, operationLimit)
	defer cancel()
	v, err := c.sdk.CreateVolume(ctx, c.profile, id)
	if errors.Is(err, ErrVolumeExists) {
		// Only the new route belongs to us. Never delete an existing volume.
		return Grant{}, errors.Join(err, c.RetireUnused(id))
	}
	if err != nil {
		return Grant{}, err
	}
	return Grant{v.ByteLimit, v.InodeLimit}, nil
}

func (c *Client) DeleteVolume(ctx context.Context, id string, grant Grant) error {
	if !serverIDRE.MatchString(id) {
		return errors.New("invalid volume ID")
	}
	ctx, cancel := context.WithTimeout(ctx, cleanupLimit)
	defer cancel()
	if err := c.CheckCopies(ctx); err != nil {
		return err
	}
	return c.sdk.DeleteVolume(ctx, sandcrab.Volume{ID: id, Profile: c.profile.Name,
		ByteLimit: grant.ByteLimit, InodeLimit: grant.InodeLimit})
}
