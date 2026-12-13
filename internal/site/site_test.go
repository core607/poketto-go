package site_test

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"html"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/core607/poketto-go/internal/site"
	"github.com/core607/poketto-go/internal/testdb"
)

const testPassword = "a-long-test-password"

func TestPrivateNotebookWorkflow(t *testing.T) {
	ctx, pool := testdb.Open(t)
	root := t.TempDir()
	start := func() *httptest.Server {
		handler, err := site.New(ctx, pool, root)
		if err != nil {
			t.Fatalf("start the notebook: %v", err)
		}
		server := httptest.NewServer(handler)
		t.Cleanup(server.Close)
		return server
	}
	server := start()
	alice := newBrowser(t, server.URL)
	guest := newBrowser(t, server.URL)

	signup := alice.get(t, "/register", http.StatusOK)
	credentials := url.Values{"username": {"Alice"}, "password": {testPassword}}
	alice.form(t, "/register", credentials, http.StatusForbidden)
	credentials.Set("csrf", formFields(t, signup.body, "csrf").Get("csrf"))
	requireRedirect(t, alice.form(t, "/register", credentials, http.StatusSeeOther), "/")

	otherTab := newBrowser(t, server.URL)
	otherTab.authenticate(t, "/login", "alice")
	bob := newBrowser(t, server.URL)
	bob.authenticate(t, "/register", "Bob")

	draft := formFields(t, alice.get(t, "/new", http.StatusOK).body, "csrf")
	draft.Set("title", "Rejected draft")
	alice.form(t, "/save", draft, http.StatusBadRequest)
	alice.save(t, draft, []byte("not an image"), http.StatusUnprocessableEntity)
	alice.save(t, url.Values{"title": {"Missing CSRF"}}, nil, http.StatusForbidden)
	excludes(t, alice.get(t, "/", http.StatusOK).body, "Rejected draft", "Missing CSRF")

	var pngBytes bytes.Buffer
	if err := png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(pngBytes.Bytes()))
	mediaPath := "/media/" + digest
	draft.Set("title", " ")
	alice.save(t, draft, pngBytes.Bytes(), http.StatusUnprocessableEntity)
	alice.get(t, mediaPath, http.StatusNotFound)
	title := "Alice's private <draft>"
	body := "plain & literal </textarea><strong>text</strong>"
	draft.Set("title", title)
	draft.Set("body", body)
	draft.Set("message", "First version")
	saved := alice.save(t, draft, pngBytes.Bytes(), http.StatusSeeOther)
	noteURL, err := url.Parse(saved.header.Get("Location"))
	if err != nil || noteURL.IsAbs() || noteURL.Host != "" || !strings.HasPrefix(noteURL.Path, "/notes/") || noteURL.Query().Get("result") != "saved" {
		t.Fatal("save did not redirect to a new note")
	}
	notePath := noteURL.Path
	historyPath := notePath + "/history"
	edit := alice.get(t, notePath, http.StatusOK)
	includes(t, edit.body, html.EscapeString(title), html.EscapeString(body), mediaPath)
	excludes(t, edit.body, title, body)
	includes(t, alice.get(t, "/", http.StatusOK).body, notePath, html.EscapeString(title))
	requireImage(t, alice.get(t, mediaPath, http.StatusOK), pngBytes.Bytes())
	first := formFields(t, edit.body, "csrf", "id", "revision")
	firstRevision := first.Get("revision")
	oldTab := formFields(t, otherTab.get(t, notePath, http.StatusOK).body, "csrf", "id", "revision")

	t.Run("private routes", func(t *testing.T) {
		for _, path := range []string{"/", notePath, historyPath} {
			requireRedirect(t, guest.get(t, path, http.StatusSeeOther), "/login")
		}
		guest.get(t, mediaPath, http.StatusUnauthorized)
		guest.save(t, first, nil, http.StatusUnauthorized)
		guest.form(t, "/restore", first, http.StatusUnauthorized)

		bobPage := bob.get(t, "/", http.StatusOK)
		excludes(t, bobPage.body, "Alice", notePath)
		bob.get(t, notePath, http.StatusNotFound)
		bob.get(t, historyPath, http.StatusNotFound)
		bob.get(t, mediaPath, http.StatusNotFound)
		crossAccount := formFields(t, bobPage.body, "csrf")
		crossAccount.Set("id", first.Get("id"))
		crossAccount.Set("revision", firstRevision)
		crossAccount.Set("expected", firstRevision)
		crossAccount.Set("title", "Cross-account edit")
		bob.save(t, crossAccount, nil, http.StatusNotFound)
		bob.form(t, "/restore", crossAccount, http.StatusNotFound)
	})

	alice.get(t, "/notes/malformed-id", http.StatusNotFound)
	alice.get(t, "/media/malformed-digest", http.StatusNotFound)
	alice.get(t, historyPath+"?revision=malformed", http.StatusNotFound)
	first.Set("title", "Second version")
	first.Set("body", "No attachment in the current version")
	first.Set("remove", digest)
	requireRedirect(t, alice.save(t, first, nil, http.StatusSeeOther), notePath+"?result=saved")

	oldTab.Set("title", "Unsaved other-tab draft")
	oldTab.Set("body", "This text should remain available to the editor")
	conflict := otherTab.save(t, oldTab, nil, http.StatusConflict)
	includes(t, conflict.body, oldTab.Get("title"), oldTab.Get("body"))
	second := alice.get(t, notePath, http.StatusOK)
	includes(t, second.body, "Second version")
	excludes(t, second.body, mediaPath, oldTab.Get("title"))

	historicalPath := historyPath + "?revision=" + firstRevision
	historical := alice.get(t, historicalPath, http.StatusOK)
	includes(t, historical.body, html.EscapeString(title), html.EscapeString(body), mediaPath)
	excludes(t, historical.body, title, body)
	staleRestore := formFields(t, historical.body, "csrf", "id", "revision", "expected")

	editSecond := formFields(t, second.body, "csrf", "id", "revision")
	secondRevision := editSecond.Get("revision")
	editSecond.Set("title", "Third version")
	requireRedirect(t, alice.save(t, editSecond, nil, http.StatusSeeOther), notePath+"?result=saved")
	third := formFields(t, alice.get(t, notePath, http.StatusOK).body, "revision")
	thirdRevision := third.Get("revision")
	alice.form(t, "/restore", staleRestore, http.StatusConflict)
	includes(t, alice.get(t, notePath, http.StatusOK).body, "Third version")

	restore := formFields(t, alice.get(t, historicalPath, http.StatusOK).body, "csrf", "id", "revision", "expected")
	restore.Del("csrf")
	alice.form(t, "/restore", restore, http.StatusForbidden)
	restore.Set("csrf", staleRestore.Get("csrf"))
	requireRedirect(t, alice.form(t, "/restore", restore, http.StatusSeeOther), notePath+"?result=restored")
	restored := alice.get(t, notePath, http.StatusOK)
	includes(t, restored.body, html.EscapeString(title), html.EscapeString(body), mediaPath)
	restoredRevision := formFields(t, restored.body, "revision").Get("revision")

	server.Close()
	server = start()
	alice.base, otherTab.base, guest.base = server.URL, server.URL, server.URL
	persisted := alice.get(t, historyPath, http.StatusOK)
	includes(t, persisted.body, html.EscapeString(title), mediaPath, "第 4 版", "恢复历史版本", "First version")
	for _, revision := range []string{firstRevision, secondRevision, thirdRevision, restoredRevision} {
		includes(t, persisted.body, historyPath+"?revision="+revision)
	}
	if count := strings.Count(persisted.body, historyPath+"?revision="); count != 4 {
		t.Fatalf("expected three saves and a restore in history, got %d revisions", count)
	}
	includes(t, alice.get(t, historyPath+"?revision="+secondRevision, http.StatusOK).body, "Second version")
	includes(t, alice.get(t, historicalPath, http.StatusOK).body, html.EscapeString(body), mediaPath)
	requireImage(t, alice.get(t, mediaPath, http.StatusOK), pngBytes.Bytes())

	origin, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	oldCookies := alice.client.Jar.Cookies(origin)
	if len(oldCookies) == 0 {
		t.Fatal("authenticated browser had no session cookie to replay")
	}
	logout := formFields(t, persisted.body, "csrf")
	requireRedirect(t, alice.form(t, "/logout", logout, http.StatusSeeOther), "/login")
	requireRedirect(t, alice.get(t, notePath, http.StatusSeeOther), "/login")
	guest.client.Jar.SetCookies(origin, oldCookies)
	requireRedirect(t, guest.get(t, notePath, http.StatusSeeOther), "/login")
	otherTab.get(t, notePath, http.StatusOK)
}

