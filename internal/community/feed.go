package community

import (
	"context"
	"strings"
)

const maxFeed = 40

type Page[T any] struct {
	Items []T
	More  bool
}

func limitPage[T any](rows []T, size int) Page[T] {
	more := len(rows) > size
	return Page[T]{Items: rows[:min(len(rows), size)], More: more}
}

func (s *Store) Feed(ctx context.Context, viewerID, mode string) ([]Post, error) {
	result, err := s.FeedPage(ctx, viewerID, mode, 1)
	return result.Items, err
}

func (s *Store) FeedPage(ctx context.Context, viewerID, mode string, pageNumber int) (Page[Post], error) {
	if pageNumber < 1 || pageNumber > 1_000_000 {
		return Page[Post]{}, ErrInvalid
	}
	switch mode {
	case FeedDiscover:
		return s.feed(ctx, viewerID, "recent", pageNumber, `
			SELECT p.id, '' AS reposter, p.published_at AS happened
			FROM poketto_public_posts p WHERE p.active`)
	case FeedFollowing:
		if viewerID == "" {
			return Page[Post]{Items: []Post{}}, nil
		}
		return s.feed(ctx, viewerID, "recent", pageNumber, `
			SELECT p.id, '' AS reposter, p.published_at AS happened
			FROM poketto_public_posts p JOIN poketto_follows f ON f.target_id=p.owner_id
			WHERE p.active AND f.follower_id=$1
			UNION ALL
			SELECT r.post_id, r.user_id, r.created_at
			FROM poketto_reposts r JOIN poketto_follows f ON f.target_id=r.user_id
			WHERE f.follower_id=$1`)
	case FeedSaved:
		if !isHex(viewerID, 32) {
			return Page[Post]{}, ErrInvalid
		}
		return s.feed(ctx, viewerID, "recent", pageNumber, `
			SELECT b.post_id, '' AS reposter, b.created_at AS happened
			FROM poketto_bookmarks b WHERE b.user_id=$1`)
	default:
		return Page[Post]{}, ErrInvalid
	}
}

func (s *Store) ProfilePosts(ctx context.Context, viewerID, ownerID, order string, world bool, pageNumber int) (Page[Post], error) {
	validOrder := in(order, "recent", "writing", "games") || (world && order == "selected")
	if !isHex(ownerID, 32) || !validOrder || pageNumber < 1 || pageNumber > 1_000_000 {
		return Page[Post]{}, ErrInvalid
	}
	events := `
		SELECT p.id, '' AS reposter, p.published_at AS happened
		FROM poketto_public_posts p WHERE p.active AND p.owner_id=$5`
	if !world {
		events += `
			UNION ALL
			SELECT r.post_id, r.user_id, r.created_at
			FROM poketto_reposts r WHERE r.user_id=$5`
	}
	return s.feed(ctx, viewerID, order, pageNumber, events, ownerID)
}

func (s *Store) feed(ctx context.Context, viewerID, order string, pageNumber int, events string, extra ...any) (Page[Post], error) {
	columns := strings.Replace(postColumns, "p.body", "left(p.body, 240)", 1)
	query := `WITH events(id,reposter,happened) AS (` + events + `)
		SELECT ` + columns + `,COALESCE(ru.username,''),COALESCE(NULLIF(rp.display_name,''),ru.username,'')
		FROM events e JOIN poketto_public_posts p ON p.id=e.id
		JOIN poketto_users u ON u.id=p.owner_id
		LEFT JOIN poketto_profiles pr ON pr.owner_id=p.owner_id
		LEFT JOIN poketto_users ru ON ru.id=e.reposter
		LEFT JOIN poketto_profiles rp ON rp.owner_id=e.reposter
		WHERE p.active AND (e.reposter='' OR p.allow_repost)
		  AND ($2<>'selected' OR p.id=ANY(pr.card_picks))
		ORDER BY CASE WHEN $2='selected' THEN array_position(pr.card_picks,p.id) END,
		         CASE WHEN $2='writing' AND p.kind='note' THEN 0
		              WHEN $2='games' AND p.kind='showcase' THEN 0 ELSE 1 END,
		         e.happened DESC, p.id, e.reposter
		LIMIT $3 OFFSET $4`
	args := []any{viewerID, order, maxFeed + 1, (pageNumber - 1) * maxFeed}
	rows, err := s.pool.Query(ctx, query, append(args, extra...)...)
	if err != nil {
		return Page[Post]{}, err
	}
	defer rows.Close()
	posts := []Post{}
	for rows.Next() {
		post, err := scanPost(rows)
		if err != nil {
			return Page[Post]{}, err
		}
		posts = append(posts, post)
	}
	return limitPage(posts, maxFeed), rows.Err()
}
