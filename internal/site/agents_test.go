package site_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/core607/poketto-go/internal/site"
	"github.com/core607/poketto-go/internal/testdb"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type agentTransport struct{ token string }

func (a agentTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	clone := r.Clone(r.Context())
	clone.Header.Set("Authorization", "Bearer "+a.token)
	return http.DefaultTransport.RoundTrip(clone)
}

func agentBrowser(t *testing.T) (*browser, *browser) {
	t.Helper()
	ctx, pool := testdb.Open(t)
	if socket := os.Getenv("POKETTO_SANDCRAB_SOCKET"); socket != "" {
		cleanWorkspaces(t, pool, socket)
	}
	h, err := site.New(ctx, pool, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	owner := newBrowser(t, srv.URL)
	owner.authenticate(t, "/register", "Writer")
	return owner, newBrowser(t, srv.URL)
}

func agentFields(t *testing.T, page string, fields ...string) url.Values {
	t.Helper()
	if strings.Contains(page, `name="workspacePolicy"`) {
		fields = append(fields, "workspacePolicy")
	}
	return formFields(t, page, fields...)
}

func grantAgent(t *testing.T, b *browser, scopes ...string) (string, *mcp.ClientSession) {
	t.Helper()
	settings := b.get(t, "/agents", 200).body
	form := agentFields(t, settings, "csrf")
	form.Set("name", "Personal device")
	for _, scope := range scopes {
		if scope == "steam" {
			form.Set("link", formFields(t, settings, "link").Get("link"))
		}
		form.Set(scope, "on")
	}
	page := b.form(t, "/agents/issue", form, http.StatusCreated)
	token := regexp.MustCompile(`pkt_[0-9a-f]{64}`).FindString(page.body)
	if token == "" {
		t.Fatal("missing generated bearer")
	}
	excludes(t, b.get(t, "/agents", 200).body, token)
	return token, resumeAgent(t, b, token)
}
func resumeAgent(t *testing.T, b *browser, token string) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint:             b.base + "/mcp",
		HTTPClient:           &http.Client{Transport: agentTransport{token}, Timeout: 60 * time.Second},
		DisableStandaloneSSE: true, MaxRetries: -1,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	return session
}

type args = map[string]any

func invoke(t *testing.T, client *mcp.ClientSession, tool string, input args, denied bool) string {
	t.Helper()
	res, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: input})
	if err != nil {
		t.Fatalf("MCP %s: %v", tool, err)
	}
	if res.IsError != denied {
		t.Fatalf("%s error=%t expected %t (%v)", tool, res.IsError, denied, res.Content)
	}
	out, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestStaleAgentPermissions(t *testing.T) {
	owner, other := agentBrowser(t)
	_, client := grantAgent(t, owner, "read", "write", "media")
	other.authenticate(t, "/register", "Other")
	settings := func() (string, int64) {
		t.Helper()
		var data struct {
			Keys []struct {
				ID       string
				Revision int64
			}
		}
		if err := json.Unmarshal([]byte(owner.get(t, "/api/agents", 200).body), &data); err != nil || len(data.Keys) != 1 {
			t.Fatal("missing owner key", err)
		}
		return data.Keys[0].ID, data.Keys[0].Revision
	}
	id, revision := settings()
	stale := agentFields(t, owner.get(t, "/agents", 200).body, "csrf", "id", "revision")
	stale.Set("read", "on")
	stale.Set("write", "on")
	stale.Set("media", "on")
	update := func(body args) args {
		if policy := stale.Get("workspacePolicy"); policy != "" {
			body["workspacePolicy"] = policy
		}
		return body
	}
	owner.apiPost(t, "/api/agents/update", update(args{"id": id, "revision": revision, "read": true}), 200)
	old := update(args{"id": id, "revision": revision, "read": true, "write": true, "media": true})
	other.apiPost(t, "/api/agents/update", old, 404)
	owner.apiPost(t, "/api/agents/update", old, 409)
	owner.apiPost(t, "/api/agents/update", update(args{"id": id, "read": true, "write": true}), 409)
	owner.form(t, "/agents/update", stale, 409)
	stale.Del("revision")
	owner.form(t, "/agents/update", stale, 409)
	includes(t, invoke(t, client, "repo_exec", args{}, false), `"read_images":false`, `"write_notes":false`)
	if _, current := settings(); current != revision+1 {
		t.Fatal("conflict changed key revision")
	}
	// Revoking a key remains possible from any tab.
	owner.apiPost(t, "/api/agents/revoke", args{"id": id, "revision": revision}, 200)
	owner.apiPost(t, "/api/agents/update", old, 404)
}