type browser struct {
	base   string
	client *http.Client
}

type response struct {
	header http.Header
	body   string
}

func newBrowser(t *testing.T, base string) *browser {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{
		Jar:     jar,
		Timeout: 15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return &browser{base: base, client: client}
}

func (b *browser) authenticate(t *testing.T, path, username string) {
	t.Helper()
	form := formFields(t, b.get(t, path, http.StatusOK).body, "csrf")
	form.Set("username", username)
	form.Set("password", testPassword)
	requireRedirect(t, b.form(t, path, form, http.StatusSeeOther), "/")
}

func (b *browser) get(t *testing.T, path string, status int) response {
	t.Helper()
	return b.request(t, http.MethodGet, path, "", nil, status)
}

func (b *browser) form(t *testing.T, path string, form url.Values, status int) response {
	t.Helper()
	return b.request(t, http.MethodPost, path, "application/x-www-form-urlencoded", strings.NewReader(form.Encode()), status)
}

func (b *browser) save(t *testing.T, form url.Values, picture []byte, status int) response {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for name, values := range form {
		for _, value := range values {
			if err := writer.WriteField(name, value); err != nil {
				t.Fatal(err)
			}
		}
	}
	if picture != nil {
		file, err := writer.CreateFormFile("images", "attachment.png")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write(picture); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return b.request(t, http.MethodPost, "/save", writer.FormDataContentType(), &body, status)
}

func (b *browser) request(t *testing.T, method, path, contentType string, body io.Reader, status int) response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, b.base+path, body)
	if err != nil {
		t.Fatal(err)
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("Origin", b.base)
	}
	res, err := b.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != status {
		t.Fatalf("%s %s returned %d, want %d", method, path, res.StatusCode, status)
	}
	content, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response{header: res.Header, body: string(content)}
}

