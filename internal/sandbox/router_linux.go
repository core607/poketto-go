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
		c.reduced = true
		clients[n.ID] = c
		nodes = append(nodes, manager.Node{ID: n.ID, Socket: n.Socket, Profile: n.Profile, Drain: n.Drain})
	}
	m, err := manager.New(state, nodes, time.Second)
	if err != nil {
		return nil, err
	}
	need := manager.Requirements{Isolation: "native", HostCalls: staging, ReduceHostMetadata: true, Capabilities: []string{"volumes", "sessions", "files"}}
	return &Router{
		Workspace: func(ctx context.Context, owner, volume string, fresh bool) (*Client, error) {
			ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			place := m.Lookup
			if fresh {
				place = m.Resolve
			}
			r, err := place(ctx, manager.Key{Tenant: owner, Workspace: volume}, need)
			if err != nil {
				return nil, err
			}
			if fresh && !r.Created {
				return nil, errors.New("workspace already bound")
			}
			return clients[r.NodeID], nil
		},
		Remove: func(ctx context.Context, owner, volume string) error {
			key := manager.Key{Tenant: owner, Workspace: volume}
			r, err := m.Lookup(ctx, key, need)
			// The database acknowledgement can be lost after successful retirement.
			// Only this collector seals bindings, and only after confirmed deletion.
			if errors.Is(err, manager.ErrUnbound) {
				return ErrUnbound
			}
			if errors.Is(err, manager.ErrRetired) {
				return nil
			}
			if err != nil {
				return err
			}
			if err := clients[r.NodeID].DeleteVolume(ctx, volume); err != nil {
				return err
			}
			return m.Retire(key, r)
		},
	}, nil
}
