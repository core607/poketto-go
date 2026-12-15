package community_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/core607/poketto-go/internal/account"
	"github.com/core607/poketto-go/internal/community"
	"github.com/core607/poketto-go/internal/testdb"
)

func TestDiscoverOnlyCurrentPublicData(t *testing.T) {
	ctx, pool := testdb.Open(t)
	users, err := account.New(ctx, pool, nil)
	require(t, err)
	alice, _, err := users.Register(ctx, "Alice", "long-test-password")
	require(t, err)
	bob, _, err := users.Register(ctx, "Bob", "long-test-password")
	require(t, err)
	hidden, _, err := users.Register(ctx, "Private", "long-test-password")
	require(t, err)
	store, err := community.New(ctx, pool)
	require(t, err)
	require(t, store.SaveProfileDraft(ctx, hidden.ID, community.ProfileSettings{Bio: "hidden terms", WorldTheme: "night"}))

	note := community.NoteSnapshot{
		ID: strings.Repeat("a", 32), Revision: strings.Repeat("b", 40), Title: "Tracks", Body: "海边", Attachments: []string{strings.Repeat("c", 64)},
	}
	for _, invalid := range []string{"html", "showcase", "script"} {
		if _, err := store.PublishNote(ctx, alice.ID, note, community.PublishOptions{Format: invalid}, 0); !errors.Is(err, community.ErrInvalid) {
			t.Fatalf("allowed %s: %v", invalid, err)
		}
	}
	album, err := store.PublishNote(ctx, alice.ID, note, community.PublishOptions{Format: "album", Description: "coastline", Topic: true}, 0)
	require(t, err)
	if album.SourceID != note.ID || album.SourceRevision != note.Revision {
		t.Fatal("owner missing source")
	}
	playtime := 350
	showcase, err := store.PublishShowcase(ctx, bob.ID, community.Showcase{
		ID: "collection", Title: "Games", Games: []community.Game{{AppID: 9, Name: "Night station", Review: "memorable", PlaytimeMinutes: &playtime}},
	}, community.PublishOptions{Topic: true})
	require(t, err)

	authors, works, err := store.TopicCounts(ctx)
	require(t, err)
	if authors != 2 || works != 2 {
		t.Fatalf("topic authors=%d works=%d", authors, works)
	}
	topics, err := store.FilteredFeed(ctx, "", "topic", "album", 1)
	require(t, err)
	if len(topics.Items) != 1 || topics.Items[0].ID != album.ID || topics.Items[0].SourceID != "" || topics.Items[0].SourceRevision != "" {
		t.Fatal("bad topic visibility")
	}
	games, err := store.Games(ctx, "station", 1)
	require(t, err)
	if len(games.Items) != 1 || games.Items[0].Review != "" || games.Items[0].PlaytimeMinutes != nil {
		t.Fatal("directory mixed in a user's review or time")
	}
	game, refs, err := store.GamePosts(ctx, "", 9, 1)
	require(t, err)
	if game.Name != "Night station" || len(refs.Items) != 1 || refs.Items[0].Games[0].Review != "memorable" {
		t.Fatal("game reference missing")
	}
	for query, want := range map[string]int{"alice": 1, "coastLINE": 1, "海边": 1, "memorable": 1, "坐慢车去看海": 2, "hidden terms": 0, "%": 0} {
		result, err := store.SearchPosts(ctx, "", query, 1)
		require(t, err)
		if len(result.Items) != want {
			t.Fatalf("search %q got %d", query, len(result.Items))
		}
	}
	creators, err := store.Authors(ctx, "", "", 1, false)
	require(t, err)
	if len(creators.Items) != 2 {
		t.Fatalf("private account in creators: %+v", creators)
	}
	require(t, store.SetFollow(ctx, alice.ID, bob.Username, true))
	for i := range 10 {
		note.ID = fmt.Sprintf("%032x", i)
		_, err = store.PublishNote(ctx, alice.ID, note, community.PublishOptions{Format: "audio"}, 0)
		require(t, err)
	}
	daily, err := store.FeedPage(ctx, "", community.FeedEdition, 1)
	require(t, err)
	found := false
	for _, p := range daily.Items {
		found = found || p.ID == showcase.ID
	}
	if !found || len(daily.Items) != 8 || daily.More {
		t.Fatal("edition must be finite and include both creators")
	}

	store, err = community.New(ctx, pool)
	require(t, err)
	require(t, store.Unpublish(ctx, bob.ID, showcase.ID, 1))
	if _, _, err := store.GamePosts(ctx, "", 9, 1); !errors.Is(err, community.ErrNotFound) {
		t.Fatal("withdrawn game visible")
	}
	creators, err = store.Authors(ctx, "", "Bob", 1, false)
	require(t, err)
	if len(creators.Items) != 0 {
		t.Fatal("inactive creator still public")
	}
	creators, err = store.Authors(ctx, alice.ID, "Bob", 1, true)
	require(t, err)
	if len(creators.Items) != 1 || !creators.Items[0].Followed {
		t.Fatal("could not manage subscriptions")
	}
	require(t, store.SetFollow(ctx, alice.ID, bob.Username, false))
}

