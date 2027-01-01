package site_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/core607/poketto-go/internal/agents"
	"github.com/core607/poketto-go/internal/sandbox"
	"github.com/core607/poketto-go/internal/site"
	"github.com/core607/poketto-go/internal/testdb"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Hold either a new volume admission or the artifact snapshot after
// execution (including any sb notes save) succeeds, before Run can return.
func holdNativeResponse(t *testing.T, release context.Context, allocate bool, started *atomic.Bool) <-chan struct{} {
	t.Helper()
	upstream := os.Getenv("POKETTO_TEST_SANDCRAB_SOCKET")
	socket := filepath.Join(t.TempDir(), "gate.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	ready := make(chan struct{}, 1)
	etag := fmt.Sprintf(`"%x"`, sha256.Sum256([]byte("private-artifact")))
	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			if r.Out.Method == "POST" && r.Out.URL.Path == "/v1/sessions" {
				started.Store(true)
			}
			r.Out.URL.Scheme, r.Out.URL.Host = "http", "sandcrab"
		},
		Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", upstream)
		}},
		ModifyResponse: func(r *http.Response) error {
			volume := r.StatusCode == 202 && r.Request.URL.Path == "/v1/volumes"
			artifact := r.StatusCode == 200 && strings.HasSuffix(r.Request.URL.Path, "/snapshot") && r.Header.Get("ETag") == etag
			if (allocate && volume) || (!allocate && artifact) {
				ready <- struct{}{}
				<-release.Done()
			}
			return nil
		},
	}
	server := &http.Server{Handler: proxy}
	go server.Serve(listener)
	t.Cleanup(func() { server.Close() })
	t.Setenv("POKETTO_SANDCRAB_SOCKET", socket)
	return ready
}

