package community_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/core607/poketto-go/internal/account"
	"github.com/core607/poketto-go/internal/community"
	"github.com/core607/poketto-go/internal/testdb"
)

func TestExistingProfileSharingSurvivesUpgrade(t *testing.T) {
	ctx, pool := testdb.Open(t)
	users, err := account.New(ctx, pool, nil)
	require(t, err)
	_, err = pool.Exec(ctx, `CREATE TABLE poketto_profiles (
		owner_id text PRIMARY KEY REFERENCES poketto_users(id), display_name text NOT NULL,
		bio text NOT NULL, world_enabled boolean NOT NULL, world_intro text NOT NULL,
		world_theme text NOT NULL, world_order text NOT NULL)`)
	require(t, err)
	for _, name := range []string{"Shared", "Hidden"} {
		u, _, err := users.Register(ctx, name, "long-test-password")
		require(t, err)
		_, err = pool.Exec(ctx, `INSERT INTO poketto_profiles
			VALUES($1,$2,'about',$3,'existing intro','night','games')`, u.ID, name, name == "Shared")
		require(t, err)
	}
	store, err := community.New(ctx, pool)
	require(t, err)
	shared, err := store.Profile(ctx, "", "Shared")
	require(t, err)
	if !shared.WorldEnabled || shared.WorldIntro != "existing intro" || shared.WorldTheme != "night" ||
		shared.WorldOrder != "games" || shared.Manual || shared.Revision != 1 {
		t.Fatalf("previously shared profile changed: %+v", shared)
	}
	hidden, err := store.Profile(ctx, "", "Hidden")
	require(t, err)
	if hidden.WorldEnabled || hidden.WorldIntro != "" || hidden.WorldTheme != "" || hidden.WorldOrder != "" {
		t.Fatal("previously disabled settings became visible to visitors")
	}
	owner, err := store.Profile(ctx, hidden.ID, hidden.Username)
	require(t, err)
	if owner.WorldIntro != "existing intro" || owner.Manual {
		t.Fatal("owner lost the previous design")
	}
}

