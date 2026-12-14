package site_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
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
	requireRedirect(t, alice.get(t, "/world/Alice", http.StatusSeeOther), "/profile/card")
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

	profileFields := formFields(t, alice.get(t, "/profile", http.StatusOK).body, "csrf", "revision")
	profileFields.Set("name", "Alice's Lantern")
	profileFields.Set("selection", "all")
	profileFields.Set("world_intro", strings.Repeat("松", 1020)+"<a href=\"https://invalid.example/\">safe</a>")
	profileFields.Set("theme", "night")
	profileFields.Set("order", "writing")
	requireRedirect(t, alice.form(t, "/profile", profileFields, http.StatusSeeOther), "/u/Alice?result=saved")
	guest.get(t, "/world/Alice", http.StatusNotFound)
	enable := formFields(t, alice.get(t, "/profile/card", 200).body, "csrf", "revision")
	enable.Set("sharing", "share")
	requireRedirect(t, alice.form(t, "/profile/card", enable, 303), "/profile/card")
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

func TestProfileCardPrivacyAndSharing(t *testing.T) {
	owner, guest := agentBrowser(t)
	mine := owner.get(t, "/u/Writer", 200)
	includes(t, mine.body, "编辑主页", "分享名片", `href="/profile/card"`, `href="/u/Writer"`)
	excludes(t, mine.body, "个人世界", "/world/Writer", "world_intro")
	guest.get(t, "/u/Writer", 404)
	guest.get(t, "/world/Writer", 404)
	requireRedirect(t, guest.get(t, "/profile/card", 303), "/login")
	preview := owner.get(t, "/profile/card", 200)
	includes(t, preview.body, "theme-fern", "让 AI 设计", "公开名片")
	guest.get(t, "/world/Writer", 404)
	share := formFields(t, preview.body, "csrf", "revision")
	share.Set("sharing", "share")
	owner.form(t, "/profile/card", url.Values{"sharing": {"share"}}, 403)
	guest.form(t, "/profile/card", share, 401)
	share.Set("username", "AnotherOwner")
	requireRedirect(t, owner.form(t, "/profile/card", share, 303), "/profile/card")
	includes(t, owner.get(t, "/profile/card", 200).body, owner.base+"/world/Writer")
	public := guest.get(t, "/world/Writer", 200)
	includes(t, public.body, "world-shell", "theme-fern", "Writer")
	excludes(t, public.body, "停止分享", "/profile/card", "card.js")
	standard := guest.get(t, "/u/Writer", 200)
	includes(t, standard.body, "位关注者")
	excludes(t, standard.body, "world-shell", "theme-fern", "编辑主页", "分享名片", "card.js")
	owner.form(t, "/profile/card", share, 409)
	oldStop := formFields(t, owner.get(t, "/profile/card", 200).body, "csrf", "revision")
	oldStop.Set("sharing", "stop")
	edit := formFields(t, owner.get(t, "/profile", 200).body, "csrf", "revision")
	edit.Set("selection", "all")
	edit.Set("name", "Public name")
	edit.Set("world_intro", "A custom intro")
	edit.Set("theme", "peach")
	owner.form(t, "/profile", edit, 303)
	owner.form(t, "/profile", edit, 409)
	owner.form(t, "/profile/card", oldStop, 409)
	includes(t, guest.get(t, "/world/Writer", 200).body, "theme-peach", "A custom intro")
	excludes(t, guest.get(t, "/u/Writer", 200).body, "A custom intro", "theme-peach")
	stop := formFields(t, owner.get(t, "/profile/card", 200).body, "csrf", "revision")
	stop.Set("sharing", "stop")
	requireRedirect(t, owner.form(t, "/profile/card", stop, 303), "/u/Writer?result=stopped")
	guest.get(t, "/world/Writer", 404)
	includes(t, guest.get(t, "/u/Writer", 200).body, "Public name")
	owner.form(t, "/profile/card", share, 409)
	guest.get(t, "/world/Writer", 404)
}