func formFields(t *testing.T, body string, fields ...string) url.Values {
	t.Helper()
	values := make(url.Values, len(fields))
	for _, field := range fields {
		pattern := regexp.MustCompile(`name="` + regexp.QuoteMeta(field) + `"\s+value="([^"]+)"`)
		match := pattern.FindStringSubmatch(body)
		if len(match) == 0 {
			t.Fatalf("missing populated form field %q", field)
		}
		values.Set(field, html.UnescapeString(match[1]))
	}
	return values
}

func requireRedirect(t *testing.T, r response, want string) {
	t.Helper()
	if location := r.header.Get("Location"); location != want {
		t.Fatalf("redirected to %q, want %q", location, want)
	}
}

func requireImage(t *testing.T, r response, want []byte) {
	t.Helper()
	if r.header.Get("Content-Type") != "image/png" || r.body != string(want) {
		t.Fatal("media response lost the original PNG bytes or MIME type")
	}
}

func includes(t *testing.T, body string, values ...string) {
	t.Helper()
	for _, value := range values {
		if !strings.Contains(body, value) {
			t.Fatalf("response omitted %q", value)
		}
	}
}

func excludes(t *testing.T, body string, values ...string) {
	t.Helper()
	for _, value := range values {
		if strings.Contains(body, value) {
			t.Fatalf("response unexpectedly included %q", value)
		}
	}
}
