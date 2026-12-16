//go:build recovery

package site_test

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/core607/poketto-go/internal/site"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The backup CLI operates on whole databases. Only use freshly created
// databases on a disposable cluster, never the ordinary test schema.
func TestOfflineRecovery(t *testing.T) {
	for _, key := range []string{"PGHOST", "PGPORT", "PGUSER"} {
		if os.Getenv(key) == "" {
			t.Fatalf("set %s for a disposable PostgreSQL cluster", key)
		}
	}
	for _, key := range []string{"PGSERVICE", "PGHOSTADDR", "PGOPTIONS"} {
		if os.Getenv(key) != "" {
			t.Fatalf("unset %s for the recovery drill", key)
		}
	}
	for _, key := range []string{"POKETTO_PUBLIC_URL", "POKETTO_SANDCRAB_SOCKET", "POKETTO_COPY_STORAGE", "POKETTO_SB_SAVES"} {
		t.Setenv(key, "")
	}
	python := "python3"
	if os.PathSeparator == '\\' {
		python = "python"
	}
	run := func(name string, args ...string) {
		t.Helper()
		if out, err := exec.Command(name, args...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", name, err, out)
		}
	}
	newDB := func() {
		name := "poketto_drill_" + strings.ToLower(rand.Text())
		run("createdb", name)
		t.Cleanup(func() { run("dropdb", name) })
		t.Setenv("PGDATABASE", name)
	}

	start := func(root string) *httptest.Server {
		pool, err := pgxpool.New(t.Context(), "")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Close)
		handler, err := site.New(t.Context(), pool, root)
		if err != nil {
			t.Fatal(err)
		}
		server := httptest.NewServer(handler)
		t.Cleanup(server.Close)
		return server
	}

	newDB()
	source := t.TempDir()
	server := start(source)
	owner := newBrowser(t, server.URL)
	owner.authenticate(t, "/register", "Writer")
	token, session := grantAgent(t, owner, "read")
	session.Close()

	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(picture.Bytes()))
	draft := formFields(t, owner.get(t, "/new", 200).body, "csrf")
	draft.Set("title", "Original work")
	note := communityRedirectPath(t, owner.save(t, draft, picture.Bytes(), 303))
	publish := strings.Replace(note, "/notes/", "/publish/", 1)
	form := formFields(t, owner.get(t, publish, 200).body, "csrf", "revision", "version")
	form.Set("include_image", digest)
	post := communityRedirectPath(t, owner.form(t, publish, form, 303))
	edit := formFields(t, owner.get(t, note, 200).body, "csrf", "id", "revision")
	edit.Set("title", "Unpublished changes")
	edit.Set("remove", digest)
	owner.save(t, edit, nil, 303)
	reader := newBrowser(t, server.URL)
	reader.authenticate(t, "/register", "Reader")
	reader.apiPost(t, "/api/posts/"+strings.TrimPrefix(post, "/p/")+"/like", args{"version": 1, "enabled": true}, 200)
	owner.apiPost(t, "/api/inbox/read", args{"id": ""}, 200)
	server.Close()

	archive := filepath.Join(t.TempDir(), "backup")
	restored := filepath.Join(t.TempDir(), "restored")
	cli := filepath.Join("..", "..", "scripts", "backup.py")
	run(python, cli, "backup", "--data-dir", source, "--backup-dir", archive)
	newDB()
	run(python, cli, "restore", "--data-dir", restored, "--backup-dir", archive)

	target := start(restored)
	owner.base = target.URL
	requireRedirect(t, owner.get(t, note, 303), "/login")
	agent := newBrowser(t, target.URL)
	agent.client.Transport = agentTransport{token}
	agent.get(t, "/mcp", http.StatusUnauthorized)
	owner.authenticate(t, "/login", "Writer")
	includes(t, owner.get(t, note, 200).body, "Unpublished changes")
	includes(t, owner.get(t, "/api/inbox", 200).body, `"kind":"like"`, `"read":true`, `"unread":0`)
	history := owner.get(t, note+"/history?revision="+edit.Get("revision"), 200)
	includes(t, history.body, "Original work", "/media/"+digest)
	requireImage(t, owner.get(t, "/media/"+digest, 200), picture.Bytes())
	guest := newBrowser(t, target.URL)
	public := guest.get(t, post, 200)
	includes(t, public.body, "Original work")
	excludes(t, public.body, "Unpublished changes")
	requireImage(t, guest.get(t, post+"/image/0?v=1", 200), picture.Bytes())
}
