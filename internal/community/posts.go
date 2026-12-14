package community

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type PublishOptions struct {
	AllowRepost bool
	AllowRemix  bool
}

type NoteSnapshot struct {
	ID, Revision, Title, Body string
	Attachments               []string
}

type Game struct {
	AppID           uint32 `json:"app_id"`
	Name            string `json:"name"`
	PlaytimeMinutes *int   `json:"playtime_minutes,omitempty"`
}

type Showcase struct {
	ID, Title, Description string
	Demo                   bool
	Games                  []Game
}

type Post struct {
	ID, OwnerID, Username, DisplayName string
	Kind, Title, Body                  string
	Attachments                        []string
	Games                              []Game
	Demo, Active                       bool
	PublishOptions
	Version                int64
	PublishedAt            time.Time
	Saved, Reposted        bool
	Reposter, ReposterName string
}

type publication struct {
	kind, sourceID, revision, title, body string
	attachments                           []string
	showcase                              []byte
	options                               PublishOptions
	expected                              *int64
}

func (s *Store) PublishNote(ctx context.Context, ownerID string, snapshot NoteSnapshot, opts PublishOptions, expected int64) (Post, error) {
	if !isHex(ownerID, 32) || !isHex(snapshot.ID, 32) || !isHex(snapshot.Revision, 40) || expected < 0 ||
		strings.TrimSpace(snapshot.Title) == "" || !textOK(snapshot.Title, 200) || len(snapshot.Body) > 1<<20 ||
		!textOK(snapshot.Body, 1<<20) || len(snapshot.Attachments) > 8 {
		return Post{}, ErrInvalid
	}
	seen := make(map[string]bool, len(snapshot.Attachments))
	for _, digest := range snapshot.Attachments {
		if !isHex(digest, 64) || seen[digest] {
			return Post{}, ErrInvalid
		}
		seen[digest] = true
	}
	data := publication{
		kind: KindNote, sourceID: snapshot.ID, revision: snapshot.Revision, title: snapshot.Title, body: snapshot.Body,
		attachments: append([]string{}, snapshot.Attachments...), showcase: []byte("{}"), options: opts, expected: &expected,
	}
	var published Post
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		published, err = writePublication(ctx, tx, ownerID, data)
		return err
	})
	if err != nil {
		return Post{}, err
	}
	return published, nil
}

func (s *Store) PublishShowcase(ctx context.Context, ownerID string, snapshot Showcase, opts PublishOptions) (Post, error) {
	var published Post
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		published, err = s.PublishShowcaseTx(ctx, tx, ownerID, snapshot, opts)
		return err
	})
	if err != nil {
		return Post{}, err
	}
	return published, nil
}

// PublishShowcaseTx shares the provider confirmation transaction. Its caller
// commits the selected data and publication together.
func (s *Store) PublishShowcaseTx(ctx context.Context, tx pgx.Tx, ownerID string, snapshot Showcase, opts PublishOptions) (Post, error) {
	if opts.AllowRepost || opts.AllowRemix {
		return Post{}, ErrForbidden
	}
	snapshot.Title = strings.TrimSpace(snapshot.Title)
	if !isHex(ownerID, 32) || !usernamePattern.MatchString(snapshot.ID) ||
		snapshot.Title == "" || !shortText(snapshot.Title, 200) || !textOK(snapshot.Description, 2000) ||
		len(snapshot.Games) == 0 || len(snapshot.Games) > MaxGames {
		return Post{}, ErrInvalid
	}
	seen := make(map[uint32]bool, len(snapshot.Games))
	for _, game := range snapshot.Games {
		if game.AppID == 0 || seen[game.AppID] || strings.TrimSpace(game.Name) == "" || !shortText(game.Name, 200) ||
			game.PlaytimeMinutes != nil && (*game.PlaytimeMinutes < 0 || *game.PlaytimeMinutes > 1<<31-1) {
			return Post{}, ErrInvalid
		}
		seen[game.AppID] = true
	}
	display := showcaseContent{Games: snapshot.Games, Demo: snapshot.Demo}
	raw, err := json.Marshal(display)
	if err != nil {
		return Post{}, err
	}
	digest := sha256.New()
	digest.Write([]byte(snapshot.Title))
	digest.Write([]byte{0})
	digest.Write([]byte(snapshot.Description))
	digest.Write([]byte{0})
	digest.Write(raw)
	data := publication{
		kind: KindShowcase, sourceID: snapshot.ID, revision: hex.EncodeToString(digest.Sum(nil)),
		title: snapshot.Title, body: snapshot.Description, attachments: []string{}, showcase: raw,
	}
	return writePublication(ctx, tx, ownerID, data)
}

type showcaseContent struct {
	Games []Game `json:"games"`
	Demo  bool   `json:"demo"`
}

