//go:build sandcrabpair

package site_test

import (
	"context"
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
	"time"

	"github.com/core607/poketto-go/internal/agents"
	"github.com/core607/poketto-go/internal/sandbox"
	"github.com/core607/poketto-go/internal/site"
	"github.com/core607/poketto-go/internal/testdb"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func pairTransport(socket string) *http.Transport {
	return &http.Transport{DisableKeepAlives: true, DisableCompression: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		}}
}

// Drop a real reply acknowledgement after the daemon has delivered the bytes.
type pairGate struct {
	down, drop     atomic.Bool
	dropAllocation atomic.Bool
	receipts       atomic.Int32
}

func (g *pairGate) listen(t *testing.T, target string) string {
	path := filepath.Join(t.TempDir(), "a")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.ReverseProxy{
		Rewrite:   func(r *httputil.ProxyRequest) { r.Out.URL.Scheme, r.Out.URL.Host = "http", "sandcrab" },
		Transport: pairTransport(target),
		ModifyResponse: func(r *http.Response) error {
			if r.StatusCode == http.StatusAccepted && r.Request.URL.Path == "/v1/volumes" && g.dropAllocation.Swap(false) {
				r.Body.Close()
				panic(http.ErrAbortHandler)
			}
			if r.StatusCode == 200 && strings.HasSuffix(r.Request.URL.Path, "/reply") {
				g.receipts.Add(1)
				if g.drop.Swap(false) {
					r.Body.Close()
					panic(http.ErrAbortHandler)
				}
			}
			return nil
		},
	}
	s := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if g.down.Load() {
			panic(http.ErrAbortHandler)
		}
		proxy.ServeHTTP(w, r)
	})}
	go s.Serve(listener)
	t.Cleanup(func() { s.Close() })
	return path
}

// Read each daemon directly, independently of the application's route state.
func pairInventory(t *testing.T, socket, want string) {
	t.Helper()
	c := http.Client{Transport: pairTransport(socket), Timeout: 5 * time.Second}
	res, err := c.Get("http://sandcrab/v1/volumes")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var data struct {
		Volumes []struct{ ID, Profile, State string }
	}
	if err = json.NewDecoder(res.Body).Decode(&data); err != nil || res.StatusCode != 200 || data.Volumes == nil {
		t.Fatal(res.Status, err)
	}
	if want == "" && len(data.Volumes) == 0 {
		return
	}
	if len(data.Volumes) != 1 || data.Volumes[0].ID != want || data.Volumes[0].State != "ready" || data.Volumes[0].Profile != "pokettocalls" {
		t.Fatal("unexpected native volume inventory", data.Volumes)
	}
}

