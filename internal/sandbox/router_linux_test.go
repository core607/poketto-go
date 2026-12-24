package sandbox

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/core607/sandcrab/sdk/go/manager"
)

type testNode struct {
	socket                                    string
	down, unsafe, missing, collision, noFiles atomic.Bool
	creates, inspections                      atomic.Int32
}

func startNode(t *testing.T) *testNode {
	t.Helper()
	n := &testNode{socket: filepath.Join(t.TempDir(), "s")}
	l, err := net.Listen("unix", n.socket)
	if err != nil {
		t.Fatal(err)
	}
	s := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.down.Load() {
			panic(http.ErrAbortHandler)
		}
		switch {
		case r.URL.Path == "/v1/info":
			fmt.Fprintf(w, `{"serverId":%q,"releaseVersion":%q,"apiVersion":1,"capabilities":["sessions","files","volumes"],
 "files":{"available":%t},"profiles":{"tools":{"network":"none","hostCalls":false,"reduceHostMetadata":%t,
 "timeoutMillis":10,"sessionTtlMillis":500,"transferBytes":1024,"outputLimitBytes":12}}}`, epoch, supportedRelease, !n.noFiles.Load(), !n.unsafe.Load())
		case r.Method == "POST" && r.URL.Path == "/v1/volumes":
			n.creates.Add(1)
			if n.collision.Load() {
				http.Error(w, `{"error":{"code":"ID_CONFLICT"}}`, http.StatusConflict)
				return
			}
			panic(http.ErrAbortHandler)
		case r.Method == "GET" && r.URL.Path == "/v1/volumes/"+epoch:
			n.inspections.Add(1)
			if !n.missing.Load() {
				panic(http.ErrAbortHandler)
			}
			http.Error(w, `{"error":{"code":"VOLUME_NOT_FOUND"}}`, 404)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
	})}
	go s.Serve(l)
	t.Cleanup(func() { s.Close() })
	return n
}