func writePublication(ctx context.Context, tx pgx.Tx, ownerID string, data publication) (Post, error) {
	var id string
	err := tx.QueryRow(ctx, `
		INSERT INTO poketto_public_posts AS previous
			(id, owner_id, kind, source_id, source_revision, title, body, attachments, showcase,
			 allow_repost, allow_remix, active, version, published_at)
		SELECT $1, $2, $3, $4, $5, $6, $7, $8::text[], $9::jsonb, $10, $11, true, 1, statement_timestamp()
		WHERE COALESCE($12::bigint, 0)=0 OR EXISTS (
			SELECT 1 FROM poketto_public_posts WHERE owner_id=$2 AND kind=$3 AND source_id=$4 AND version=$12
		)
		ON CONFLICT (owner_id, kind, source_id) DO UPDATE SET
			source_revision=excluded.source_revision, title=excluded.title, body=excluded.body,
			attachments=excluded.attachments, showcase=excluded.showcase,
			allow_repost=excluded.allow_repost, allow_remix=excluded.allow_remix,
			active=true, version=previous.version+1, published_at=statement_timestamp()
		WHERE $12::bigint IS NULL OR previous.version=$12
		RETURNING id`, publicID(), ownerID, data.kind, data.sourceID, data.revision,
		data.title, data.body, data.attachments, data.showcase, data.options.AllowRepost,
		data.options.AllowRemix, data.expected).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Post{}, ErrConflict
	}
	if err != nil {
		return Post{}, err
	}
	if !data.options.AllowRepost {
		if _, err := tx.Exec(ctx, "DELETE FROM poketto_reposts WHERE post_id=$1", id); err != nil {
			return Post{}, err
		}
	}
	return queryPost(ctx, tx, ownerID, id, false)
}

// Publication returns the owning account's publication state for a private source.
func (s *Store) Publication(ctx context.Context, ownerID, kind, sourceID string) (Post, error) {
	if !isHex(ownerID, 32) || !in(kind, KindNote, KindShowcase) {
		return Post{}, ErrInvalid
	}
	var result Post
	err := s.pool.QueryRow(ctx, `
		SELECT id, kind, active, version, published_at, allow_repost, allow_remix, attachments
		FROM poketto_public_posts WHERE owner_id=$1 AND kind=$2 AND source_id=$3`,
		ownerID, kind, sourceID).Scan(&result.ID, &result.Kind, &result.Active, &result.Version, &result.PublishedAt,
		&result.AllowRepost, &result.AllowRemix, &result.Attachments)
	return result, rowError(err)
}

func (s *Store) Unpublish(ctx context.Context, ownerID, id string, expected int64) error {
	if !isHex(ownerID, 32) || !isHex(id, 32) || expected < 1 {
		return ErrInvalid
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var version int64
		err := tx.QueryRow(ctx, `
			SELECT version FROM poketto_public_posts
			WHERE id=$1 AND owner_id=$2 AND active FOR UPDATE`, id, ownerID).Scan(&version)
		if err != nil {
			return rowError(err)
		}
		if version != expected {
			return ErrConflict
		}
		if _, err := tx.Exec(ctx, `
			UPDATE poketto_public_posts SET active=false,version=version+1,
			title='',body='',source_revision='',attachments='{}',showcase='{}' WHERE id=$1`, id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "DELETE FROM poketto_reposts WHERE post_id=$1", id)
		return err
	})
}

type postQueryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

const postColumns = `
	p.id, p.owner_id, u.username, COALESCE(NULLIF(pr.display_name,''),u.username),
	p.kind, p.title, p.body, p.attachments, p.showcase, p.allow_repost, p.allow_remix,
	p.active, p.version, p.published_at,
	EXISTS (SELECT 1 FROM poketto_bookmarks b WHERE b.post_id=p.id AND b.user_id=$1),
	EXISTS (SELECT 1 FROM poketto_reposts r WHERE r.post_id=p.id AND r.user_id=$1)
`

func queryPost(ctx context.Context, db postQueryer, viewerID, id string, lock bool) (Post, error) {
	query := `SELECT ` + postColumns + `, '', ''
		FROM poketto_public_posts p JOIN poketto_users u ON u.id=p.owner_id
		LEFT JOIN poketto_profiles pr ON pr.owner_id=p.owner_id
		WHERE p.active AND p.id=$2`
	if lock {
		query += " FOR SHARE OF p"
	}
	return scanPost(db.QueryRow(ctx, query, viewerID, id))
}

func scanPost(row pgx.Row) (Post, error) {
	var p Post
	var structured []byte
	err := row.Scan(&p.ID, &p.OwnerID, &p.Username, &p.DisplayName, &p.Kind, &p.Title, &p.Body,
		&p.Attachments, &structured, &p.AllowRepost, &p.AllowRemix, &p.Active, &p.Version,
		&p.PublishedAt, &p.Saved, &p.Reposted, &p.Reposter, &p.ReposterName)
	if err != nil {
		return Post{}, rowError(err)
	}
	if p.Kind == KindShowcase {
		var display showcaseContent
		if err := json.Unmarshal(structured, &display); err != nil {
			return Post{}, err
		}
		p.Games, p.Demo = display.Games, display.Demo
	}
	return p, nil
}

func (s *Store) GetPost(ctx context.Context, viewerID, id string) (Post, error) {
	if !isHex(id, 32) {
		return Post{}, ErrNotFound
	}
	return queryPost(ctx, s.pool, viewerID, id, false)
}

// WithRemix holds permission for the selected snapshot through the private copy.
func (s *Store) WithRemix(ctx context.Context, actorID, id string, version int64, copy func(Post) error) error {
	if !isHex(actorID, 32) || !isHex(id, 32) || version < 1 || copy == nil {
		return ErrInvalid
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	post, err := queryPost(ctx, tx, actorID, id, true)
	if err != nil {
		return err
	}
	if post.Version != version {
		return ErrConflict
	}
	if !post.AllowRemix || post.Kind != KindNote {
		return ErrForbidden
	}
	return copy(post)
}
