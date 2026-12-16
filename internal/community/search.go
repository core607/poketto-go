package community

import (
	"context"
	"strings"
)

func (s *Store) TopicCounts(ctx context.Context) (authors, works int, err error) {
	err = s.pool.QueryRow(ctx, `SELECT count(DISTINCT owner_id), count(*) FROM poketto_public_posts WHERE active AND topic`).Scan(&authors, &works)
	return
}

func validSearch(q string, number int) bool {
	return textOK(q, 200) && number >= 1 && number <= 1_000_000
}

func (s *Store) SearchPosts(ctx context.Context, viewerID, q string, number int) (Page[Post], error) {
	if !validSearch(q, number) {
		return Page[Post]{}, ErrInvalid
	}
	return s.feed(ctx, viewerID, "recent", number, "", `
 SELECT p.id,'',p.published_at FROM poketto_public_posts p JOIN poketto_users u ON p.owner_id=u.id
 LEFT JOIN poketto_profiles pr ON p.owner_id=pr.owner_id
 WHERE p.active AND strpos(lower(concat_ws(' ',p.title,p.description,p.body,u.username,pr.display_name,
    CASE WHEN p.topic THEN '坐慢车去看海' END,
    CASE COALESCE(NULLIF(p.format,''),p.kind)
      WHEN 'note' THEN '笔记 手记' WHEN 'album' THEN '相册' WHEN 'audio' THEN '声音'
      WHEN 'interactive' THEN '互动' WHEN 'showcase' THEN '游戏展柜' END,
    (SELECT string_agg(concat_ws(' ',g->>'name',g->>'review'),' ') FROM jsonb_array_elements(p.showcase->'games') g)
 )),lower($6))>0`, strings.TrimSpace(q))
}

// Authors excludes inactive accounts and accounts with only private content.
// A saved public profile is discoverable even before its first publication.
func (s *Store) Authors(ctx context.Context, viewerID, q string, number int, following bool) (Page[Profile], error) {
	if !validSearch(q, number) {
		return Page[Profile]{}, ErrInvalid
	}
	rows, err := s.pool.Query(ctx, `
 SELECT u.id,u.username,COALESCE(NULLIF(pr.display_name,''),u.username),u.is_bot,COALESCE(pr.bio,''),
 COALESCE(pr.public_theme,'sea'),`+authorCounts+`
 FROM poketto_users u LEFT JOIN poketto_profiles pr ON pr.owner_id=u.id
 WHERE CASE WHEN $5 THEN EXISTS(SELECT FROM poketto_follows f WHERE f.follower_id=$1 AND f.target_id=u.id)
 ELSE pr.owner_id IS NOT NULL OR EXISTS(SELECT FROM poketto_public_posts p WHERE p.active AND p.owner_id=u.id) END
 AND strpos(lower(concat_ws(' ',u.username,pr.display_name,pr.bio)),lower($2))>0
 ORDER BY works DESC,followers DESC,u.username_key LIMIT $3 OFFSET $4`, viewerID, strings.TrimSpace(q), maxFeed+1, (number-1)*maxFeed, following)
	if err != nil {
		return Page[Profile]{}, err
	}
	defer rows.Close()
	out := []Profile{}
	for rows.Next() {
		var p Profile
		if err := rows.Scan(&p.ID, &p.Username, &p.DisplayName, &p.IsBot, &p.Bio, &p.PublicTheme, &p.Followers, &p.Following, &p.Followed, &p.Works); err != nil {
			return Page[Profile]{}, err
		}
		out = append(out, p)
	}
	return limitPage(out, maxFeed), rows.Err()
}

// The directory reads only published game names and IDs. Reviews and playtime
// belong to their respective posts, never to the game's directory entry.
const publicGames = `SELECT DISTINCT ON (g->>'app_id') g->>'app_id' AS id,g->>'name' AS name
 FROM poketto_public_posts p CROSS JOIN LATERAL jsonb_array_elements(p.showcase->'games') g
 WHERE p.active AND p.kind='showcase' ORDER BY g->>'app_id',p.published_at DESC,p.id`

func (s *Store) Games(ctx context.Context, q string, number int) (Page[Game], error) {
	if !validSearch(q, number) {
		return Page[Game]{}, ErrInvalid
	}
	rows, err := s.pool.Query(ctx, `SELECT id::bigint,name FROM (`+publicGames+`) games
 WHERE strpos(lower(name),lower($1))>0 ORDER BY name,id LIMIT $2 OFFSET $3`, strings.TrimSpace(q), maxFeed+1, (number-1)*maxFeed)
	if err != nil {
		return Page[Game]{}, err
	}
	defer rows.Close()
	out := []Game{}
	for rows.Next() {
		var g Game
		if err := rows.Scan(&g.AppID, &g.Name); err != nil {
			return Page[Game]{}, err
		}
		out = append(out, g)
	}
	return limitPage(out, maxFeed), rows.Err()
}

func (s *Store) GamePosts(ctx context.Context, viewerID string, appID uint32, number int) (Game, Page[Post], error) {
	var g Game
	if appID == 0 || !validSearch("", number) {
		return g, Page[Post]{}, ErrInvalid
	}
	err := s.pool.QueryRow(ctx, `SELECT id::bigint,name FROM (`+publicGames+`) games WHERE id::bigint=$1`, appID).Scan(&g.AppID, &g.Name)
	if err != nil {
		return g, Page[Post]{}, rowError(err)
	}
	posts, err := s.feed(ctx, viewerID, "recent", number, "", `
 SELECT id,'',published_at FROM poketto_public_posts WHERE active AND kind='showcase'
 AND showcase->'games' @> jsonb_build_array(jsonb_build_object('app_id',$6::bigint))`, appID)
	return g, posts, err
}

func (s *Store) CardPosts(ctx context.Context, ownerID string) ([]Post, []string, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+previewColumns+`, '', '', false, false,
 array_position(pr.card_picks,p.id) IS NOT NULL FROM poketto_public_posts p
 JOIN poketto_users u ON u.id=p.owner_id LEFT JOIN poketto_profiles pr ON pr.owner_id=p.owner_id
 WHERE p.active AND p.owner_id=$1 ORDER BY array_position(pr.card_picks,p.id) NULLS LAST,p.published_at DESC,p.id`, ownerID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	out := []Post{}
	picks := []string{}
	for rows.Next() {
		var selected bool
		post, err := scanPost(rows, &selected)
		if err != nil {
			return nil, nil, err
		}
		if selected {
			picks = append(picks, post.ID)
		}
		out = append(out, post)
	}
	return out, picks, rows.Err()
}