func TestAgentCatalog(t *testing.T) {
	t.Setenv("POKETTO_SANDCRAB_SOCKET", "")
	owner, _ := agentBrowser(t)
	owner.get(t, "/mcp", http.StatusUnauthorized)
	_, client := grantAgent(t, owner, "read")
	tools, err := client.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	catalog := map[string]string{}
	for _, tool := range tools.Tools {
		schema, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		catalog[tool.Name] = string(schema)
	}
	for name := range catalog {
		if name != "repo_exec" && name != "wander" {
			t.Fatal("unexpected MCP tool", name)
		}
	}
	for _, name := range []string{"notebook", "access", "showcase", "profile_draft"} {
		if res, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args{}}); err == nil && !res.IsError {
			t.Fatal("retired tool accepted", name)
		}
	}
	includes(t, catalog["repo_exec"], "command", "artifact", "operation_id")
	excludes(t, catalog["repo_exec"], `"copy"`, `"save"`, `"draft"`, `"note_ids"`, `"discard"`)
	includes(t, catalog["wander"], "command")
	for _, old := range []args{{"copy": "new"}, {"save": args{}}, {"draft": args{}}, {"discard": true}, {"note_ids": []string{}}, {"steam": true}} {
		reply, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: "repo_exec", Arguments: old})
		if err == nil && !reply.IsError {
			t.Fatal("accepted retired arguments", old)
		}
	}
	includes(t, invoke(t, client, "repo_exec", args{}, false), `"steam":false`, `"write_notes":false`, `"workspace":false`)
	invoke(t, client, "repo_exec", args{"command": "pwd"}, true)
}