func TestInboxFollowsPublicActions(t *testing.T) {
	ctx, pool := testdb.Open(t)
	users, err := account.New(ctx, pool, nil)
	require(t, err)
	alice, _, err := users.Register(ctx, "Alice", "long-test-password")
	require(t, err)
	bob, _, err := users.Register(ctx, "Bob", "long-test-password")
	require(t, err)
	store, err := community.New(ctx, pool)
	require(t, err)
	source := community.NoteSnapshot{ID: strings.Repeat("a", 32), Revision: strings.Repeat("b", 40), Title: "Seaside"}
	post, err := store.PublishNote(ctx, alice.ID, source, community.PublishOptions{AllowRemix: true, AllowRepost: true}, 0)
	require(t, err)
	if err := store.SetLike(ctx, bob.ID, post.ID, 2, true); !errors.Is(err, community.ErrConflict) {
		t.Fatal("liked stale post")
	}
	for range 2 {
		require(t, store.SetFollow(ctx, bob.ID, "Alice", true))
		require(t, store.SetLike(ctx, bob.ID, post.ID, 1, true))
		require(t, store.SetRepost(ctx, bob.ID, post.ID, 1, true))
	}
	require(t, store.AddComment(ctx, bob.ID, post.ID, 1, "Hello"))
	require(t, store.SetBookmark(ctx, bob.ID, post.ID, true))
	require(t, store.WithRemix(ctx, bob.ID, post.ID, 1, func(p community.Post) error { return nil }))
	require(t, store.AddComment(ctx, alice.ID, post.ID, 1, "My own reply"))
	get := func(kind string, expected, unread int) []community.Notice {
		t.Helper()
		page, n, err := store.Inbox(ctx, alice.ID, kind, 1)
		require(t, err)
		if len(page.Items) != expected || n != unread {
			t.Fatalf("inbox %q: %d items, %d unread", kind, len(page.Items), n)
		}
		return page.Items
	}
	get("", 4, 4)
	get("remix", 0, 4)
	id := get("like", 1, 4)[0].ID
	require(t, store.MarkRead(ctx, bob.ID, id))
	get("", 4, 4)
	require(t, store.MarkRead(ctx, alice.ID, id))
	if !get("like", 1, 3)[0].Read {
		t.Fatal("read receipt missing")
	}
	require(t, store.MarkRead(ctx, alice.ID, ""))
	get("", 4, 0)
	source.Credit = "\n\n---\n来源：[@Alice · 公开版本 1](/p/" + post.ID + ")\n"
	source.Body = "New words" + source.Credit
	child, err := store.PublishNote(ctx, bob.ID, source, community.PublishOptions{}, 0)
	require(t, err)
	if get("remix", 1, 1)[0].PostID != child.ID {
		t.Fatal("missing published adaptation")
	}
	require(t, store.Unpublish(ctx, bob.ID, child.ID, 1))
	require(t, store.SetLike(ctx, bob.ID, post.ID, 1, false))
	get("", 3, 0)
	require(t, store.Unpublish(ctx, alice.ID, post.ID, 1))
	get("", 1, 0)
	require(t, store.SetFollow(ctx, bob.ID, "Alice", false))
	get("", 0, 0)
}
