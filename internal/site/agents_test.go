package site_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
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

func grantAgent(t *testing.T, b *browser, scopes ...string) (string, *mcp.ClientSession) {
	t.Helper()
	settings := b.get(t, "/agents", 200).body
	form := formFields(t, settings, "csrf")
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
	stale := formFields(t, owner.get(t, "/agents", 200).body, "csrf", "id", "revision")
	stale.Set("read", "on")
	stale.Set("write", "on")
	stale.Set("media", "on")
	owner.apiPost(t, "/api/agents/update", args{"id": id, "revision": revision, "read": true}, 200)
	old := args{"id": id, "revision": revision, "read": true, "write": true, "media": true}
	other.apiPost(t, "/api/agents/update", old, 404)
	owner.apiPost(t, "/api/agents/update", old, 409)
	owner.apiPost(t, "/api/agents/update", args{"id": id, "read": true, "write": true}, 409)
	owner.form(t, "/agents/update", stale, 409)
	stale.Del("revision")
	owner.form(t, "/agents/update", stale, 409)
	includes(t, invoke(t, client, "access", args{}, false), `"read_images":false`, `"write_notes":false`)
	if _, current := settings(); current != revision+1 {
		t.Fatal("conflict changed key revision")
	}
	// Revoking a key remains possible from any tab.
	owner.apiPost(t, "/api/agents/revoke", args{"id": id, "revision": revision}, 200)
	owner.apiPost(t, "/api/agents/update", old, 404)
}