func TestPublicationAndInteractions(t *testing.T) {
	ctx, pool := testdb.Open(t)
	users, err := account.New(ctx, pool, nil)
	require(t, err)
	join := func(name string) account.User {
		t.Helper()
		user, _, err := users.Register(ctx, name, "long-test-password")
		require(t, err)
		return user
	}
	alice, bob, carol := join("Alice"), join("Bob"), join("Carol")
	store, err := community.New(ctx, pool)
	require(t, err)

	settings := community.ProfileSettings{WorldTheme: "night", WorldOrder: "games", WorldIntro: "Unpublished personal world"}
	require(t, store.SaveProfileDraft(ctx, alice.ID, settings))
	if _, err := store.Profile(ctx, "", alice.Username); !errors.Is(err, community.ErrNotFound) {
		t.Fatalf("draft profile is publicly visible: %v", err)
	}
	if got, err := store.ProfileDraft(ctx, alice.ID); err != nil || got != settings {
		t.Fatalf("ProfileDraft = %+v, %v", got, err)
	}
	if _, err := store.ProfileDraft(ctx, bob.ID); !errors.Is(err, community.ErrNotFound) {
		t.Fatalf("other account found a profile draft: %v", err)
	}

	source := community.NoteSnapshot{
		ID: strings.Repeat("a", 32), Revision: strings.Repeat("a", 40),
		Title: "First public snapshot", Body: "Published words", Attachments: []string{strings.Repeat("b", 64)},
	}
	opts := community.PublishOptions{AllowRepost: true, AllowRemix: true}
	if _, err := store.PublishNote(ctx, alice.ID, source, opts, 2); !errors.Is(err, community.ErrConflict) {
		t.Fatalf("publication with stale initial version: %v", err)
	}
	p, err := store.PublishNote(ctx, alice.ID, source, opts, 0)
	require(t, err)
	if p.Version != 1 || p.OwnerID != alice.ID || !p.Active || p.Title != source.Title || !reflect.DeepEqual(p.Attachments, source.Attachments) {
		t.Fatalf("unexpected published note: %+v", p)
	}
	profile, err := store.Profile(ctx, "", "aLiCe")
	require(t, err)
	if profile.WorldEnabled || profile.WorldIntro != "" {
		t.Fatalf("publication made owner draft public: %+v", profile)
	}
	if err := store.UpdateProfile(ctx, alice.ID, community.ProfileSettings{WorldTheme: "<script>"}, 0, nil); !errors.Is(err, community.ErrInvalid) {
		t.Fatalf("UpdateProfile allowed arbitrary theme: %v", err)
	}
	if err := store.UpdateProfile(ctx, alice.ID, settings, 1, nil); !errors.Is(err, community.ErrConflict) {
		t.Fatalf("a stale edit must not create a profile: %v", err)
	}
	require(t, store.UpdateProfile(ctx, alice.ID, settings, 0, nil))
	require(t, store.SetCardSharing(ctx, alice.ID, 1, true))
	profile, err = store.Profile(ctx, "", alice.Username)
	require(t, err)
	if !profile.WorldEnabled || profile.WorldIntro != settings.WorldIntro {
		t.Fatalf("confirmed settings not visible: %+v", profile)
	}
	owner, digest, err := store.PublicAttachment(ctx, p.ID, p.Version, 0)
	require(t, err)
	if owner != alice.ID || digest != source.Attachments[0] {
		t.Fatal("wrong attachment resolved")
	}
	if _, _, err := store.PublicAttachment(ctx, p.ID, p.Version, 1); !errors.Is(err, community.ErrNotFound) {
		t.Fatalf("unexpected attachment visibility: %v", err)
	}

	require(t, store.SetFollow(ctx, bob.ID, alice.Username, true))
	following, err := store.Feed(ctx, bob.ID, community.FeedFollowing)
	require(t, err)
	if len(following) != 1 || following[0].ID != p.ID {
		t.Fatalf("following feed = %+v", following)
	}
	require(t, store.AddComment(ctx, bob.ID, p.ID, p.Version, "First comment"))
	comments, err := store.Comments(ctx, p.ID)
	require(t, err)
	if len(comments) != 1 || comments[0].AuthorID != bob.ID {
		t.Fatalf("wrong comment attribution: %+v", comments)
	}
	if err := store.DeleteComment(ctx, carol.ID, p.ID, comments[0].ID); !errors.Is(err, community.ErrNotFound) {
		t.Fatalf("third-party comment deletion: %v", err)
	}
	require(t, store.DeleteComment(ctx, alice.ID, p.ID, comments[0].ID))
	require(t, store.SetBookmark(ctx, bob.ID, p.ID, true))
	bobsSaved, err := store.Feed(ctx, bob.ID, community.FeedSaved)
	require(t, err)
	carolsSaved, err := store.Feed(ctx, carol.ID, community.FeedSaved)
	require(t, err)
	if len(bobsSaved) != 1 || len(carolsSaved) != 0 {
		t.Fatalf("bookmarks crossed account boundaries: %+v / %+v", bobsSaved, carolsSaved)
	}
	require(t, store.SetRepost(ctx, bob.ID, p.ID, p.Version, true))
	require(t, store.SetFollow(ctx, carol.ID, bob.Username, true))
	reposts, err := store.Feed(ctx, carol.ID, community.FeedFollowing)
	require(t, err)
	if len(reposts) != 1 || reposts[0].ID != p.ID || reposts[0].Username != alice.Username || reposts[0].Reposter != bob.Username {
		t.Fatalf("missing repost attribution: %+v", reposts)
	}
	require(t, store.WithRemix(ctx, bob.ID, p.ID, p.Version, func(copy community.Post) error {
		if copy.Body != source.Body || copy.OwnerID != alice.ID {
			t.Fatalf("wrong remix source: %+v", copy)
		}
		return nil
	}))

	source.Body = "Updated publicly"
	replaced, err := store.PublishNote(ctx, alice.ID, source, community.PublishOptions{AllowRemix: true}, p.Version)
	require(t, err)
	if replaced.ID != p.ID || replaced.Version != p.Version+1 || replaced.AllowRepost || !replaced.AllowRemix {
		t.Fatalf("publication did not preserve independent options or link: %+v", replaced)
	}
	if _, err := store.PublishNote(ctx, alice.ID, source, opts, p.Version); !errors.Is(err, community.ErrConflict) {
		t.Fatalf("stale publication got %v", err)
	}
	reposts, err = store.Feed(ctx, carol.ID, community.FeedFollowing)
	require(t, err)
	if len(reposts) != 0 {
		t.Fatalf("repost kept visible after opt-out: %+v", reposts)
	}
	if err := store.SetRepost(ctx, bob.ID, p.ID, replaced.Version, true); !errors.Is(err, community.ErrForbidden) {
		t.Fatalf("repost ignored opt-out: %v", err)
	}
	if err := store.WithRemix(ctx, bob.ID, p.ID, p.Version, func(community.Post) error { return nil }); !errors.Is(err, community.ErrConflict) {
		t.Fatalf("stale remix got %v", err)
	}
	if err := store.Unpublish(ctx, bob.ID, replaced.ID, replaced.Version); !errors.Is(err, community.ErrNotFound) {
		t.Fatalf("foreign account withdrew publication: %v", err)
	}
	require(t, store.Unpublish(ctx, alice.ID, p.ID, replaced.Version))
	withdrawn, err := store.Publication(ctx, alice.ID, community.KindNote, source.ID)
	require(t, err)
	if withdrawn.Active || withdrawn.AllowRepost || !withdrawn.AllowRemix || len(withdrawn.Attachments) != 0 {
		t.Fatalf("withdrawal lost the selected reuse policy or kept public attachments: %+v", withdrawn)
	}
	if _, err := store.GetPost(ctx, "", p.ID); !errors.Is(err, community.ErrNotFound) {
		t.Fatalf("withdrawn post visible: %v", err)
	}
	if _, _, err := store.PublicAttachment(ctx, p.ID, replaced.Version, 0); !errors.Is(err, community.ErrNotFound) {
		t.Fatalf("withdrawn image visible: %v", err)
	}
	bobsSaved, err = store.Feed(ctx, bob.ID, community.FeedSaved)
	require(t, err)
	if len(bobsSaved) != 0 {
		t.Fatalf("withdrawn bookmark visible: %+v", bobsSaved)
	}
}

