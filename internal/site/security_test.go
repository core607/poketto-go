package site

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/core607/poketto-go/internal/account"
	"github.com/core607/poketto-go/internal/agents"
	"github.com/core607/poketto-go/internal/testdb"
)

func TestProxyAndCopySettings(t *testing.T) {
	ctx, db := testdb.Open(t)
	t.Setenv("POKETTO_PUBLIC_URL", "http://notes.example")
	root := t.TempDir()
	if _, err := New(ctx, db, root); err == nil {
		t.Fatal("public URL requires TLS")
	}
	t.Setenv("POKETTO_PUBLIC_URL", "https://notes.example")
	t.Setenv("POKETTO_SANDCRAB_SOCKET", "")
	t.Setenv("POKETTO_COPY_STORAGE", "on")
	if _, err := New(ctx, db, root); err == nil {
		t.Fatal("accepted copies without a sandbox")
	}
	t.Setenv("POKETTO_SANDCRAB_NODES", `[{"id":"a","socket":"/run/a.sock","profile":"tools"}]`)
	t.Setenv("POKETTO_SANDCRAB_STATE", root)
	t.Setenv("POKETTO_SANDCRAB_PROFILE", "tools")
	if _, err := New(ctx, db, root); err == nil {
		t.Fatal("mixed single and routed profiles")
	}
	t.Setenv("POKETTO_SANDCRAB_PROFILE", "")
	t.Setenv("POKETTO_COPY_STORAGE", "")
	if _, err := New(ctx, db, root); err == nil {
		t.Fatal("routed without copy storage")
	}
	t.Setenv("POKETTO_SANDCRAB_NODES", "")
	t.Setenv("POKETTO_SANDCRAB_STATE", "")
	h, err := New(ctx, db, root)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		method, url, origin string
		status              int
	}{
		{"GET", "http://notes.example/login", "", 200},
		{"GET", "http://127.0.0.1/login", "", 403},
		{"GET", "http://notes.example.evil/login", "", 403},
		{"POST", "http://notes.example/mcp", "https://other.example", 403},
		{"POST", "http://notes.example/mcp", "https://notes.example", 401},
	} {
		r := httptest.NewRequest(tc.method, tc.url, nil)
		r.Header.Set("X-Forwarded-Host", "notes.example")
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		out := httptest.NewRecorder()
		h.ServeHTTP(out, r)
		if out.Code != tc.status {
			t.Fatalf("%s %s status %d", tc.method, tc.url, out.Code)
		}
		if tc.status == 200 {
			cookies := out.Result().Cookies()
			if len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly {
				t.Fatal("proxy cookie lacks transport protection")
			}
		}
	}
}

type revokingReader struct {
	*bytes.Reader
	before func()
}

func (r *revokingReader) Read(p []byte) (int, error) {
	if r.before != nil {
		r.before()
		r.before = nil
	}
	return r.Reader.Read(p)
}

func TestRevokedWhileReadingRequest(t *testing.T) {
	ctx, db := testdb.Open(t)
	h, err := New(ctx, db, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	users, err := account.New(ctx, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	owner, _, err := users.Register(ctx, "Revocation", "a test password")
	if err != nil {
		t.Fatal(err)
	}
	keys, err := agents.New(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	token, err := keys.Issue(ctx, owner.ID, "client", agents.Permissions{Read: true})
	if err != nil {
		t.Fatal(err)
	}
	key, err := keys.Resolve(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	body := &revokingReader{Reader: bytes.NewReader([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"repo_exec","arguments":{}}}`)), before: func() {
		if err := keys.Revoke(ctx, owner.ID, key.ID); err != nil {
			t.Fatal(err)
		}
	}}
	r := httptest.NewRequest("POST", "http://127.0.0.1/mcp", body)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("MCP-Protocol-Version", "2025-11-25")
	out := httptest.NewRecorder()
	h.ServeHTTP(out, r)
	if body.before != nil || out.Code != 200 || !strings.Contains(out.Body.String(), agents.ErrDenied.Error()) {
		t.Fatalf("in-flight revocation was not enforced: status %d, response %.250s", out.Code, out.Body.String())
	}
}