func TestRouter(t *testing.T) {
	ctx := t.Context()
	a, b := startNode(t), startNode(t)
	state := t.TempDir()
	if err := os.Chmod(state, 0700); err != nil {
		t.Fatal(err)
	}
	open := func(drainA bool) *Router {
		t.Helper()
		raw := fmt.Sprintf(`[{"id":"a","socket":%q,"profile":"tools","drain":%t},{"id":"b","socket":%q,"profile":"tools","drain":%t}]`, a.socket, drainA, b.socket, !drainA)
		router, err := NewRouter(raw, state, false)
		if err != nil {
			t.Fatal(err)
		}
		return router
	}
	for _, raw := range []string{
		`[{"id":"a","socket":"https://example.com","profile":"tools"}]`,
		`[{"id":"a","socket":"/run/a.sock","profile":"tools","draining":true}]`,
		`[]`,
	} {
		if _, err := NewRouter(raw, state, false); err == nil {
			t.Fatal("accepted invalid node configuration", raw)
		}
	}
	r := open(false)
	c, err := r.Workspace(ctx, "owner", epoch, true)
	if err != nil {
		t.Fatal(err)
	}
	a.unsafe.Store(true)
	if _, err := c.CreateVolume(ctx, epoch); err == nil || a.creates.Load() != 0 {
		t.Fatal("accepted profile change after placement")
	}
	a.unsafe.Store(false)
	if _, err := c.CreateVolume(ctx, epoch); err == nil || a.creates.Load() != 1 || b.creates.Load() != 0 {
		t.Fatal("lost allocation reply must not cause replay")
	}
	id := NewVolumeID()
	conflict, err := r.Workspace(ctx, "owner", id, true)
	if err != nil {
		t.Fatal(err)
	}
	a.collision.Store(true)
	if _, err := conflict.CreateVolume(ctx, id); !errors.Is(err, ErrVolumeExists) {
		t.Fatal("missed volume collision", err)
	}
	if _, err := r.Workspace(ctx, "owner", id, false); !errors.Is(err, manager.ErrRetired) {
		t.Fatal("collision left a reusable binding", err)
	}
	if err := r.Remove(ctx, "owner", id, Grant{}); err != nil || a.inspections.Load() != 0 {
		t.Fatal("cleanup of an unrelated volume", err)
	}
	a.collision.Store(false)
	unusedID := NewVolumeID()
	unused, err := r.Workspace(ctx, "owner", unusedID, true)
	if err != nil {
		t.Fatal(err)
	}
	if err = unused.RetireUnused(unusedID); err != nil {
		t.Fatal(err)
	}
	if _, err = r.Workspace(ctx, "owner", unusedID, false); !errors.Is(err, manager.ErrRetired) || a.inspections.Load() != 0 {
		t.Fatal("unused route still available or attempted deletion", err)
	}
	a.down.Store(true)
	r = open(true)
	if _, err = r.Workspace(ctx, "owner", epoch, false); err == nil || r.Remove(ctx, "owner", epoch, Grant{}) == nil {
		t.Fatal("lost node must block reuse and cleanup")
	}
	if _, err = r.Workspace(ctx, "other", epoch, false); !errors.Is(err, manager.ErrUnbound) || !errors.Is(r.Remove(ctx, "other", epoch, Grant{}), ErrUnbound) {
		t.Fatal("owner mismatch reused or retired another tenant's volume")
	}
	if _, err = r.Workspace(ctx, "owner", NewVolumeID(), true); err != nil {
		t.Fatal("healthy node unavailable", err)
	}
	a.down.Store(false)
	if err = r.Remove(ctx, "owner", epoch, Grant{}); err == nil {
		t.Fatal("unknown volume status acknowledged")
	}
	if _, err = r.Workspace(ctx, "owner", epoch, false); err != nil {
		t.Fatal("binding lost after cleanup failure", err)
	}
	a.missing.Store(true)
	if err = r.Remove(ctx, "owner", epoch, Grant{}); err != nil {
		t.Fatal(err)
	}
	if err = open(true).Remove(ctx, "owner", epoch, Grant{}); err != nil {
		t.Fatal("lost database acknowledgement", err)
	}
	if _, err = r.Workspace(ctx, "owner", epoch, true); !errors.Is(err, manager.ErrRetired) {
		t.Fatal("retired binding reused", err)
	}
	if a.inspections.Load() != 2 || b.inspections.Load() != 0 {
		t.Fatal("cleanup left the pinned node or repeated after retirement")
	}
}

func TestOptionalNodeEligibility(t *testing.T) {
	a, b := startNode(t), startNode(t)
	state := t.TempDir()
	if err := os.Chmod(state, 0700); err != nil {
		t.Fatal(err)
	}
	raw := fmt.Sprintf(`[{"id":"a","socket":%q,"profile":"tools"},{"id":"b","socket":%q,"profile":"tools"}]`, a.socket, b.socket)
	r, err := NewRouter(raw, state, false)
	if err != nil {
		t.Fatal(err)
	}
	a.noFiles.Store(true)
	for range 6 {
		client, err := r.Workspace(t.Context(), "owner", NewVolumeID(), true)
		if err != nil {
			t.Fatal(err)
		}
		if err = client.CheckCopies(t.Context()); err != nil {
			t.Fatal("bound to ineligible node", err)
		}
	}
	b.down.Store(true)
	id := NewVolumeID()
	if _, err = r.Workspace(t.Context(), "owner", id, true); err == nil {
		t.Fatal("selected an unusable node")
	}
	a.noFiles.Store(false)
	if _, err = r.Workspace(t.Context(), "owner", id, true); err != nil {
		t.Fatal("failed admission left a binding", err)
	}
	a.down.Store(true)
	b.down.Store(false)
	if _, err = r.Workspace(t.Context(), "owner", id, false); err == nil {
		t.Fatal("moved an existing workspace")
	}
	if _, err = r.Workspace(t.Context(), "owner", NewVolumeID(), true); err != nil {
		t.Fatal(err)
	}
}
