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
	socket                string
	down, unsafe, missing atomic.Bool
	creates, inspections  atomic.Int32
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
 "files":{"available":true},"profiles":{"tools":{"network":"none","hostCalls":false,"reduceHostMetadata":%t,
 "timeoutMillis":10,"sessionTtlMillis":500,"transferBytes":1024,"outputLimitBytes":12}}}`, epoch, supportedRelease, !n.unsafe.Load())
		case r.Method == "POST" && r.URL.Path == "/v1/volumes":
			n.creates.Add(1)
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
	if c.CreateVolume(ctx, epoch) == nil || a.creates.Load() != 0 {
		t.Fatal("accepted profile change after placement")
	}
	a.unsafe.Store(false)
	if c.CreateVolume(ctx, epoch) == nil || a.creates.Load() != 1 || b.creates.Load() != 0 {
		t.Fatal("lost allocation reply must not cause replay")
	}
	a.down.Store(true)
	r = open(true)
	if _, err = r.Workspace(ctx, "owner", epoch, false); err == nil || r.Remove(ctx, "owner", epoch) == nil {
		t.Fatal("lost node must block reuse and cleanup")
	}
	if _, err = r.Workspace(ctx, "other", epoch, false); !errors.Is(err, manager.ErrUnbound) || !errors.Is(r.Remove(ctx, "other", epoch), ErrUnbound) {
		t.Fatal("owner mismatch reused or retired another tenant's volume")
	}
	if _, err = r.Workspace(ctx, "owner", NewVolumeID(), true); err != nil {
		t.Fatal("healthy node unavailable", err)
	}
	a.down.Store(false)
	if err = r.Remove(ctx, "owner", epoch); err == nil {
		t.Fatal("unknown volume status acknowledged")
	}
	if _, err = r.Workspace(ctx, "owner", epoch, false); err != nil {
		t.Fatal("binding lost after cleanup failure", err)
	}
	a.missing.Store(true)
	if err = r.Remove(ctx, "owner", epoch); err != nil {
		t.Fatal(err)
	}
	if err = open(true).Remove(ctx, "owner", epoch); err != nil {
		t.Fatal("lost database acknowledgement", err)
	}
	if _, err = r.Workspace(ctx, "owner", epoch, true); !errors.Is(err, manager.ErrRetired) {
		t.Fatal("retired binding reused", err)
	}
	if a.inspections.Load() != 2 || b.inspections.Load() != 0 {
		t.Fatal("cleanup left the pinned node or repeated after retirement")
	}
}