// TestNativeAgentPair requires two fresh disposable installations with storage.
func TestNativeAgentPair(t *testing.T) {
	a, b := os.Getenv("POKETTO_TEST_FIRST_SOCKET"), os.Getenv("POKETTO_TEST_SANDCRAB_SOCKET")
	if !filepath.IsAbs(a) || !filepath.IsAbs(b) || a == b {
		t.Fatal("two distinct native sockets required")
	}
	pairInventory(t, a, "")
	pairInventory(t, b, "")
	ctx, pool := testdb.Open(t)
	root, state := t.TempDir(), t.TempDir()
	if err := os.Chmod(state, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("POKETTO_COPY_STORAGE", "on")
	t.Setenv("POKETTO_SB_SAVES", "on")
	t.Setenv("POKETTO_SANDCRAB_SOCKET", "")
	t.Setenv("POKETTO_SANDCRAB_PROFILE", "")
	t.Setenv("POKETTO_SANDCRAB_STATE", state)
	var gate pairGate
	first := gate.listen(t, a)
	start := func(drainA bool) *httptest.Server {
		raw := fmt.Sprintf(`[{"id":"a","socket":%q,"profile":"pokettocalls","drain":%t},
            {"id":"b","socket":%q,"profile":"pokettocalls","drain":%t}]`, first, drainA, b, !drainA)
		t.Setenv("POKETTO_SANDCRAB_NODES", raw)
		h, err := site.New(ctx, pool, root)
		if err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(h)
		t.Cleanup(srv.Close)
		return srv
	}
	server := start(false)
	store, err := agents.New(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	volume := func(token string) string {
		t.Helper()
		k, err := store.Resolve(ctx, token)
		if err != nil {
			t.Fatal(err)
		}
		var id string
		if err = pool.QueryRow(ctx, "SELECT volume FROM poketto_agent_copies WHERE owner=$1 AND agent=$2 AND phase='ready'", k.Owner, k.ID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	save := func(client *mcp.ClientSession, owner *browser, value string) savedVersion {
		t.Helper()
		result := runWorkspace(t, client, "test ! -e shared.md && printf "+value+" > shared.md && sb notes save shared.md")
		if len(result.Saved) != 1 || result.Saved[0].Revision == "" {
			t.Fatal("missing private save receipt")
		}
		note := savedVersion(result.Saved[0])
		includes(t, owner.get(t, "/api/notes/"+note.ID, 200).body, value, note.Revision)
		return note
	}
	alice := newBrowser(t, server.URL)
	alice.authenticate(t, "/register", "Alice")
	keyA, clientA := grantAgent(t, alice, "read", "write")
	// The daemon accepted a volume, but the caller never received its identity.
	// A collector restart must still find that volume on its original node.
	gate.dropAllocation.Store(true)
	invoke(t, clientA, "repo_exec", args{"command": "touch unexpected"}, true)
	if gate.dropAllocation.Load() {
		t.Fatal("did not interrupt an accepted allocation")
	}
	var pending string
	if err := pool.QueryRow(ctx, "SELECT volume FROM poketto_agent_copies WHERE phase='removing'").Scan(&pending); err != nil {
		t.Fatal("lost cleanup obligation", err)
	}
	collector, err := sandbox.NewRouter(os.Getenv("POKETTO_SANDCRAB_NODES"), state, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CollectCopies(ctx, collector.Remove); err != nil {
		t.Fatal(err)
	}
	var retained bool
	if err := pool.QueryRow(ctx, "SELECT EXISTS (SELECT FROM poketto_agent_copies WHERE volume=$1)", pending).Scan(&retained); err != nil || retained {
		t.Fatal("cleanup did not complete", err)
	}
	pairInventory(t, a, "")
	pairInventory(t, b, "")
	noteA := save(clientA, alice, "alice-only")
	volA := volume(keyA)
	pairInventory(t, a, volA)
	pairInventory(t, b, "")
	if err = clientA.Close(); err != nil {
		t.Fatal(err)
	}
	server.Close()

	// Change drain policy on restart. The existing key still owns its first node.
	gate.down.Store(true)
	server = start(true)
	alice.base = server.URL
	clientA = resumeAgent(t, alice, keyA)
	bob := newBrowser(t, server.URL)
	bob.authenticate(t, "/register", "Bobby")
	keyB, clientB := grantAgent(t, bob, "read", "write")
	noteB := save(clientB, bob, "bob-only")
	volB := volume(keyB)
	bob.get(t, "/api/notes/"+noteA.ID, 404)
	alice.get(t, "/api/notes/"+noteB.ID, 404)
	denied := func(command, reason string) {
		t.Helper()
		result, err := clientA.CallTool(ctx, &mcp.CallToolParams{Name: "repo_exec", Arguments: args{"command": command}})
		if err != nil || !result.IsError {
			t.Fatal("expected a tool refusal", err)
		}
		raw, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		includes(t, string(raw), reason)
		excludes(t, string(raw), volA, volB, first, a, b)
	}
	denied("touch moved && sb notes save shared.md", "workspace node unavailable")
	if volume(keyA) != volA || volA == volB {
		t.Fatal("workspace identity changed during outage")
	}
	pairInventory(t, a, volA)
	pairInventory(t, b, volB)

	gate.down.Store(false)
	gate.drop.Store(true)
	before := gate.receipts.Load()
	denied("printf x >> attempts && printf lost > lost.md && sb notes save lost.md", "workspace outcome unknown")
	if gate.drop.Load() || gate.receipts.Load() != before+1 {
		t.Fatal("expected one lost host-call receipt")
	}
	recovered := runWorkspace(t, clientA, "test ! -e moved && test x = \"$(cat attempts)\" && cat shared.md")
	if recovered.Stdout != "alice-only" {
		t.Fatal("workspace lost or crossed accounts")
	}
	history := decodeOwner[struct{ Items []savedVersion }](t, alice.get(t, "/api/notes", 200).body)
	if len(history.Items) != 1 || history.Items[0] != noteA {
		t.Fatal("uncertain save changed private history")
	}

	router, err := sandbox.NewRouter(os.Getenv("POKETTO_SANDCRAB_NODES"), state, true)
	if err != nil {
		t.Fatal(err)
	}
	revoke := func(owner *browser, client *mcp.ClientSession) {
		t.Helper()
		form := agentFields(t, owner.get(t, "/agents", 200).body, "csrf", "id", "revision")
		owner.form(t, "/agents/revoke", form, 303)
		_, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "repo_exec", Arguments: args{"command": "cat shared.md"}})
		if err == nil || !strings.Contains(err.Error(), http.StatusText(http.StatusUnauthorized)) {
			t.Fatal("expected revoked bearer denial", err)
		}
		if err = store.CollectCopies(ctx, router.Remove); err != nil {
			t.Fatal(err)
		}
	}
	revoke(alice, clientA)
	pairInventory(t, a, "")
	pairInventory(t, b, volB)
	if runWorkspace(t, clientB, "test ! -e moved && test ! -e attempts && cat shared.md").Stdout != "bob-only" {
		t.Fatal("other workspace changed")
	}
	revoke(bob, clientB)
	pairInventory(t, b, "")
}
