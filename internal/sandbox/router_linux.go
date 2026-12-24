package sandbox

import (
	"context"
	"encoding/json/v2"
	"errors"
	"time"

	"github.com/core607/sandcrab/sdk/go/manager"
)

// NewRouter validates only local configuration at startup. Every admission
// probes the selected node and checks its profile before submitting work.
func NewRouter(raw, state string, staging bool) (*Router, error) {
	var config []struct {
		ID      string `json:"id"`
		Socket  string `json:"socket"`
		Profile string `json:"profile"`
		Drain   bool   `json:"drain"`
	}
	if err := json.Unmarshal([]byte(raw), &config, json.RejectUnknownMembers(true)); err != nil {
		return nil, errors.New("invalid POKETTO_SANDCRAB_NODES")
	}
	connect := New
	if staging {
		connect = NewStagingClient
	}
	nodes := make([]manager.Node, 0, len(config))
	clients := make(map[string]*Client)
	for _, n := range config {
		c, err := connect(n.Socket, n.Profile)
		if err != nil {
			return nil, err
		}
		c.profile.ReduceHostMetadata = true
		c.profile.RequireVolumes = true
		clients[n.ID] = c
		nodes = append(nodes, manager.Node{ID: n.ID, Socket: n.Socket, Profile: n.Profile, Drain: n.Drain})
	}
	m, err := manager.New(state, nodes, time.Second)
	if err != nil {
		return nil, err
	}
	need := manager.Requirements{Offline: true, Release: supportedRelease, Isolation: "native", HostCalls: staging, ReduceHostMetadata: true, Capabilities: []string{"volumes", "sessions", "files"}}
	return &Router{
		Workspace: func(ctx context.Context, owner, volume string, fresh bool) (*Client, error) {
			ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			place := m.Lookup
			if fresh {
				place = m.Resolve
			}
			key := manager.Key{Tenant: owner, Workspace: volume}
			r, err := place(ctx, key, need)
			if errors.Is(err, manager.ErrNoCapacity) {
				return nil, ErrNoCapacity
			}
			if err != nil {
				return nil, err
			}
			if fresh && !r.Created {
				return nil, errors.New("workspace already bound")
			}
			client := *clients[r.NodeID]
			if r.Created {
				client.retireUnused = func(id string) error {
					if id != volume {
						return errors.New("unexpected allocation identity")
					}
					return m.Retire(key, r)
				}
			}
			return &client, nil
		},
		Remove: func(ctx context.Context, owner, volume string, grant Grant) error {
			key := manager.Key{Tenant: owner, Workspace: volume}
			r, err := m.Lookup(ctx, key, need)
			// The database acknowledgement can be lost after successful retirement.
			// A confirmed collision also retires a new, unused binding.
			if errors.Is(err, manager.ErrUnbound) {
				return ErrUnbound
			}
			if errors.Is(err, manager.ErrRetired) {
				return nil
			}
			if err != nil {
				return err
			}
			if err := clients[r.NodeID].DeleteVolume(ctx, volume, grant); err != nil {
				return err
			}
			return m.Retire(key, r)
		},
	}, nil
}