func TestPersonalAgentToShowcase(t *testing.T) {
	t.Setenv("POKETTO_SANDCRAB_SOCKET", "")
	owner, guest := agentBrowser(t)
	owner.get(t, "/mcp", http.StatusUnauthorized)
	token, client := grantAgent(t, owner, "read")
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
	includes(t, catalog["access"], "object")
	includes(t, catalog["repo_exec"], "command", "artifact")
	excludes(t, catalog["repo_exec"], `"copy"`, `"save"`, `"draft"`, `"note_ids"`, `"discard"`)
	includes(t, catalog["notebook"], "image_index", "revision", "body", "action")
	includes(t, catalog["showcase"], "app_ids", "reviews", "description", "title")
	includes(t, catalog["profile_draft"], "theme", "tools")
	includes(t, invoke(t, client, "access", args{}, false), `"steam":false`, `"write_notes":false`)
	invoke(t, client, "showcase", args{"action": "library"}, true)
	invoke(t, client, "notebook", args{"action": "save", "title": "Hidden", "body": "private draft"}, true)
	invoke(t, client, "profile_draft", args{"display_name": "Home", "world_intro": "world", "theme": "fern", "order": "games", "bio": "bio"}, true)
	invoke(t, client, "repo_exec", args{"command": "pwd"}, true)

	// The web owner opts in to a demo connection. Existing keys gain nothing.
	csrf := formFields(t, owner.get(t, "/steam", 200).body, "csrf")
	owner.form(t, "/steam/demo", csrf, 303)
	invoke(t, client, "showcase", args{"action": "library"}, true)
	form := formFields(t, owner.get(t, "/agents", 200).body, "csrf", "id", "revision", "link")
	for _, p := range []string{"steam", "draft", "read", "write", "profile"} {
		form.Set(p, "on")
	}
	owner.form(t, "/agents/update", form, 303)
	raw := invoke(t, client, "showcase", args{"action": "library"}, false)
	includes(t, raw, "日落铁路", `"demo":true`, `"playtime_minutes":null`, `"recently_played":true`)
	excludes(t, raw, form.Get("link"), "steam_id", token)
	includes(t, invoke(t, client, "showcase", args{"action": "achievements", "app_id": uint32(4000000001)}, false), "初次出发")
	invoke(t, client, "showcase", args{"action": "achievements", "app_id": 999}, true)
	prepared := invoke(t, client, "showcase", args{"action": "prepare", "app_ids": []uint32{4000000001, 4000000004}, "title": "Late trains", "description": "My selection",
		"reviews": []args{{"app_id": uint32(4000000001), "review": "Morning ride"}}}, false)
	includes(t, prepared, `"published":false`)
	includes(t, owner.get(t, "/api/steam", 200).body, "Late trains", "My selection", "Morning ride")
	invoke(t, client, "showcase", args{"action": "prepare", "app_ids": []uint32{4000000001}, "reviews": []args{{"app_id": uint32(4000000004), "review": "Not selected"}}}, true)
	invoke(t, client, "showcase", args{"action": "prepare", "app_ids": []uint32{999}}, true)
	profile := invoke(t, client, "profile_draft", args{"display_name": "Home", "world_intro": "exclusive intro", "theme": "tools", "order": "games", "bio": "bio"}, false)
	includes(t, profile, `"published":false`)
	includes(t, owner.get(t, "/api/profile", 200).body, `"worldTheme":"tools"`)
	guest.get(t, "/world/Writer", 404)
	includes(t, owner.get(t, "/profile?draft=1", 200).body, "exclusive intro")
	card := owner.get(t, "/profile/card", 200)
	includes(t, card.body, "查看 AI 草稿")
	excludes(t, card.body, "exclusive intro")
	note := invoke(t, client, "notebook", args{"action": "save", "title": "Hidden", "body": "private draft"}, false)
	var ref struct{ ID, Revision string }
	if err := json.Unmarshal([]byte(note), &ref); err != nil || len(ref.ID) != 32 {
		t.Fatal("new private note missing")
	}
	includes(t, owner.get(t, "/notes/"+ref.ID, 200).body, "private draft")
	updated := args{"action": "save", "id": ref.ID, "revision": ref.Revision, "title": "Updated", "body": "second draft"}
	invoke(t, client, "notebook", updated, false)
	invoke(t, client, "notebook", updated, true)
	includes(t, invoke(t, client, "notebook", args{"action": "read", "id": ref.ID}, false), "second draft")
	includes(t, invoke(t, client, "notebook", args{"action": "list"}, false), "Updated")
	selection := formFields(t, owner.get(t, "/steam", 200).body, "csrf", "connection", "draft_revision")
	selection["app_id"] = []string{"4000000001", "4000000004"}
	owner.form(t, "/steam/showcase", selection, 303)
	preview := owner.get(t, "/steam/preview", 200)
	includes(t, preview.body, "Late trains", "My selection", "Morning ride", "日落铁路", "窗边四季")
	excludes(t, guest.get(t, "/discover", 200).body, "日落铁路", "second draft")
	confirmation := formFields(t, preview.body, "csrf", "preview_version")
	confirmation.Set("confirm", "yes")
	posted := owner.form(t, "/steam/publish", confirmation, 303)
	share := posted.header.Get("Location")
	if !strings.HasPrefix(share, "/p/") {
		t.Fatal("publication did not return a share link")
	}
	public := guest.get(t, share, 200)
	includes(t, public.body, "Late trains", "My selection", "Morning ride", "日落铁路", "窗边四季")
	excludes(t, public.body, "second draft", "exclusive intro", "微型博物馆", form.Get("link"), token)

	// Replace the link with a new identity. The old grant remains unusable.
	revoke := formFields(t, owner.get(t, "/steam", 200).body, "csrf", "connection")
	owner.form(t, "/steam/revoke", revoke, 303)
	owner.form(t, "/steam/demo", csrf, 303)
	invoke(t, client, "showcase", args{"action": "library"}, true)
	owner.form(t, "/agents/revoke", form, 303)
	req, _ := http.NewRequestWithContext(t.Context(), "POST", owner.base+"/mcp", bytes.NewReader(nil))
	req.Header.Set("Authorization", "Bearer "+token)
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	if r.StatusCode != 401 {
		t.Fatal("revoked credential still usable")
	}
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
	t.Run("revoke during allocation", func(t *testing.T) { testNativeGrantChange(t, "allocate") })
	t.Run("revoke during execution", func(t *testing.T) { testNativeGrantChange(t, "revoke") })
	t.Run("remove write during execution", func(t *testing.T) { testNativeGrantChange(t, "update") })
	owner, _ := agentBrowser(t)
	owner.form(t, "/steam/demo", formFields(t, owner.get(t, "/steam", 200).body, "csrf"), 303)
	seed := owner.saveAPI(t, map[string]string{"title": "Private report", "body": "private work"}, 200)
	key, client := grantAgent(t, owner, "read", "write", "execute", "retain", "steam", "media")
	cmd := "set -e; cat AGENTS.md; sb status; sb notes; sb games --limit 1; cat notes/" + seed.ID + ".md; echo hello > .tmp/word; echo once >/tmp/ephemeral"
	out := invoke(t, client, "repo_exec", args{"command": cmd, "artifact": ".tmp/word"}, false)
	includes(t, out, seed.ID, "private work", "Private report", "日落铁路", "offline", "hello", "workspace_expires")
	excludes(t, out, "苔藓邮局", `"copy"`, key)
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	client = resumeAgent(t, owner, key)
	includes(t, invoke(t, client, "repo_exec", args{"command": "test ! -e /tmp/ephemeral && cat .tmp/word"}, false), "hello")
	_, other := grantAgent(t, owner, "read", "execute", "retain")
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
		t.Run("native selective saves", func(t *testing.T) { testNativeSave(t, owner) })
		page := invoke(t, client, "repo_exec", args{"command": "set -e; sb library --offset 7; sb achievements 4000000001 --offset 1; cat connections/steam/*.json"}, false)
		includes(t, page, "发现一条新路线")
		excludes(t, page, "初次出发")
		invoke(t, client, "repo_exec", args{"command": "sb library --offset 9"}, true)
		invoke(t, client, "repo_exec", args{"command": "echo invalid > image.png; echo output > text.md; sb save text.md --title Failure", "artifact": "image.png"}, true)
		excludes(t, owner.get(t, "/api/notes", 200).body, "Failure")
	}
}

func TestAgentEscapedMarkdown(t *testing.T) {
	owner, _ := agentBrowser(t)
	_, client := grantAgent(t, owner, "read", "write")
	original := strings.Repeat("\n", 1<<20)
	note := invoke(t, client, "notebook", args{"action": "save", "title": "Boundary", "body": original}, false)
	var ref struct{ ID string }
	if json.Unmarshal([]byte(note), &ref) != nil || ref.ID == "" {
		t.Fatal("failed to save escaped body")
	}
	out := invoke(t, client, "notebook", args{"action": "read", "id": ref.ID}, false)
	var data struct{ Body string }
	if json.Unmarshal([]byte(out), &data) != nil || data.Body != original {
		t.Fatal("body did not round-trip")
	}
	invoke(t, client, "notebook", args{"action": "save", "title": "Boundary", "body": original + "x"}, true)
}