func TestNativeAgentExecution(t *testing.T) {
	socket := os.Getenv("POKETTO_TEST_SANDCRAB_SOCKET")
	if socket == "" {
		t.Skip("requires native Sandcrab release")
	}
	if os.Getenv("POKETTO_TEST_DATABASE_URL") == "" {
		t.Fatal("native test requires PostgreSQL")
	}
	t.Setenv("POKETTO_SANDCRAB_SOCKET", socket)
	t.Setenv("POKETTO_SANDCRAB_PROFILE", os.Getenv("POKETTO_TEST_SANDCRAB_PROFILE"))
	t.Setenv("POKETTO_COPY_STORAGE", "on")
	t.Setenv("POKETTO_SB_SAVES", os.Getenv("POKETTO_TEST_HOST_CALLS"))
	t.Run("workspace recovery", testWorkspaceRecovery)
	t.Run("revoke during allocation", func(t *testing.T) { testNativeGrantChange(t, "allocate") })
	t.Run("revoke during execution", func(t *testing.T) { testNativeGrantChange(t, "revoke") })
	t.Run("remove write during execution", func(t *testing.T) { testNativeGrantChange(t, "update") })
	owner, _ := agentBrowser(t)
	owner.form(t, "/steam/demo", formFields(t, owner.get(t, "/steam", 200).body, "csrf"), 303)
	seed := owner.saveAPI(t, map[string]string{"title": "Private report", "body": "private work"}, 200)
	key, client := grantAgent(t, owner, "read", "write", "steam", "media")
	cmd := "set -e; test ! -e /proc/meminfo; cat AGENTS.md; sb status; sb notes list; sb steam games --limit 1; cat notes/" + seed.ID + ".md; echo hello > .tmp/word; echo once >/tmp/ephemeral"
	out := invoke(t, client, "repo_exec", args{"command": cmd, "artifact": ".tmp/word"}, false)
	includes(t, out, seed.ID, "private work", "Private report", "日落铁路", "offline", "hello", "workspace_expires")
	excludes(t, out, "苔藓邮局", `"copy"`, key)
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	client = resumeAgent(t, owner, key)
	includes(t, invoke(t, client, "repo_exec", args{"command": "test ! -e /tmp/ephemeral && cat .tmp/word"}, false), "hello")
	_, other := grantAgent(t, owner, "read")
	includes(t, invoke(t, other, "repo_exec", args{"command": "test ! -e .tmp/word && test ! -d connections && echo separate"}, false), "separate")
	parallel := resumeAgent(t, owner, key)
	done := make(chan error, 2)
	for _, session := range []*mcp.ClientSession{client, parallel} {
		go func() {
			result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "repo_exec", Arguments: args{"command": "set -e; mkdir .tmp/lock; sleep 0.2; echo ok >> .tmp/both; rmdir .tmp/lock"}})
			if err == nil && result.IsError {
				err = errors.New("concurrent invocation rejected")
			}
			done <- err
		}()
	}
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	includes(t, invoke(t, client, "repo_exec", args{"command": "test $(wc -l < .tmp/both) -eq 2 && echo serialized"}, false), "serialized")
	if os.Getenv("POKETTO_TEST_HOST_CALLS") == "on" {
		t.Run("owner publication", testOwnerPublication)
		t.Run("image permissions", testImageScopes)
		op := args{"operation_id": "e56c02df1fc84a7d9eab8ae74975ed9c", "command": "echo private >> once.md && sb notes save once.md --title Once && echo first-output"}
		first := invoke(t, client, "repo_exec", op, false)
		var initial workspaceReceipt
		if json.Unmarshal([]byte(first), &initial) != nil || len(initial.Saved) != 1 {
			t.Fatal("missing first receipt")
		}
		ref := initial.Saved[0]
		again := invoke(t, resumeAgent(t, owner, key), "repo_exec", op, false)
		includes(t, again, "completed", ref.ID, ref.Revision)
		excludes(t, again, "first-output", "once.md", "stdout")
		includes(t, invoke(t, client, "repo_exec", args{"command": "test $(wc -l < once.md) -eq 1 && echo single-write"}, false), "single-write")
		op["command"] = "echo changed"
		invoke(t, client, "repo_exec", op, true)
		t.Run("native selective saves", func(t *testing.T) { testNativeSave(t, owner) })
		page := invoke(t, client, "repo_exec", args{"command": "set -e; sb steam library --offset 7; sb steam achievements 4000000001 --offset 1; cat connections/steam/*.json"}, false)
		includes(t, page, "发现一条新路线")
		excludes(t, page, "初次出发")
		invoke(t, client, "repo_exec", args{"command": "sb steam library --offset 9"}, true)
		invoke(t, client, "repo_exec", args{"command": "echo invalid > image.png; echo output > text.md; sb notes save text.md --title Failure", "artifact": "image.png"}, true)
		excludes(t, owner.get(t, "/api/notes", 200).body, "Failure")
		original := strings.Repeat("\n", 1<<20)
		cmd := `python3 -c 'open("limit.md","wb").write(b"\n"*(1<<20))' && sb notes save limit.md --title Boundary`
		saved := runWorkspace(t, client, cmd).Saved
		if len(saved) != 1 || decodeOwner[struct{ Body string }](t, owner.get(t, "/api/notes/"+saved[0].ID, 200).body).Body != original {
			t.Fatal("escaped body did not round-trip")
		}
		invoke(t, client, "repo_exec", args{"command": "printf x >> limit.md && sb notes save limit.md"}, true)
	}
}
