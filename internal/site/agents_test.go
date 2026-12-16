package site_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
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
	return token, session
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
	includes(t, catalog["repo_exec"], "note_index", "note_ids", "note_image", "artifact", "save")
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
	_, client := grantAgent(t, owner, "read", "write", "execute", "steam", "media")
	command := "printf 'local scratch' > scratch.md; printf 'private work' > report.md; echo ready"
	command = "set -e; sb --help; sb status; sb notes; sb games --limit 1; " + command
	result := invoke(t, client, "repo_exec", args{"command": command, "steam": true, "artifact": "scratch.md", "save": args{"file": "report.md", "title": "Private report", "message": "Sandcrab"}}, false)
	includes(t, result, "ready", `"saved"`, `"artifact"`, "local scratch")
	includes(t, result, "日落铁路", "offline")
	excludes(t, result, "苔藓邮局")
	includes(t, owner.get(t, "/", 200).body, "Private report")
	list := invoke(t, client, "notebook", args{"action": "list"}, false)
	var items struct{ Notes []struct{ ID string } }
	if err := json.Unmarshal([]byte(list), &items); err != nil || len(items.Notes) != 1 {
		t.Fatal("unexpected saved files")
	}
	command = "test ! -e notes && sb notes"
	index := invoke(t, client, "repo_exec", args{"note_index": true, "command": command}, false)
	includes(t, index, items.Notes[0].ID, "Private report")
	excludes(t, index, "private work")
	filter := invoke(t, client, "repo_exec", args{"note_index": true, "note_query": "missing-title", "command": "cat index.json"}, false)
	excludes(t, filter, "Private report")
	detail := invoke(t, client, "repo_exec", args{"note_ids": []string{items.Notes[0].ID}, "command": "cat notes/metadata.json"}, false)
	includes(t, detail, "credit", "format", "Private report", items.Notes[0].ID)
	page := invoke(t, client, "repo_exec", args{"steam": true, "steam_offset": 7, "achievements": 4000000001, "achievement_offset": 1, "command": "cat connections/steam/*.json"}, false)
	includes(t, page, "发现一条新路线")
	excludes(t, page, "初次出发")
	invoke(t, client, "repo_exec", args{"steam": true, "steam_offset": 9, "command": "true"}, true)
	result = invoke(t, client, "repo_exec", args{"command": "test ! -e connections/steam/library.json && test ! -e scratch.md && cat notes/*.md", "note_ids": []string{items.Notes[0].ID}}, false)
	includes(t, result, "private work")
	invoke(t, client, "repo_exec", args{"command": "echo bad > out.md; exit 2", "save": args{"file": "out.md", "title": "Failure"}}, true)
	excludes(t, owner.get(t, "/", 200).body, "Failure")
	picture := agentImageFixture(t)
	command = fmt.Sprintf("python3 -c \"import base64; open('picture.png','wb').write(base64.b64decode('%s'))\" && echo album > album.md", base64.StdEncoding.EncodeToString(picture))
	output := invoke(t, client, "repo_exec", args{"command": command, "save": args{"file": "album.md", "image": "picture.png", "title": "Private album"}}, false)
	var saved struct{ Saved struct{ ID, Revision string } }
	if json.Unmarshal([]byte(output), &saved) != nil || saved.Saved.ID == "" {
		t.Fatal("missing captured note")
	}
	request := args{"command": "cp input/image output.png", "artifact": "output.png", "note_image": args{"id": saved.Saved.ID, "revision": saved.Saved.Revision, "image_index": 0}}
	requireAgentImage(t, client, "repo_exec", request, picture)
	invoke(t, client, "repo_exec", args{"command": "echo invalid > image.png; echo output > text.md", "artifact": "image.png", "save": args{"file": "text.md", "title": "Invalid artifact"}}, true)
	excludes(t, owner.get(t, "/", 200).body, "Invalid artifact")
	_, restricted := grantAgent(t, owner, "execute")
	invoke(t, restricted, "repo_exec", args{"note_index": true, "command": "cat index.json"}, true)
	invoke(t, restricted, "repo_exec", request, true)
	if os.Getenv("POKETTO_TEST_HOST_CALLS") == "on" {
		t.Run("native selective saves", func(t *testing.T) { testNativeSave(t, owner, client) })
	}
	t.Run("file based drafts", func(t *testing.T) {
		_, client := grantAgent(t, owner, "profile", "steam", "draft", "execute", "retain")
		tools, err := client.ListTools(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		catalog := map[string]bool{}
		for _, tool := range tools.Tools {
			catalog[tool.Name] = true
		}
		if !catalog["repo_exec"] || !catalog["wander"] || catalog["showcase"] || catalog["notebook"] || catalog["profile_draft"] || catalog["access"] {
			t.Fatal(catalog)
		}
		out := invoke(t, client, "repo_exec", args{"copy": "new", "steam": true, "achievements": 4000000001,
			"command": "test -f connections/steam/achievements.json && echo '" + `{"title":"Garden","description":"Games","app_ids":[4000000001]}` + "' > shelf.json",
			"draft":   args{"kind": "showcase", "file": "shelf.json"}}, false)
		includes(t, out, "Garden", `"published":false`)
		var copy struct{ Copy string }
		if json.Unmarshal([]byte(out), &copy) != nil || copy.Copy == "" {
			t.Fatal(out)
		}
		update := args{"copy": copy.Copy, "command": "echo '" + `{"display_name":"See","bio":"Summer","world_intro":"Views","theme":"sea","order":"recent"}` + "' > p.json", "draft": args{"kind": "profile", "file": "p.json"}}
		includes(t, invoke(t, client, "repo_exec", update, false), "Summer", `"published":false`)
		update["command"] = "echo '" + `{"display_name":"not published","publish":true}` + "' > p.json"
		invoke(t, client, "repo_exec", update, true)
		for _, json := range []string{`{}`, `null`, `{"bio":"Missing fields"}`} {
			update["command"] = "echo '" + json + "' > p.json"
			invoke(t, client, "repo_exec", update, true)
		}
		invoke(t, client, "repo_exec", args{"copy": copy.Copy, "discard": true}, false)
	})
	t.Run("resume a private copy", func(t *testing.T) {
		_, one := grantAgent(t, owner, "read", "execute", "retain", "write", "steam")
		_, two := grantAgent(t, owner, "execute", "retain", "read")
		open := args{"copy": "new", "steam": true, "command": "set -e; test -f AGENTS.md; test -f notes/AGENTS.md; test -f connections/steam/library.json; grep -l 'private work' notes/*.md; printf 'fresh draft' >.tmp/a.md"}
		invoke(t, client, "repo_exec", open, true)
		includes(t, invoke(t, one, "repo_exec", args{}, false), `"retain":true`)
		answer := invoke(t, one, "repo_exec", open, false)
		var copy struct{ Copy, State, Expires string }
		if json.Unmarshal([]byte(answer), &copy) != nil || copy.State != "succeeded" || copy.Copy == "" || copy.Expires == "" {
			t.Fatal(answer)
		}
		cont := args{"copy": copy.Copy, "command": "cat .tmp/a.md"}
		invoke(t, two, "repo_exec", cont, true)
		invoke(t, two, "repo_exec", args{"copy": copy.Copy}, true)
		invoke(t, one, "repo_exec", args{"copy": copy.Copy, "command": "true", "steam": true}, true)
		includes(t, invoke(t, two, "repo_exec", args{"copy": "new", "command": "test ! -f .tmp/a.md && test ! -d connections && echo isolated"}, false), "isolated")
		cont["save"] = args{"file": ".tmp/a.md", "title": "Resumed private draft"}
		includes(t, invoke(t, one, "repo_exec", cont, false), "fresh draft", "saved", copy.Copy)
		includes(t, invoke(t, client, "notebook", args{"action": "list"}, false), "Resumed private draft")
		discard := args{"copy": copy.Copy, "discard": true}
		invoke(t, two, "repo_exec", discard, true)
		includes(t, invoke(t, one, "repo_exec", discard, false), "discarded")
		invoke(t, one, "repo_exec", cont, true)
	})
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
