package site_test

import (
	"bytes"
	"encoding/json"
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

func TestPersonalAgentToShowcase(t *testing.T) {
	t.Setenv("POKETTO_SANDCRAB_SOCKET", "")
	owner, guest := agentBrowser(t)
	owner.get(t, "/mcp", http.StatusUnauthorized)
	token, client := grantAgent(t, owner, "read")
	tools, err := client.ListTools(t.Context(), nil)
	if err != nil || len(tools.Tools) != 5 {
		t.Fatalf("unexpected catalog: %v", err)
	}
	includes(t, invoke(t, client, "access", args{}, false), `"steam":false`, `"write_notes":false`)
	invoke(t, client, "showcase", args{"action": "library"}, true)
	invoke(t, client, "notebook", args{"action": "save", "title": "Hidden", "body": "private draft"}, true)
	invoke(t, client, "profile_draft", args{"display_name": "Home", "world_intro": "world", "theme": "fern", "order": "games", "bio": "bio"}, true)
	invoke(t, client, "repo_exec", args{"command": "pwd"}, true)

	// The web owner opts in to a demo connection. Existing keys gain nothing.
	csrf := formFields(t, owner.get(t, "/steam", 200).body, "csrf")
	owner.form(t, "/steam/demo", csrf, 303)
	invoke(t, client, "showcase", args{"action": "library"}, true)
	form := formFields(t, owner.get(t, "/agents", 200).body, "csrf", "id", "link")
	for _, p := range []string{"steam", "draft", "read", "write", "profile"} {
		form.Set(p, "on")
	}
	owner.form(t, "/agents/update", form, 303)
	raw := invoke(t, client, "showcase", args{"action": "library"}, false)
	includes(t, raw, "日落铁路", `"demo":true`, `"playtime_minutes":null`, `"recently_played":true`)
	excludes(t, raw, form.Get("link"), "steam_id", token)
	includes(t, invoke(t, client, "showcase", args{"action": "achievements", "app_id": uint32(4000000001)}, false), "初次出发")
	invoke(t, client, "showcase", args{"action": "achievements", "app_id": 999}, true)
	prepared := invoke(t, client, "showcase", args{"action": "prepare", "app_ids": []uint32{4000000001, 4000000004}}, false)
	includes(t, prepared, `"published":false`)
	invoke(t, client, "showcase", args{"action": "prepare", "app_ids": []uint32{999}}, true)
	profile := invoke(t, client, "profile_draft", args{"display_name": "Home", "world_intro": "exclusive intro", "theme": "fern", "order": "games", "bio": "bio"}, false)
	includes(t, profile, `"published":false`)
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
	preview := owner.get(t, "/steam/preview", 200)
	includes(t, preview.body, "日落铁路", "窗边四季")
	excludes(t, guest.get(t, "/discover", 200).body, "日落铁路", "second draft")
	confirmation := formFields(t, preview.body, "csrf", "preview_version")
	confirmation.Set("confirm", "yes")
	posted := owner.form(t, "/steam/publish", confirmation, 303)
	share := posted.header.Get("Location")
	if !strings.HasPrefix(share, "/p/") {
		t.Fatal("publication did not return a share link")
	}
	public := guest.get(t, share, 200)
	includes(t, public.body, "日落铁路", "窗边四季")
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
	t.Setenv("POKETTO_SB_PATH", os.Getenv("POKETTO_TEST_SB_PATH"))
	owner, _ := agentBrowser(t)
	owner.form(t, "/steam/demo", formFields(t, owner.get(t, "/steam", 200).body, "csrf"), 303)
	_, client := grantAgent(t, owner, "read", "write", "execute", "steam")
	command := "printf 'local scratch' > scratch.md; printf 'private work' > report.md; echo ready"
	if os.Getenv("POKETTO_SB_PATH") != "" {
		command = "set -e; sb --help; sb notes; sb games --limit 1; " + command
	}
	result := invoke(t, client, "repo_exec", args{"command": command, "steam": true, "save": args{"file": "report.md", "title": "Private report", "message": "Sandcrab"}}, false)
	includes(t, result, "ready", `"saved"`)
	if os.Getenv("POKETTO_SB_PATH") != "" {
		includes(t, result, "日落铁路")
		excludes(t, result, "苔藓邮局")
	}
	includes(t, owner.get(t, "/", 200).body, "Private report")
	list := invoke(t, client, "notebook", args{"action": "list"}, false)
	var items struct{ Notes []struct{ ID string } }
	if err := json.Unmarshal([]byte(list), &items); err != nil || len(items.Notes) != 1 {
		t.Fatal("unexpected saved files")
	}
	result = invoke(t, client, "repo_exec", args{"command": "test ! -e connections/steam/library.json && test ! -e scratch.md && cat notes/*.md", "note_ids": []string{items.Notes[0].ID}}, false)
	includes(t, result, "private work")
	invoke(t, client, "repo_exec", args{"command": "echo bad > out.md; exit 2", "save": args{"file": "out.md", "title": "Failure"}}, true)
	excludes(t, owner.get(t, "/", 200).body, "Failure")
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