func TestCardShareFromPreviewDialog(t *testing.T) {
	owner, guest := agentBrowser(t)
	preview := owner.get(t, "/profile/card", 200)
	includes(t, preview.body, `action="/profile/card"`, `src="/static/card.js"`)
	includes(t, preview.header.Get("Content-Security-Policy"), "script-src 'self'", "connect-src 'self'")
	owner.get(t, "/static/card.js", 200)
	form := formFields(t, preview.body, "csrf", "revision", "sharing")
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, owner.base+"/profile/card", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", owner.base)
	req.Header.Set("Accept", "application/json")
	res, err := owner.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var card struct{ URL, Revision string }
	if res.StatusCode != 200 || json.NewDecoder(res.Body).Decode(&card) != nil ||
		card.URL != owner.base+"/world/Writer" || card.Revision != "1" {
		t.Fatalf("unexpected sharing response: %d, %+v", res.StatusCode, card)
	}
	public := guest.get(t, "/world/Writer", 200)
	excludes(t, public.header.Get("Content-Security-Policy"), "script-src", "connect-src")
	form.Set("revision", card.Revision)
	form.Set("sharing", "stop")
	owner.form(t, "/profile/card", form, 303)
	guest.get(t, "/world/Writer", 404)
}

func TestCardOnlyFeaturesSelectedOriginals(t *testing.T) {
	owner, guest := agentBrowser(t)
	publish := func(who *browser, title string) string {
		form := formFields(t, who.get(t, "/new", 200).body, "csrf")
		form.Set("title", title)
		path := communityRedirectPath(t, who.save(t, form, nil, 303))
		preview := "/publish/" + strings.TrimPrefix(path, "/notes/")
		confirm := formFields(t, who.get(t, preview, 200).body, "csrf", "revision", "version")
		return strings.TrimPrefix(communityRedirectPath(t, who.form(t, preview, confirm, 303)), "/p/")
	}
	first, second := publish(owner, "Ferns"), publish(owner, "Willows")
	other := newBrowser(t, owner.base)
	other.authenticate(t, "/register", "Another")
	foreign := publish(other, "Different author")
	form := formFields(t, owner.get(t, "/profile", 200).body, "csrf", "revision")
	form.Set("selection", "selected")
	form.Set("pick", foreign)
	owner.form(t, "/profile", form, 422)
	form["pick"] = []string{first, first}
	owner.form(t, "/profile", form, 422)
	form["pick"] = []string{first, second}
	owner.form(t, "/profile", form, 303)
	share := formFields(t, owner.get(t, "/profile/card", 200).body, "csrf", "revision")
	share.Set("sharing", "share")
	owner.form(t, "/profile/card", share, 303)
	publish(owner, "Later work")
	standard := guest.get(t, "/u/Writer", 200).body
	includes(t, standard, "Later work", "Ferns", "Willows")
	for _, card := range []string{owner.get(t, "/profile/card", 200).body, guest.get(t, "/world/Writer", 200).body} {
		includes(t, card, "Ferns", "Willows")
		excludes(t, card, "Different author", "Later work")
		if strings.Index(card, "Ferns") > strings.Index(card, "Willows") {
			t.Fatal("selection order was lost")
		}
	}
	withdraw := formFields(t, owner.get(t, "/p/"+first, 200).body, "csrf", "version")
	owner.form(t, "/p/"+first+"/unpublish", withdraw, 303)
	excludes(t, guest.get(t, "/world/Writer", 200).body, "Ferns")
	empty := formFields(t, owner.get(t, "/profile", 200).body, "csrf", "revision")
	empty.Set("selection", "selected")
	owner.form(t, "/profile", empty, 303)
	excludes(t, guest.get(t, "/world/Writer", 200).body, "Willows", "Later work")
	auto := formFields(t, owner.get(t, "/profile", 200).body, "csrf", "revision")
	auto.Set("selection", "all")
	owner.form(t, "/profile", auto, 303)
	includes(t, guest.get(t, "/world/Writer", 200).body, "Willows", "Later work")
}
