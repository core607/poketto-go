package site

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/core607/poketto-go/internal/agents"
	"github.com/core607/poketto-go/internal/testdb"
)

func TestAgentWorkspaceConsent(t *testing.T) {
	ctx, db := testdb.Open(t)
	t.Setenv("POKETTO_SANDCRAB_SOCKET", "")
	t.Setenv("POKETTO_COPY_STORAGE", "")
	t.Setenv("POKETTO_SB_SAVES", "")
	h, err := New(ctx, db, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	u, token, err := h.site.accounts.Register(ctx, "Writer", "a local example password")
	if err != nil {
		t.Fatal(err)
	}
	request := func(path, body string, code int) string {
		t.Helper()
		method := http.MethodGet
		if body != "" {
			method = http.MethodPost
		}
		req := httptest.NewRequest(method, "http://127.0.0.1"+path, strings.NewReader(body))
		req.AddCookie(&http.Cookie{Name: cookieName, Value: token})
		req.Header.Set("Origin", "http://127.0.0.1")
		if strings.HasPrefix(path, "/api/") {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-CSRF-Token", csrf(token))
		} else {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		if out.Code != code {
			t.Fatalf("%s returned %d, want %d", path, out.Code, code)
		}
		return out.Body.String()
	}
	key := func(name string, want agents.Permissions) agents.Key {
		t.Helper()
		keys, err := h.site.keys.List(ctx, u.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range keys {
			if k.Name == name {
				if k.Permissions != want {
					t.Fatal("unexpected key permissions", name, k.Permissions)
				}
				return k
			}
		}
		t.Fatal("missing key", name)
		return agents.Key{}
	}
	request("/api/agents/issue", `{"name":"desk","read":true,"execute":true,"retain":true}`, 400)
	request("/api/agents/issue", `{"name":"desk","read":true}`, 200)
	old := key("desk", agents.Permissions{Read: true})
	disabled := request("/agents", "", 200)
	if !strings.Contains(disabled, "仍可管理钥匙") || strings.Contains(disabled, "workspacePolicy") {
		t.Fatal("unexpected workspace disclosure when disabled")
	}

	// A host enabling workspaces cannot change an existing grant on read.
	h.site.copies = true
	h.site.stageSaves = true
	settings := request("/api/agents", "", 200)
	page := request("/agents", "", 200)
	for _, field := range []string{`"execute"`, `"retain"`, `"copies"`, `"execution"`} {
		if strings.Contains(settings, field) || strings.Contains(page, field) {
			t.Fatal("exposed runtime switch", field)
		}
	}
	if !strings.Contains(settings, `"needsReview":true`) || !strings.Contains(page, "请重新保存权限") || !strings.Contains(page, "sb notes save") {
		t.Fatal("missing consent notice")
	}
	if strings.Count(page, `type="hidden" name="workspacePolicy" value="key-v1"`) != 2 {
		t.Fatal("missing policy on issue or update")
	}
	conflict := func(path, body string) {
		t.Helper()
		if !strings.Contains(request(path, body, 409), workspaceConflict) {
			t.Fatal("missing refresh instructions", path)
		}
	}
	issue := "csrf=" + csrf(token) + "&name=home&profile=on"
	update := fmt.Sprintf("csrf=%s&id=%s&revision=%d&read=on", csrf(token), old.ID, old.Revision)
	apiUpdate := fmt.Sprintf(`{"id":"%s","revision":%d,"read":true`, old.ID, old.Revision)
	conflict("/agents/issue", issue)
	conflict("/agents/update", update)
	conflict("/agents/update", update+"&workspacePolicy=old")
	conflict("/api/agents/issue", `{"name":"stale","read":true}`)
	conflict("/api/agents/update", apiUpdate+`}`)
	conflict("/api/agents/update", apiUpdate+`,"workspacePolicy":"old"}`)
	if current := key("desk", old.Permissions); current.Revision != old.Revision {
		t.Fatal("stale policy changed key revision")
	}
	request("/api/agents/issue", `{"name":"empty","workspacePolicy":"key-v1"}`, 422)
	request("/api/agents/issue", `{"name":"media","media":true,"workspacePolicy":"key-v1"}`, 422)
	request("/api/agents/issue", `{"name":"draft","draft":true,"workspacePolicy":"key-v1"}`, 422)
	request("/api/agents/update", apiUpdate+`,"workspacePolicy":"key-v1"}`, 200)
	key("desk", agents.Permissions{Read: true, Workspace: true})
	request("/agents/issue", issue+"&workspacePolicy=key-v1", 201)
	home := key("home", agents.Permissions{Profile: true, Workspace: true})
	if strings.Contains(request("/api/agents", "", 200), `"needsReview":true`) {
		t.Fatal("consent not recorded")
	}
	h.site.copies = false
	h.site.stageSaves = false
	conflict("/api/agents/issue", `{"name":"stale","read":true,"workspacePolicy":"key-v1"}`)
	conflict("/api/agents/update", fmt.Sprintf(`{"id":"%s","revision":%d,"read":true,"workspacePolicy":"key-v1"}`, home.ID, home.Revision))
	conflict("/agents/issue", issue+"&workspacePolicy=key-v1")
	conflict("/agents/update", fmt.Sprintf("csrf=%s&id=%s&revision=%d&read=on&workspacePolicy=key-v1", csrf(token), home.ID, home.Revision))
	key("home", home.Permissions)
	request("/agents/update", fmt.Sprintf("csrf=%s&id=%s&revision=%d&read=on&execute=on&retain=on", csrf(token), home.ID, home.Revision), 303)
	key("home", agents.Permissions{Read: true})
	request("/agents/revoke", update+"&workspacePolicy=key-v1", 303)
	h.site.copies = true
	request("/api/agents/revoke", fmt.Sprintf(`{"id":"%s"}`, home.ID), 200)
	if keys, err := h.site.keys.List(ctx, u.ID); err != nil || len(keys) != 0 {
		t.Fatal("unexpected keys after revocation", err)
	}
}
