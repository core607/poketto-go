package site_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/core607/poketto-go/internal/community"
	"github.com/core607/poketto-go/internal/site"
	"github.com/core607/poketto-go/internal/testdb"
)

func (b *browser) apiPost(t *testing.T, path string, payload any, status int) string {
	t.Helper()
	var session struct{ CSRF string }
	if err := json.Unmarshal([]byte(b.get(t, "/api/session", 200).body), &session); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, b.base+path, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", b.base)
	request.Header.Set("X-CSRF-Token", session.CSRF)
	response, err := b.client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != status {
		t.Fatalf("POST %s returned %d, want %d", path, response.StatusCode, status)
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func TestCommunityJSONPermissions(t *testing.T) {
	ctx, pool := testdb.Open(t)
	handler, err := site.New(ctx, pool, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	alice, bob, guest := newBrowser(t, server.URL), newBrowser(t, server.URL), newBrowser(t, server.URL)
	alice.authenticate(t, "/register", "Alice")
	bob.authenticate(t, "/register", "Bob")
	for _, path := range []string{"/api/feed?mode=saved", "/api/feed?mode=following", "/api/inbox", "/api/profile", "/api/authors?following=1"} {
		guest.get(t, path, 401)
	}
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(picture.Bytes()))
	form := formFields(t, alice.get(t, "/new", 200).body, "csrf")
	form.Set("title", "Station")
	form.Set("body", "By the sea")
	source := strings.TrimPrefix(communityRedirectPath(t, alice.save(t, form, picture.Bytes(), 303)), "/notes/")
	publish := "/publish/" + source
	form = formFields(t, alice.get(t, publish, 200).body, "csrf", "version", "revision")
	form.Set("include_image", digest)
	id := strings.TrimPrefix(communityRedirectPath(t, alice.form(t, publish, form, 303)), "/p/")
	path := "/api/posts/" + id
	imagePath := path + "/image/0?v=1"
	for _, url := range []string{"/api/feed", "/api/feed?mode=edition", "/api/search?q=Station", "/api/search?q=笔记", "/api/users/Alice?kind=original", path} {
		response := guest.get(t, url, 200).body
		excludes(t, response, source, digest, form.Get("revision"), "sourceId")
		includes(t, response, imagePath, "Station", `"games":[]`, `"mine":false`)
	}
	requireImage(t, guest.get(t, imagePath, 200), picture.Bytes())
	includes(t, alice.get(t, path, 200).body, source, `"mine":true`)
	guest.get(t, path+"/image/0?v=2", 404)
	version := map[string]int{"version": 1}
	enable := map[string]any{"version": 1, "enabled": true}
	guest.apiPost(t, path+"/like", enable, 401)
	bob.apiPost(t, path+"/unpublish", version, 404)
	bob.apiPost(t, "/api/users/Alice/follow", map[string]bool{"enabled": true}, 200)
	for _, action := range []string{"like", "save", "repost"} {
		bob.apiPost(t, path+"/"+action, enable, 200)
	}
	bob.apiPost(t, path+"/comments", map[string]any{"body": "A comment", "version": 1}, 200)
	detail := bob.get(t, path, 200).body
	includes(t, detail, `"followed":true`, `"liked":true`, `"saved":true`, `"reposted":true`, `"canDelete":true`)
	excludes(t, detail, source, digest)
	comment := regexp.MustCompile(`"id":"([a-f0-9]{32})","author":`).FindStringSubmatch(detail)
	if len(comment) != 2 {
		t.Fatal("missing comment")
	}
	includes(t, alice.get(t, "/api/inbox", 200).body, `"unread":4`, "A comment")
	alice.apiPost(t, "/api/inbox/read", map[string]string{"id": ""}, 200)
	includes(t, alice.get(t, "/api/inbox", 200).body, `"unread":0`)
	bob.apiPost(t, path+"/comments/"+comment[1]+"/delete", struct{}{}, 200)
	excludes(t, alice.get(t, "/api/inbox", 200).body, "A comment")
	includes(t, bob.get(t, "/api/feed?mode=saved", 200).body, "Station")
	includes(t, guest.get(t, "/api/users/Bob?kind=repost", 200).body, "Alice", `"reposter":{"username":"Bob"`)
	excludes(t, guest.get(t, "/api/users/Bob?kind=original", 200).body, "Station")
	var copy struct{ ID string }
	if err := json.Unmarshal([]byte(bob.apiPost(t, path+"/remix", version, 200)), &copy); err != nil {
		t.Fatal(err)
	}
	includes(t, bob.get(t, "/notes/"+copy.ID, 200).body, "@Alice", "/p/"+id)
	excludes(t, alice.get(t, "/api/inbox", 200).body, "remix", copy.ID)
	alice.apiPost(t, path+"/unpublish", version, 200)
	guest.get(t, imagePath, 404)
	guest.get(t, path, 404)
	excludes(t, bob.get(t, "/api/feed?mode=saved", 200).body, "Station")
	excludes(t, guest.get(t, "/api/users/Bob", 404).body, "Station")
	requireImage(t, bob.get(t, "/media/"+digest, 200), picture.Bytes())
}

func TestCommunityBotIdentity(t *testing.T) {
	ctx, pool := testdb.Open(t)
	handler, err := site.New(ctx, pool, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	alice, bob, guest := newBrowser(t, server.URL), newBrowser(t, server.URL), newBrowser(t, server.URL)
	alice.apiPost(t, "/api/register", args{"username": "Alice", "password": testPassword, "isBot": true}, 400)
	alice.authenticate(t, "/register", "Alice")
	bob.authenticate(t, "/register", "Bob")
	settings := args{"displayName": "Bot", "confirm": true, "revision": 0, "picks": nil, "isBot": true}
	alice.apiPost(t, "/api/profile", settings, 400)
	delete(settings, "isBot")
	alice.apiPost(t, "/api/profile", settings, 200)
	alice.apiPost(t, "/api/profile/share", args{"revision": 1, "enabled": true, "confirm": true}, 200)
	includes(t, alice.get(t, "/api/session", 200).body, `"displayName":"Bot"`, `"isBot":false`)
	const badge = `<small class="bot-badge">Bot</small>`
	excludes(t, guest.get(t, "/u/Alice", 200).body, badge)

	note := alice.saveAPI(t, map[string]string{"title": "Station", "kind": "note", "body": "Hello"}, 200)
	publish := args{"revision": note.Revision, "confirm": true, "allowRepost": true}
	id := decodeOwner[struct{ ID string }](t, alice.apiPost(t, "/api/notes/"+note.ID+"/publish", publish, 200)).ID
	path := "/api/posts/" + id
	bob.apiPost(t, path+"/repost", args{"version": 1, "enabled": true}, 200)
	bob.apiPost(t, path+"/comments", args{"version": 1, "body": "Hi"}, 200)

	// Change the account after publication and interaction, without refreshing the snapshots.
	mark := func(username string) {
		t.Helper()
		if _, err := pool.Exec(ctx, "UPDATE poketto_users SET is_bot=(username=$1)", username); err != nil {
			t.Fatal(err)
		}
	}
	mark("Alice")
	settings["revision"], settings["isBot"] = 2, false
	alice.apiPost(t, "/api/profile", settings, 400)
	delete(settings, "isBot")
	settings["displayName"] = "Writer"
	alice.apiPost(t, "/api/profile", settings, 200)
	includes(t, alice.get(t, "/api/session", 200).body, `"displayName":"Writer"`, `"isBot":true`)
	for _, url := range []string{"/api/users/Alice", "/api/world/Alice", "/api/search?q=Alice"} {
		if body := guest.get(t, url, 200).body; strings.Count(body, `"isBot":true`) != 2 {
			t.Fatalf("%s should mark both the profile and the post author", url)
		}
	}
	includes(t, guest.get(t, "/world/Alice", 200).body, "<h1>Writer "+badge)
	includes(t, guest.get(t, "/discover", 200).body, "Writer "+badge)

	type identity struct {
		Username string
		IsBot    *bool
	}
	type post struct{ Author, Reposter identity }
	checkRepost := func(authorBot bool) {
		t.Helper()
		profile := decodeOwner[struct{ Posts community.Page[post] }](t, guest.get(t, "/api/users/Bob?kind=repost", 200).body)
		if len(profile.Posts.Items) != 1 {
			t.Fatal("missing repost")
		}
		a, r := profile.Posts.Items[0].Author, profile.Posts.Items[0].Reposter
		if a.Username != "Alice" || r.Username != "Bob" || a.IsBot == nil || r.IsBot == nil || *a.IsBot != authorBot || *r.IsBot == authorBot {
			t.Fatal("original author and reposter must carry independent account flags")
		}
	}
	checkRepost(true)
	mark("Bob")
	checkRepost(false)
	detail := decodeOwner[struct {
		Post     post
		Comments community.Page[struct{ Author identity }]
	}](t, guest.get(t, path, 200).body)
	if detail.Post.Author.IsBot == nil || *detail.Post.Author.IsBot || len(detail.Comments.Items) != 1 {
		t.Fatal("expected an unmarked author and one comment")
	}
	commenter := detail.Comments.Items[0].Author
	if commenter.Username != "Bob" || commenter.IsBot == nil || !*commenter.IsBot {
		t.Fatal("missing bot flag on the commenter")
	}
	includes(t, alice.get(t, "/api/inbox?kind=comment", 200).body, `"isBot":true`)
	includes(t, guest.get(t, "/p/"+id, 200).body, "Bob "+badge)
	excludes(t, guest.get(t, "/discover", 200).body, badge)
}

func TestCommunityJSONCard(t *testing.T) {
	ctx, pool := testdb.Open(t)
	handler, err := site.New(ctx, pool, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	alice, guest := newBrowser(t, server.URL), newBrowser(t, server.URL)
	alice.authenticate(t, "/register", "Alice")
	store, err := community.New(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	var owner string
	if err := pool.QueryRow(ctx, "SELECT id FROM poketto_users WHERE username='Alice'").Scan(&owner); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveProfileDraft(ctx, owner, community.ProfileSettings{Bio: "Only in draft", WorldTheme: "tools"}); err != nil {
		t.Fatal(err)
	}
	includes(t, alice.get(t, "/api/profile", 200).body, `"picks":null`, "Only in draft")
	guest.get(t, "/api/users/Alice", 404)
	posts := []string{}
	for i := range 3 {
		p, err := store.PublishNote(ctx, owner, community.NoteSnapshot{ID: fmt.Sprintf("%032x", i), Revision: strings.Repeat("c", 40), Title: fmt.Sprintf("Work%d", i)}, community.PublishOptions{}, 0)
		if err != nil {
			t.Fatal(err)
		}
		posts = append(posts, p.ID)
	}
	settings := map[string]any{"displayName": "Alice", "worldTheme": "print", "worldIntro": "Card introduction", "revision": 0, "picks": []string{posts[0], posts[2]}}
	alice.apiPost(t, "/api/profile", settings, 422)
	settings["confirm"] = true
	alice.apiPost(t, "/api/profile", settings, 200)
	alice.apiPost(t, "/api/profile", settings, 409)
	includes(t, alice.get(t, "/api/profile", 200).body, `"picks":["`+posts[0]+`","`+posts[2]+`"]`)
	profile := guest.get(t, "/api/users/Alice", 200).body
	includes(t, profile, `"worldTheme":"print"`, "Work1")
	excludes(t, profile, "Only in draft", "Card introduction")
	guest.get(t, "/api/world/Alice", 404)
	includes(t, alice.get(t, "/api/world/Alice", 200).body, "Card introduction")
	share := map[string]any{"revision": 1, "enabled": true}
	alice.apiPost(t, "/api/profile/share", share, 422)
	share["confirm"] = true
	alice.apiPost(t, "/api/profile/share", share, 200)
	world := guest.get(t, "/api/world/Alice", 200).body
	includes(t, world, "Card introduction", "Work0", "Work2")
	excludes(t, world, "Work1", "Only in draft")
	if strings.Index(world, "Work0") > strings.Index(world, "Work2") {
		t.Fatal("manual order changed")
	}
	settings["revision"] = 2
	settings["picks"] = []string{}
	alice.apiPost(t, "/api/profile", settings, 200)
	includes(t, guest.get(t, "/api/world/Alice", 200).body, `"items":[]`)
	share["revision"] = 3
	share["enabled"] = false
	alice.apiPost(t, "/api/profile/share", share, 200)
	guest.get(t, "/api/world/Alice", 404)
	includes(t, guest.get(t, "/api/users/Alice", 200).body, "Work1")
}
