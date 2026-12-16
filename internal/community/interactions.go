package community

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type Comment struct {
	ID, AuthorID, Username, DisplayName, Body string
	IsBot                                     bool
	CreatedAt                                 time.Time
}

func (s *Store) Comments(ctx context.Context, postID string) ([]Comment, error) {
	result, err := s.CommentsPage(ctx, postID, 1)
	return result.Items, err
}

func (s *Store) CommentsPage(ctx context.Context, postID string, pageNumber int) (Page[Comment], error) {
	const size = 30
	if pageNumber < 1 || pageNumber > 1_000_000 {
		return Page[Comment]{}, ErrInvalid
	}
	if !isHex(postID, 32) {
		return Page[Comment]{}, ErrNotFound
	}
	rows, err := s.pool.Query(ctx, `
		SELECT c.id,c.author_id,u.username,COALESCE(NULLIF(pr.display_name,''),u.username),u.is_bot,c.body,c.created_at
		FROM poketto_comments c JOIN poketto_public_posts p ON p.id=c.post_id
		JOIN poketto_users u ON u.id=c.author_id
		LEFT JOIN poketto_profiles pr ON pr.owner_id=c.author_id
		WHERE p.id=$1 AND p.active ORDER BY c.created_at DESC,c.id LIMIT $2 OFFSET $3`, postID, size+1, (pageNumber-1)*size)
	if err != nil {
		return Page[Comment]{}, err
	}
	defer rows.Close()
	comments := []Comment{}
	for rows.Next() {
		var c Comment
		if err := rows.Scan(&c.ID, &c.AuthorID, &c.Username, &c.DisplayName, &c.IsBot, &c.Body, &c.CreatedAt); err != nil {
			return Page[Comment]{}, err
		}
		comments = append(comments, c)
	}
	return limitPage(comments, size), rows.Err()
}

func (s *Store) AddComment(ctx context.Context, actorID, postID string, expected int64, body string) error {
	body = strings.TrimSpace(body)
	if !isHex(actorID, 32) || !isHex(postID, 32) || expected < 1 || body == "" || !textOK(body, 1000) {
		return ErrInvalid
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		_, version, _, err := lockPublicPost(ctx, tx, postID)
		if err != nil {
			return err
		}
		if version != expected {
			return ErrConflict
		}
		_, err = tx.Exec(ctx, "INSERT INTO poketto_comments(id,post_id,author_id,body) VALUES($1,$2,$3,$4)",
			publicID(), postID, actorID, body)
		return err
	})
}

func (s *Store) DeleteComment(ctx context.Context, actorID, postID, id string) error {
	if !isHex(actorID, 32) || !isHex(postID, 32) || !isHex(id, 32) {
		return ErrInvalid
	}
	result, err := s.pool.Exec(ctx, `
		DELETE FROM poketto_comments c USING poketto_public_posts p
		WHERE c.id=$1 AND c.post_id=$2 AND p.active AND p.id=c.post_id
		      AND (c.author_id=$3 OR p.owner_id=$3)`, id, postID, actorID)
	if err == nil && result.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *Store) SetBookmark(ctx context.Context, actorID, postID string, enabled bool) error {
	if !isHex(actorID, 32) || !isHex(postID, 32) {
		return ErrInvalid
	}
	if !enabled {
		_, err := s.pool.Exec(ctx, "DELETE FROM poketto_bookmarks WHERE user_id=$1 AND post_id=$2", actorID, postID)
		return err
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, _, _, err := lockPublicPost(ctx, tx, postID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "INSERT INTO poketto_bookmarks(user_id,post_id) VALUES($1,$2) ON CONFLICT DO NOTHING", actorID, postID)
		return err
	})
}

func (s *Store) SetRepost(ctx context.Context, actorID, postID string, expected int64, enabled bool) error {
	if !isHex(actorID, 32) || !isHex(postID, 32) || enabled && expected < 1 {
		return ErrInvalid
	}
	if !enabled {
		_, err := s.pool.Exec(ctx, "DELETE FROM poketto_reposts WHERE user_id=$1 AND post_id=$2", actorID, postID)
		return err
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		owner, version, allowed, err := lockPublicPost(ctx, tx, postID)
		if err != nil {
			return err
		}
		if version != expected {
			return ErrConflict
		}
		if !allowed || owner == actorID {
			return ErrForbidden
		}
		_, err = tx.Exec(ctx, "INSERT INTO poketto_reposts(user_id,post_id) VALUES($1,$2) ON CONFLICT DO NOTHING", actorID, postID)
		return err
	})
}

func lockPublicPost(ctx context.Context, tx pgx.Tx, postID string) (string, int64, bool, error) {
	var owner string
	var version int64
	var allowed bool
	err := tx.QueryRow(ctx, `
		SELECT owner_id,version,allow_repost FROM poketto_public_posts
		WHERE id=$1 AND active FOR SHARE`, postID).Scan(&owner, &version, &allowed)
	return owner, version, allowed, rowError(err)
}

func (s *Store) PublicAttachment(ctx context.Context, postID string, version int64, index int) (string, string, error) {
	if !isHex(postID, 32) || version < 1 || index < 0 || index >= 8 {
		return "", "", ErrNotFound
	}
	var owner, digest string
	err := s.pool.QueryRow(ctx, `
		SELECT owner_id,attachments[$3::integer] FROM poketto_public_posts
		WHERE id=$1 AND version=$2 AND active AND cardinality(attachments)>=$3`,
		postID, version, index+1).Scan(&owner, &digest)
	return owner, digest, rowError(err)
}
