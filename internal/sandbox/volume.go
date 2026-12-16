package sandbox

import (
	"context"
	"errors"
	"net/http"
	"time"
)

const (
	CopyBytes  = 64 << 20
	CopyInodes = 4096
)

func (c *Client) CheckCopies(ctx context.Context) error {
	_, p, err := c.discover(ctx)
	if err != nil {
		return err
	}
	if !p.volumes {
		return errors.New("Sandcrab storage is not enabled")
	}
	return nil
}

// NewVolumeID gives the caller an opaque handle to journal before any remote
// allocation. An abandoned creation can then be collected after a restart.
func NewVolumeID() string { return newID() }

type volume struct {
	ID, Profile, State, WorkspaceKey, CloneFrom string
	ByteLimit, InodeLimit                       int
}

func (c *Client) waitVolume(ctx context.Context, id string, v volume) (volume, error) {
	for {
		if v.ID != id || v.Profile != c.profile || v.WorkspaceKey != "" || v.CloneFrom != "" ||
			v.ByteLimit != CopyBytes || v.InodeLimit != CopyInodes {
			return volume{}, errors.New("unexpected Sandcrab volume")
		}
		switch v.State {
		case "ready", "failed", "deleted":
			return v, nil
		case "creating", "deleting", "closing":
		default:
			return volume{}, errors.New("invalid Sandcrab volume state")
		}
		select {
		case <-ctx.Done():
			return volume{}, ctx.Err()
		case <-time.After(pollInterval):
		}
		v = volume{}
		if err := c.json(ctx, http.MethodGet, "/v1/volumes/"+id, nil, http.StatusOK, &v); err != nil {
			return volume{}, err
		}
	}
}

// CreateVolume only accepts a fresh allocation. A resumed copy is never
// recreated under the same ID if its disk contents are missing.
func (c *Client) CreateVolume(ctx context.Context, id string) error {
	if !serverIDRE.MatchString(id) {
		return errors.New("invalid volume ID")
	}
	ctx, cancel := context.WithTimeout(ctx, operationLimit)
	defer cancel()
	epoch, _, err := c.discover(ctx)
	if err != nil {
		return err
	}
	var v volume
	err = c.json(ctx, http.MethodPost, "/v1/volumes", map[string]any{
		"id": id, "serverId": epoch, "profile": c.profile, "byteLimit": CopyBytes, "inodeLimit": CopyInodes,
	}, http.StatusAccepted, &v)
	if err != nil {
		return err
	}
	v, err = c.waitVolume(ctx, id, v)
	if err != nil {
		return err
	}
	if v.State != "ready" {
		return errors.New("Sandcrab volume did not become ready")
	}
	return nil
}

// DeleteVolume is retryable after a lost response. A busy volume or uncertain
// cleanup keeps the caller's retirement record until a later sweep.
func (c *Client) DeleteVolume(ctx context.Context, id string) error {
	if !serverIDRE.MatchString(id) {
		return errors.New("invalid volume ID")
	}
	ctx, cancel := context.WithTimeout(ctx, cleanupLimit)
	defer cancel()
	if _, _, err := c.discover(ctx); err != nil {
		return err
	}
	route := "/v1/volumes/" + id
	var v volume
	err := c.json(ctx, http.MethodGet, route, nil, http.StatusOK, &v)
	if isMissing(err, "VOLUME_NOT_FOUND") {
		return nil
	}
	if err != nil {
		return err
	}
	v, err = c.waitVolume(ctx, id, v)
	if err != nil {
		return err
	}
	if v.State == "ready" {
		v = volume{}
		err = c.json(ctx, http.MethodPost, route+"/delete", struct{}{}, http.StatusAccepted, &v)
		if err != nil {
			return err
		}
		v, err = c.waitVolume(ctx, id, v)
		if err != nil {
			return err
		}
		if v.State != "deleted" {
			return errors.New("volume removal not confirmed")
		}
	}
	var ack struct{ Forgotten bool }
	err = c.json(ctx, http.MethodPost, route+"/forget", struct{}{}, http.StatusOK, &ack)
	if isMissing(err, "VOLUME_NOT_FOUND") {
		return nil
	}
	if err != nil {
		return err
	}
	if !ack.Forgotten {
		return errors.New("volume metadata cleanup not confirmed")
	}
	return nil
}