func testWorkspaceRecovery(t *testing.T) {
	ctx, pool := testdb.Open(t)
	h, err := site.New(ctx, pool, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	owner := newBrowser(t, srv.URL)
	owner.authenticate(t, "/register", "Writer")
	token, client := grantAgent(t, owner, "read", "write")
	connect := sandbox.New
	command := "echo draft > .tmp/local.md; echo stale >AGENTS.md; echo stale >notes/AGENTS.md; echo stale >.sb/commands.json"
	if os.Getenv("POKETTO_TEST_HOST_CALLS") == "on" {
		connect = sandbox.NewStagingClient
		command = "echo draft > .tmp/local.md; sb notes save .tmp/local.md; echo stale >AGENTS.md; echo stale >notes/AGENTS.md; echo stale >.sb/commands.json"
	}
	invoke(t, client, "repo_exec", args{"command": command, "artifact": "missing.txt"}, true)
	includes(t, owner.get(t, "/api/notes", 200).body, `"items":[]`)
	store, err := agents.New(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	k, err := store.Resolve(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	c, fresh, err := store.BeginWorkspace(ctx, k)
	if err != nil || fresh {
		t.Fatal("discarded on failed capture", err)
	}
	cancelled, stop := context.WithCancel(ctx)
	stop()
	if store.Current(cancelled, k) == nil {
		t.Fatal("expected cancelled check")
	}
	if err := store.FinishCopy(ctx, &c, false); err != nil {
		t.Fatal(err)
	}
	result := invoke(t, client, "repo_exec", args{"command": "set -e; grep -q 'Private workspace' AGENTS.md; grep -q 'Keep note IDs' notes/AGENTS.md; sb status; cat .tmp/local.md"}, false)
	includes(t, result, "offline", "draft")
	runner, err := connect(os.Getenv("POKETTO_TEST_SANDCRAB_SOCKET"), os.Getenv("POKETTO_TEST_SANDCRAB_PROFILE"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Grant.ByteLimit <= 0 || c.Grant.InodeLimit <= 0 {
		t.Fatal("missing Sandcrab volume grant")
	}
	if err := runner.DeleteVolume(ctx, c.Volume, c.Grant); err != nil {
		t.Fatal(err)
	}
	invoke(t, client, "repo_exec", args{"command": "echo must-not-run > .tmp/marker"}, true)
	result = invoke(t, client, "repo_exec", args{"command": "test ! -f .tmp/marker && test ! -f .tmp/local.md && sb status"}, false)
	includes(t, result, "offline")
	if err := store.Revoke(ctx, k.Owner, k.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.CollectCopies(ctx, sandbox.Local(runner).Remove); err != nil {
		t.Fatal(err)
	}
}

func testNativeGrantChange(t *testing.T, action string) {
	gate, release := context.WithCancel(t.Context())
	defer release()
	var started atomic.Bool
	allocate := action == "allocate"
	ready := holdNativeResponse(t, gate, allocate, &started)
	ctx, pool := testdb.Open(t)
	h, err := site.New(ctx, pool, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	owner := newBrowser(t, server.URL)
	owner.authenticate(t, "/register", "Writer")
	_, client := grantAgent(t, owner, "read", "write")
	form := agentFields(t, owner.get(t, "/agents", 200).body, "csrf", "id", "revision")
	if allocate {
		action = "revoke"
	} else {
		invoke(t, client, "repo_exec", args{"command": "echo private-draft > work.md"}, false)
	}
	input := args{"artifact": "out.txt"}
	command := "set -e; cat work.md; echo private-error >&2; printf private-artifact > out.txt"
	connect := sandbox.New
	if os.Getenv("POKETTO_TEST_HOST_CALLS") == "on" {
		connect = sandbox.NewStagingClient
		command += "; sb notes save work.md"
	}
	input["command"] = command
	var reply *mcp.CallToolResult
	done := make(chan struct{})
	go func() {
		defer close(done)
		reply, err = client.CallTool(t.Context(), &mcp.CallToolParams{Name: "repo_exec", Arguments: input})
	}()
	select {
	case <-done:
		t.Fatalf("command ended before revocation gate: %v", err)
	case <-ready:
	}
	form.Set("read", "on")
	var volumeID string
	if err := pool.QueryRow(ctx, "SELECT volume FROM poketto_agent_copies").Scan(&volumeID); err != nil {
		t.Fatal(err)
	}
	owner.form(t, "/agents/"+action, form, 303)
	release()
	<-done
	if allocate && started.Load() {
		t.Fatal("admitted a session after revocation")
	}
	if err != nil || !reply.IsError {
		t.Fatal("expected a tool denial", err)
	}
	raw, err := json.Marshal(reply)
	if err != nil {
		t.Fatal(err)
	}
	includes(t, string(raw), agents.ErrDenied.Error())
	excludes(t, string(raw), "private-draft", "private-error", "private-artifact", volumeID)
	includes(t, owner.get(t, "/api/notes", 200).body, `"items":[]`)

	retry := args{"command": "test ! -f work.md && echo isolated"}
	if action == "update" {
		includes(t, invoke(t, client, "repo_exec", args{}, false), `"write_notes":false`, `"workspace":true`)
		includes(t, invoke(t, client, "repo_exec", retry, false), "isolated")
	} else {
		_, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "repo_exec", Arguments: retry})
		if err == nil || !strings.Contains(err.Error(), http.StatusText(http.StatusUnauthorized)) {
			t.Fatal("expected unauthorized retry", err)
		}
	}

	var retired bool
	if err := pool.QueryRow(ctx, `SELECT phase='removing' AND byte_limit>0 AND inode_limit>0
		FROM poketto_agent_copies WHERE volume=$1`, volumeID).Scan(&retired); err != nil || !retired {
		t.Fatal("missing volume retirement record or grant", err)
	}
	store, err := agents.New(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	runner, err := connect(os.Getenv("POKETTO_TEST_SANDCRAB_SOCKET"), os.Getenv("POKETTO_TEST_SANDCRAB_PROFILE"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CollectCopies(ctx, sandbox.Local(runner).Remove); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM poketto_agent_copies WHERE volume=$1", volumeID).Scan(&count); err != nil || count != 0 {
		t.Fatal("revoked copy not collected", err)
	}
}
