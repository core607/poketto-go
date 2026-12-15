package site_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/core607/poketto-go/internal/site"
	"github.com/core607/poketto-go/internal/testdb"
)

func ownerServer(t *testing.T) string {
	t.Helper()
	ctx, db := testdb.Open(t)
	handler, err := site.New(ctx, db, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server.URL
}

func decodeOwner[T any](t *testing.T, raw string) T {
	t.Helper()
	var result T
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

type savedVersion struct{ ID, Revision string }

func (b *browser) saveAPI(t *testing.T, fields map[string]string, status int, images ...[]byte) savedVersion {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for k, v := range fields {
		if err := form.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	for _, data := range images {
		part, err := form.CreateFormFile("images", "photo.png")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	token := decodeOwner[struct{ CSRF string }](t, b.get(t, "/api/session", 200).body)
	req, err := http.NewRequestWithContext(t.Context(), "POST", b.base+"/api/notes/save", &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", b.base)
	req.Header.Set("X-CSRF-Token", token.CSRF)
	req.Header.Set("Content-Type", form.FormDataContentType())
	response, err := b.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != status {
		t.Fatalf("save got %d, want %d", response.StatusCode, status)
	}
	var v savedVersion
	if status == 200 {
		if err := json.NewDecoder(response.Body).Decode(&v); err != nil || v.ID == "" || v.Revision == "" {
			t.Fatal("missing saved revision", err)
		}
	}
	return v
}

func TestOwnerAPIPrivatePublication(t *testing.T) {
	base := ownerServer(t)
	owner, other, guest := newBrowser(t, base), newBrowser(t, base), newBrowser(t, base)
	for b, name := range map[*browser]string{owner: "Alice", other: "Bob"} {
		b.apiPost(t, "/api/register", args{"username": name, "password": testPassword}, 200)
	}
	var private, shared bytes.Buffer
	for width, buf := range map[int]*bytes.Buffer{1: &private, 2: &shared} {
		if err := png.Encode(buf, image.NewRGBA(image.Rect(0, 0, width, 2))); err != nil {
			t.Fatal(err)
		}
	}
	hidden := fmt.Sprintf("%x", sha256.Sum256(private.Bytes()))
	selected := fmt.Sprintf("%x", sha256.Sum256(shared.Bytes()))
	first := owner.saveAPI(t, map[string]string{"title": "Trip", "body": "Original draft", "description": "Coast", "kind": "album"}, 200, private.Bytes(), shared.Bytes())
	path := "/api/notes/" + first.ID
	includes(t, owner.get(t, path, 200).body, hidden, selected, "Coast", "album")
	results := owner.get(t, "/api/notes?q=ORIGINAL", 200).body
	includes(t, results, first.ID)
	excludes(t, results, "Original draft")
	excludes(t, other.get(t, "/api/notes?q=Original", 200).body, first.ID)
	guest.get(t, path, 401)
	other.get(t, path, 404)
	other.get(t, path+"/history", 404)
	other.get(t, "/media/"+hidden, 404)
	requireImage(t, owner.get(t, "/media/"+hidden, 200), private.Bytes())
	publish := args{"revision": first.Revision, "attachments": []string{selected}, "confirm": true}
	other.apiPost(t, path+"/publish", publish, 404)
	owner.apiPost(t, path+"/publish", args{"revision": first.Revision, "attachments": []string{selected}}, 422)
	post := decodeOwner[struct {
		ID      string
		Version int
	}](t, owner.apiPost(t, path+"/publish", publish, 200))
	public := "/api/posts/" + post.ID
	imagePath := public + "/image/0?v=1"
	checkSnapshot := func() {
		t.Helper()
		body := guest.get(t, public, 200).body
		includes(t, body, "Original draft", imagePath)
		excludes(t, body, first.ID, hidden, selected, "Private changes")
		requireImage(t, guest.get(t, imagePath, 200), shared.Bytes())
		guest.get(t, public+"/image/1?v=1", 404)
	}
	checkSnapshot()
	owner.apiPost(t, path+"/publish", publish, 409)
	edit := map[string]string{"id": first.ID, "revision": first.Revision, "title": "Changed", "kind": "album", "body": "Private changes", "remove": selected}
	other.saveAPI(t, edit, 404)
	second := owner.saveAPI(t, edit, 200)
	owner.saveAPI(t, edit, 409)
	owner.apiPost(t, path+"/publish", publish, 409)
	checkSnapshot()
	restore := args{"revision": first.Revision, "expected": first.Revision}
	owner.apiPost(t, path+"/restore", restore, 409)
	current := owner.get(t, path, 200).body
	includes(t, current, "Private changes", second.Revision)
	if images := decodeOwner[struct{ Attachments []string }](t, current).Attachments; len(images) != 1 || images[0] != hidden {
		t.Fatal("private edit retained the removed attachment")
	}
	includes(t, owner.get(t, path+"?revision="+first.Revision, 200).body, "Original draft", selected)
	restore["expected"] = second.Revision
	other.apiPost(t, path+"/restore", restore, 404)
	latest := decodeOwner[savedVersion](t, owner.apiPost(t, path+"/restore", restore, 200))
	if latest.Revision == "" || latest.Revision == first.Revision || latest.Revision == second.Revision {
		t.Fatal("restore did not append a revision")
	}
	includes(t, owner.get(t, path+"/history", 200).body, first.Revision, second.Revision, latest.Revision)
	includes(t, owner.get(t, path, 200).body, "Original draft", hidden, selected)
	owner.apiPost(t, public+"/unpublish", args{"version": post.Version}, 200)
	guest.get(t, public, 404)
	guest.get(t, imagePath, 404)
	requireImage(t, owner.get(t, "/media/"+selected, 200), shared.Bytes())
}

func TestOwnerAPIRegistrationAndOrigin(t *testing.T) {
	b := newBrowser(t, ownerServer(t))
	b.get(t, "/api/admission", 401)
	b.apiPost(t, "/api/register", args{"username": "Alice", "password": testPassword}, 200)
	token := decodeOwner[struct{ CSRF string }](t, b.get(t, "/api/session", 200).body)
	for _, pair := range [][2]string{{b.base, ""}, {"", token.CSRF}, {"https://unrelated.example", token.CSRF}} {
		req, err := http.NewRequestWithContext(t.Context(), "POST", b.base+"/api/logout", strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", pair[0])
		req.Header.Set("X-CSRF-Token", pair[1])
		res, err := b.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 403 {
			t.Fatalf("unverified logout returned %d", res.StatusCode)
		}
	}
	b.get(t, "/api/notes", 200)
	b.get(t, "/api/admission", 204)
	b.apiPost(t, "/api/logout", args{}, 200)
	b.get(t, "/api/admission", 401)
	b.get(t, "/api/notes", 401)
	t.Setenv("POKETTO_REGISTRATION", "closed")
	guest := newBrowser(t, ownerServer(t))
	includes(t, guest.get(t, "/api/session", 200).body, `"registration":false`)
	guest.apiPost(t, "/api/register", args{"username": "Visitor", "password": testPassword}, 403)
	guest.get(t, "/register", 404)
}

func TestWebGatewayIsolation(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/discover" || r.Method != "GET" || r.Header.Get("Rsc") != "1" {
			t.Errorf("unexpected request to page server: %s %s", r.Method, r.URL.Path)
		}
		for _, key := range []string{"Cookie", "Authorization", "X-CSRF-Token", "X-Forwarded-Host"} {
			if r.Header.Get(key) != "" {
				t.Errorf("forwarded %s", key)
			}
		}
		w.Header().Set("Set-Cookie", "sample=upstream")
		w.Header().Set("Content-Security-Policy", "default-src *")
		io.WriteString(w, "page")
	}))
	defer upstream.Close()
	t.Setenv("POKETTO_WEB_URL", upstream.URL)
	base := ownerServer(t)
	b := newBrowser(t, base)
	b.get(t, "/api/session", 200)
	b.get(t, "/mcp", 401)
	b.get(t, "/media/unknown", 401)
	b.form(t, "/discover", nil, 405)
	b.apiPost(t, "/api/register", args{"username": "Alice", "password": testPassword}, 200)
	req, err := http.NewRequestWithContext(t.Context(), "GET", base+"/discover", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Rsc", "1")
	req.Header.Set("Authorization", "Bearer synthetic")
	req.Header.Set("X-CSRF-Token", "test")
	req.Header.Set("X-Forwarded-Host", "example.invalid")
	res, err := b.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil || string(raw) != "page" || res.Header.Get("Set-Cookie") != "" || !strings.Contains(res.Header.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatal("gateway failed to isolate the page response")
	}
	ctx, db := testdb.Open(t)
	for _, url := range []string{"http://192.0.2.1:80", "http://user@127.0.0.1:18796", "http://127.0.0.1:3000/subpath"} {
		t.Setenv("POKETTO_WEB_URL", url)
		if _, err := site.New(ctx, db, t.TempDir()); err == nil {
			t.Fatal("unexpected page server address accepted")
		}
	}
}
