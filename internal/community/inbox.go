package community

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

type Notice struct {
	ID, Kind, Username, DisplayName, PostID, Title, Body string
	CreatedAt                                            time.Time
	Read, IsBot                                          bool
}

func (s *Store) SetLike(ctx context.Context, actorID, postID string, expected int64, enabled bool) error {
	if !isHex(actorID, 32) || !isHex(postID, 32) || expected < 1 {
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
		if enabled {
			_, err = tx.Exec(ctx, "INSERT INTO poketto_likes(user_id,post_id) VALUES($1,$2) ON CONFLICT DO NOTHING", actorID, postID)
		} else {
			_, err = tx.Exec(ctx, "DELETE FROM poketto_likes WHERE user_id=$1 AND post_id=$2", actorID, postID)
		}
		return err
	})
}

// Derive messages from live public actions. Undoing an action or withdrawing
// a post leaves no copy of its contents in another user's inbox. A private
// adaptation first appears here when its author publishes it.
const notices = `
 WITH owned AS (
  SELECT id,title FROM poketto_public_posts WHERE owner_id=$1 AND active
 ), activity(kind,actor,post_id,title,body,created_at,reference) AS (
  SELECT 'comment',c.author_id,p.id,p.title,c.body,c.created_at,c.id FROM owned p JOIN poketto_comments c ON p.id=c.post_id
  UNION ALL
  SELECT 'like',l.user_id,p.id,p.title,'',l.created_at,'' FROM owned p JOIN poketto_likes l ON p.id=l.post_id
  UNION ALL
  SELECT 'repost',r.user_id,p.id,p.title,'',r.created_at,'' FROM owned p JOIN poketto_reposts r ON p.id=r.post_id
  UNION ALL
  SELECT 'follow',f.follower_id,'','','',f.created_at,'' FROM poketto_follows f WHERE target_id=$1
  UNION ALL
  SELECT 'remix',r.owner_id,r.id,r.title,p.title,r.published_at,'' FROM owned p
   JOIN poketto_public_posts r ON r.remix_of=p.id WHERE r.active
 ), events AS (
  SELECT md5(concat_ws('/',kind,actor,post_id,reference,extract(epoch FROM created_at))) AS id,*
  FROM activity WHERE actor<>$1
 )
`

func (s *Store) Inbox(ctx context.Context, ownerID, kind string, number int) (Page[Notice], int, error) {
	if !isHex(ownerID, 32) || !in(kind, "", "like", "follow", "comment", "remix", "repost") || number < 1 || number > 1_000_000 {
		return Page[Notice]{}, 0, ErrInvalid
	}
	var unread int
	err := s.pool.QueryRow(ctx, notices+`SELECT count(*) FROM events e WHERE NOT EXISTS
 (SELECT FROM poketto_read_notices n WHERE n.owner_id=$1 AND n.notice_id=e.id)`, ownerID).Scan(&unread)
	if err != nil {
		return Page[Notice]{}, 0, err
	}
	rows, err := s.pool.Query(ctx, notices+`
 SELECT e.id,e.kind,u.username,COALESCE(NULLIF(pr.display_name,''),u.username),u.is_bot,e.post_id,e.title,
 e.body,e.created_at,n.notice_id IS NOT NULL
 FROM events e JOIN poketto_users u ON e.actor=u.id
 LEFT JOIN poketto_profiles pr ON pr.owner_id=u.id
 LEFT JOIN poketto_read_notices n ON n.owner_id=$1 AND n.notice_id=e.id
 WHERE $2='' OR e.kind=$2 ORDER BY e.created_at DESC,e.id LIMIT $3 OFFSET $4`, ownerID, kind, maxFeed+1, (number-1)*maxFeed)
	if err != nil {
		return Page[Notice]{}, 0, err
	}
	defer rows.Close()
	out := []Notice{}
	for rows.Next() {
		var n Notice
		if err := rows.Scan(&n.ID, &n.Kind, &n.Username, &n.DisplayName, &n.IsBot, &n.PostID, &n.Title, &n.Body, &n.CreatedAt, &n.Read); err != nil {
			return Page[Notice]{}, 0, err
		}
		out = append(out, n)
	}
	return limitPage(out, maxFeed), unread, rows.Err()
}

func (s *Store) MarkRead(ctx context.Context, ownerID, id string) error {
	if !isHex(ownerID, 32) || id != "" && !isHex(id, 32) {
		return ErrInvalid
	}
	_, err := s.pool.Exec(ctx, notices+`
 INSERT INTO poketto_read_notices(owner_id,notice_id)
 SELECT $1,id FROM events WHERE $2='' OR id=$2 ON CONFLICT DO NOTHING`, ownerID, id)
	return err
}
