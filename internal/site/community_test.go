package site_test

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"html"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/core607/poketto-go/internal/site"
	"github.com/core607/poketto-go/internal/testdb"
)

func TestCommunityPublishingWorkflow(t *testing.T) {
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

	includes(t, guest.get(t, "/discover", http.StatusOK).body, "还没有公开作品")
	includes(t, guest.get(t, "/discover?feed=following", http.StatusOK).body, "登录后查看关注动态")
	guest.get(t, "/u/Alice", http.StatusNotFound)
	guest.get(t, "/world/Alice", http.StatusNotFound)
	requireRedirect(t, alice.get(t, "/world/Alice", http.StatusSeeOther), "/profile?setup=world#world-settings")
	requireRedirect(t, guest.get(t, "/saved", http.StatusSeeOther), "/login")

	var imageData bytes.Buffer
	if err := png.Encode(&imageData, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(imageData.Bytes()))
	title, firstBody := "Alice's public <snapshot>", "Safe <script>literal</script>"
	draft := formFields(t, alice.get(t, "/new", http.StatusOK).body, "csrf")
	draft.Set("title", title)
	draft.Set("body", firstBody)
	notePath := communityRedirectPath(t, alice.save(t, draft, imageData.Bytes(), http.StatusSeeOther))
	publishPath := strings.Replace(notePath, "/notes/", "/publish/", 1)
	requireRedirect(t, guest.get(t, publishPath, http.StatusSeeOther), "/login")
	bob.get(t, publishPath, http.StatusNotFound)
	excludes(t, guest.get(t, "/discover", http.StatusOK).body, html.EscapeString(title), digest)

	preview := alice.get(t, publishPath, http.StatusOK)
	includes(t, preview.body, html.EscapeString(title), html.EscapeString(firstBody), "/media/"+digest)
	form := formFields(t, preview.body, "csrf", "revision", "version")
	form.Set("include_image", strings.Repeat("a", 64))
	alice.form(t, publishPath, form, http.StatusUnprocessableEntity)
	form.Set("include_image", digest)
	postPath := communityRedirectPath(t, alice.form(t, publishPath, form, http.StatusSeeOther))
	if !strings.HasPrefix(postPath, "/p/") || strings.Contains(postPath, strings.TrimPrefix(notePath, "/notes/")) {
		t.Fatalf("public link exposed the private note ID: %s", postPath)
	}
	post := guest.get(t, postPath, http.StatusOK)
	includes(t, post.body, html.EscapeString(title), html.EscapeString(firstBody))
	excludes(t, post.body, firstBody, digest, notePath)
	imagePath := postPath + "/image/0?v=1"
	requireImage(t, guest.get(t, imagePath, http.StatusOK), imageData.Bytes())
	guest.get(t, postPath+"/image/1?v=1", http.StatusNotFound)
	guest.get(t, postPath+"/image/0?v=2", http.StatusNotFound)
	bob.get(t, "/media/"+digest, http.StatusNotFound)
	includes(t, guest.get(t, "/discover", http.StatusOK).body, html.EscapeString(title))
	guest.get(t, "/world/Alice", http.StatusNotFound)

	profileFields := formFields(t, alice.get(t, "/profile", http.StatusOK).body, "csrf")
	profileFields.Set("name", "Alice's Lantern")
	profileFields.Set("world_enabled", "1")
	profileFields.Set("world_intro", strings.Repeat("松", 1020)+"<a href=\"https://invalid.example/\">safe</a>")
	profileFields.Set("theme", "night")
	profileFields.Set("order", "writing")
	requireRedirect(t, alice.form(t, "/profile", profileFields, http.StatusSeeOther), "/profile?result=saved")
	world := guest.get(t, "/world/Alice", http.StatusOK)
	includes(t, world.body, "world-shell", "theme-night", html.EscapeString(profileFields.Get("world_intro")), postPath)
	excludes(t, world.body, "<a href=\"https://invalid.example/\">safe</a>")
	follow := formFields(t, bob.get(t, "/u/Alice", http.StatusOK).body, "csrf")
	follow.Set("enabled", "1")
	requireRedirect(t, bob.form(t, "/u/Alice/follow", follow, http.StatusSeeOther), "/u/Alice")
	includes(t, bob.get(t, "/discover?feed=following", http.StatusOK).body, postPath)
	follow.Set("enabled", "0")
	requireRedirect(t, bob.form(t, "/u/Alice/follow", follow, http.StatusSeeOther), "/u/Alice")
	excludes(t, bob.get(t, "/discover?feed=following", http.StatusOK).body, postPath)

	action := formFields(t, bob.get(t, postPath, http.StatusOK).body, "csrf", "version")
	action.Set("enabled", "1")
	requireRedirect(t, bob.form(t, postPath+"/bookmark", action, http.StatusSeeOther), postPath)
	includes(t, bob.get(t, "/saved", http.StatusOK).body, postPath)
	excludes(t, alice.get(t, "/saved", http.StatusOK).body, postPath)
	requireRedirect(t, bob.form(t, postPath+"/repost", action, http.StatusSeeOther), postPath)
	reposted := guest.get(t, "/u/Bob", http.StatusOK)
	includes(t, reposted.body, "Bob", "转发了", "Alice&#39;s Lantern", postPath)
	action.Set("body", strings.Repeat("评", 1000))
	requireRedirect(t, bob.form(t, postPath+"/comment", action, http.StatusSeeOther), postPath+"#discussion")
	includes(t, guest.get(t, postPath, http.StatusOK).body, action.Get("body"))
	deleteAction := regexp.MustCompile(regexp.QuoteMeta(postPath) + "/comments/[a-f0-9]{32}/delete")
	ownerView := alice.get(t, postPath, http.StatusOK)
	deletePath := deleteAction.FindString(ownerView.body)
	if deletePath == "" {
		t.Fatal("post owner cannot moderate a comment")
	}
	deleteForm := formFields(t, ownerView.body, "csrf")
	requireRedirect(t, alice.form(t, deletePath, deleteForm, http.StatusSeeOther), postPath+"#discussion")
	excludes(t, guest.get(t, postPath, http.StatusOK).body, action.Get("body"))

	action.Del("body")
	copiedPath := communityRedirectPath(t, bob.form(t, postPath+"/remix", action, http.StatusSeeOther))
	if !strings.HasPrefix(copiedPath, "/notes/") || copiedPath == notePath {
		t.Fatalf("remix did not create a private note: %s", copiedPath)
	}
	copied := bob.get(t, copiedPath, http.StatusOK)
	includes(t, copied.body, html.EscapeString(firstBody), "来源", "@Alice", postPath, "/media/"+digest)
	remixEdit := formFields(t, copied.body, "csrf", "id", "revision")
	remixEdit.Set("title", "Edited copy")
	remixEdit.Set("body", "My version")
	bob.save(t, remixEdit, nil, http.StatusSeeOther)
	includes(t, bob.get(t, "/publish/"+remixEdit.Get("id"), http.StatusOK).body, "My version", "@Alice", postPath)
	requireImage(t, bob.get(t, "/media/"+digest, http.StatusOK), imageData.Bytes())
	guest.get(t, copiedPath, http.StatusSeeOther)
	alice.get(t, copiedPath, http.StatusNotFound)

	stalePreview := formFields(t, alice.get(t, publishPath, http.StatusOK).body, "csrf", "revision", "version")
	nextDraft := formFields(t, alice.get(t, notePath, http.StatusOK).body, "csrf", "id", "revision")
	nextDraft.Set("title", "Private second draft")
	nextDraft.Set("body", "Unreleased idea")
	requireRedirect(t, alice.save(t, nextDraft, nil, http.StatusSeeOther), notePath+"?result=saved")
	alice.form(t, publishPath, stalePreview, http.StatusConflict)
	excludes(t, guest.get(t, postPath, http.StatusOK).body, "Unreleased idea", "Private second draft")
	current := formFields(t, alice.get(t, publishPath, http.StatusOK).body, "csrf", "revision", "version")
	current.Set("no_remix", "1")
	requireRedirect(t, alice.form(t, publishPath, current, http.StatusSeeOther), postPath+"?result=published")
	guest.get(t, imagePath, http.StatusNotFound)
	versionTwo := bob.get(t, postPath, http.StatusOK)
	includes(t, versionTwo.body, "Unreleased idea", "撤销转发")
	excludes(t, versionTwo.body, "改编为私人笔记")
	latestAction := formFields(t, versionTwo.body, "csrf", "version")
	bob.form(t, postPath+"/remix", latestAction, http.StatusForbidden)
	bob.form(t, postPath+"/unpublish", latestAction, http.StatusNotFound)

	ownerAction := formFields(t, alice.get(t, postPath, http.StatusOK).body, "csrf", "version")
	alice.form(t, postPath+"/unpublish", url.Values{"version": ownerAction["version"]}, http.StatusForbidden)
	requireRedirect(t, alice.form(t, postPath+"/unpublish", ownerAction, http.StatusSeeOther), "/discover?result=unpublished")
	guest.get(t, postPath, http.StatusNotFound)
	excludes(t, bob.get(t, "/saved", http.StatusOK).body, postPath)
	excludes(t, guest.get(t, "/discover", http.StatusOK).body, "Unreleased idea", postPath)
	includes(t, alice.get(t, notePath+"/history", http.StatusOK).body, "Unreleased idea")
	includes(t, bob.get(t, copiedPath, http.StatusOK).body, "My version", postPath)
	includes(t, bob.get(t, copiedPath+"/history?revision="+remixEdit.Get("revision"), http.StatusOK).body, html.EscapeString(firstBody), postPath)
}

func communityRedirectPath(t *testing.T, r response) string {
	t.Helper()
	location, err := url.Parse(r.header.Get("Location"))
	if err != nil || location.IsAbs() || location.Host != "" || !strings.HasPrefix(location.Path, "/") {
		t.Fatal("expected a local redirect")
	}
	return location.Path
}