func TestShowcasePublicationInCallerTransaction(t *testing.T) {
	ctx, pool := testdb.Open(t)
	users, err := account.New(ctx, pool, nil)
	require(t, err)
	owner, _, err := users.Register(ctx, "Demo", "long-test-password")
	require(t, err)
	store, err := community.New(ctx, pool)
	require(t, err)
	var zero int
	selected := community.Showcase{
		ID: "steam", Title: "Selected titles", Description: "Games I chose", Demo: true,
		Games: []community.Game{{AppID: 123, Name: "Playtime unknown"}, {AppID: 456, Name: "Zero playtime", PlaytimeMinutes: &zero}},
	}
	if _, err := store.PublishShowcase(ctx, owner.ID, selected, community.PublishOptions{AllowRemix: true}); !errors.Is(err, community.ErrForbidden) {
		t.Fatalf("showcase gave reuse rights: %v", err)
	}
	tx, err := pool.Begin(ctx)
	require(t, err)
	defer tx.Rollback(context.WithoutCancel(ctx))
	rolledBack, err := store.PublishShowcaseTx(ctx, tx, owner.ID, selected, community.PublishOptions{})
	require(t, err)
	require(t, tx.Rollback(ctx))
	if _, err := store.GetPost(ctx, "", rolledBack.ID); !errors.Is(err, community.ErrNotFound) {
		t.Fatalf("rolled-back showcase is public: %v", err)
	}
	published, err := store.PublishShowcase(ctx, owner.ID, selected, community.PublishOptions{})
	require(t, err)
	post, err := store.GetPost(ctx, "", published.ID)
	require(t, err)
	if !post.Demo || len(post.Games) != 2 || post.Games[0].PlaytimeMinutes != nil ||
		post.Games[1].PlaytimeMinutes == nil || *post.Games[1].PlaytimeMinutes != 0 {
		t.Fatalf("unknown and zero playtime lost their distinction: %+v", post)
	}
}

func require(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestCommunityPagesKeepOlderItemsReachable(t *testing.T) {
	ctx, pool := testdb.Open(t)
	users, err := account.New(ctx, pool, nil)
	require(t, err)
	alice, _, err := users.Register(ctx, "Alice", "long-test-password")
	require(t, err)
	bob, _, err := users.Register(ctx, "Bob", "long-test-password")
	require(t, err)
	store, err := community.New(ctx, pool)
	require(t, err)

	var first community.Post
	for i := range 41 {
		snapshot := community.NoteSnapshot{
			ID: fmt.Sprintf("%032x", i), Revision: strings.Repeat("a", 40), Title: fmt.Sprintf("Writing %d", i),
		}
		published, err := store.PublishNote(ctx, alice.ID, snapshot, community.PublishOptions{}, 0)
		require(t, err)
		require(t, store.SetBookmark(ctx, bob.ID, published.ID, true))
		if i == 0 {
			first = published
		}
	}
	newest, err := store.FeedPage(ctx, bob.ID, community.FeedSaved, 1)
	require(t, err)
	older, err := store.FeedPage(ctx, bob.ID, community.FeedSaved, 2)
	require(t, err)
	if len(newest.Items) != 40 || !newest.More || len(older.Items) != 1 || older.More || older.Items[0].ID != first.ID {
		t.Fatalf("saved pagination did not reach the first bookmark: %d/%t and %d/%t",
			len(newest.Items), newest.More, len(older.Items), older.More)
	}
	for i := range 31 {
		require(t, store.AddComment(ctx, bob.ID, first.ID, first.Version, fmt.Sprintf("Comment %d", i)))
	}
	firstPage, err := store.CommentsPage(ctx, first.ID, 1)
	require(t, err)
	secondPage, err := store.CommentsPage(ctx, first.ID, 2)
	require(t, err)
	if len(firstPage.Items) != 30 || !firstPage.More || len(secondPage.Items) != 1 || secondPage.More ||
		secondPage.Items[0].Body != "Comment 0" {
		t.Fatalf("the first comment was lost across pages: %+v", secondPage)
	}
	require(t, store.DeleteComment(ctx, bob.ID, first.ID, secondPage.Items[0].ID))
}
