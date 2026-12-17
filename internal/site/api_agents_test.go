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
	if !strings.Contains(request("/agents", "", 200), "仍可管理钥匙") {
		t.Fatal("missing workspace availability notice")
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
	if !strings.Contains(settings, `"needsReview":true`) || !strings.Contains(page, "请重新保存权限") || !strings.Contains(page, "sb save") {
		t.Fatal("missing consent notice")
	}
	key("desk", old.Permissions)
	request("/api/agents/issue", `{"name":"empty"}`, 422)
	request("/api/agents/issue", `{"name":"media","media":true}`, 422)
	request("/api/agents/issue", `{"name":"draft","draft":true}`, 422)
	request("/api/agents/update", fmt.Sprintf(`{"id":"%s","revision":%d,"read":true}`, old.ID, old.Revision), 200)
	key("desk", agents.Permissions{Read: true, Workspace: true})
	request("/agents/issue", "csrf="+csrf(token)+"&name=home&profile=on", 201)
	home := key("home", agents.Permissions{Profile: true, Workspace: true})
	if strings.Contains(request("/api/agents", "", 200), `"needsReview":true`) {
		t.Fatal("consent not recorded")
	}
	h.site.copies = false
	h.site.stageSaves = false
	request("/agents/update", fmt.Sprintf("csrf=%s&id=%s&revision=%d&read=on&execute=on&retain=on", csrf(token), home.ID, home.Revision), 303)
	key("home", agents.Permissions{Read: true})
}
