// Package community owns explicitly published snapshots and community interactions.
package community

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrInvalid   = errors.New("invalid community input")
	ErrNotFound  = errors.New("community item not found")
	ErrConflict  = errors.New("community item changed")
	ErrForbidden = errors.New("community action unavailable")
)

const (
	KindNote      = "note"
	KindShowcase  = "showcase"
	FeedDiscover  = "discover"
	FeedFollowing = "following"
	FeedSaved     = "saved"
	MaxGames      = 24
)

type Store struct{ pool *pgxpool.Pool }

const schema = `
CREATE TABLE IF NOT EXISTS poketto_profiles (
	owner_id text PRIMARY KEY REFERENCES poketto_users(id) ON DELETE CASCADE,
	display_name text NOT NULL, bio text NOT NULL,
	world_enabled boolean NOT NULL, world_intro text NOT NULL,
	world_theme text NOT NULL,
	world_order text NOT NULL CHECK(world_order IN ('recent','writing','games'))
);
ALTER TABLE poketto_profiles DROP CONSTRAINT IF EXISTS poketto_profiles_world_theme_check;
ALTER TABLE poketto_profiles ADD CONSTRAINT poketto_profiles_world_theme_check
    CHECK(world_theme IN ('fern','peach','night','sea','tools','print'));
ALTER TABLE poketto_profiles ADD COLUMN IF NOT EXISTS revision bigint NOT NULL DEFAULT 1;
ALTER TABLE poketto_profiles ADD COLUMN IF NOT EXISTS public_theme text;
ALTER TABLE poketto_profiles ADD COLUMN IF NOT EXISTS card_picks text[];
CREATE TABLE IF NOT EXISTS poketto_profile_drafts (
	owner_id text PRIMARY KEY REFERENCES poketto_users(id) ON DELETE CASCADE,
	settings jsonb NOT NULL
);
CREATE TABLE IF NOT EXISTS poketto_public_posts (
	id text PRIMARY KEY,
	owner_id text NOT NULL REFERENCES poketto_users(id) ON DELETE CASCADE,
	kind text NOT NULL CHECK(kind IN ('note','showcase')),
	source_id text NOT NULL,
	source_revision text NOT NULL,
	title text NOT NULL,
	body text NOT NULL,
	attachments text[] NOT NULL,
	showcase jsonb NOT NULL,
	allow_repost boolean NOT NULL,
	allow_remix boolean NOT NULL,
	active boolean NOT NULL,
	version bigint NOT NULL CHECK(version > 0),
	published_at timestamptz NOT NULL,
	UNIQUE(owner_id, kind, source_id)
);
ALTER TABLE poketto_public_posts
    ADD COLUMN IF NOT EXISTS format text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS description text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS topic boolean NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS credit text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS remix_of text NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS poketto_remixes ON poketto_public_posts(remix_of) WHERE active AND remix_of<>'';
CREATE INDEX IF NOT EXISTS poketto_public_posts_feed ON poketto_public_posts(published_at DESC, id) WHERE active;
CREATE INDEX IF NOT EXISTS poketto_public_posts_profile ON poketto_public_posts(owner_id, published_at DESC, id) WHERE active;
CREATE TABLE IF NOT EXISTS poketto_follows (
	follower_id text NOT NULL REFERENCES poketto_users(id) ON DELETE CASCADE,
	target_id text NOT NULL REFERENCES poketto_users(id) ON DELETE CASCADE,
	PRIMARY KEY(follower_id,target_id), CHECK(follower_id <> target_id)
);
ALTER TABLE poketto_follows ADD COLUMN IF NOT EXISTS created_at timestamptz NOT NULL DEFAULT statement_timestamp();
CREATE INDEX IF NOT EXISTS poketto_follows_target ON poketto_follows(target_id);
CREATE TABLE IF NOT EXISTS poketto_comments (
	id text PRIMARY KEY,
	post_id text NOT NULL REFERENCES poketto_public_posts(id) ON DELETE CASCADE,
	author_id text NOT NULL REFERENCES poketto_users(id) ON DELETE CASCADE,
	body text NOT NULL,
	created_at timestamptz NOT NULL DEFAULT statement_timestamp()
);
CREATE INDEX IF NOT EXISTS poketto_comments_post ON poketto_comments(post_id, created_at DESC, id);
CREATE TABLE IF NOT EXISTS poketto_reposts (
	user_id text NOT NULL REFERENCES poketto_users(id) ON DELETE CASCADE,
	post_id text NOT NULL REFERENCES poketto_public_posts(id) ON DELETE CASCADE,
	created_at timestamptz NOT NULL DEFAULT statement_timestamp(),
	PRIMARY KEY(user_id,post_id)
);
CREATE INDEX IF NOT EXISTS poketto_reposts_post ON poketto_reposts(post_id);
CREATE TABLE IF NOT EXISTS poketto_likes (
    user_id text NOT NULL REFERENCES poketto_users(id) ON DELETE CASCADE,
    post_id text NOT NULL REFERENCES poketto_public_posts(id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    PRIMARY KEY (user_id,post_id)
);
CREATE INDEX IF NOT EXISTS poketto_likes_post ON poketto_likes(post_id);
CREATE TABLE IF NOT EXISTS poketto_read_notices (
    owner_id text NOT NULL REFERENCES poketto_users(id) ON DELETE CASCADE,
    notice_id text NOT NULL,
    PRIMARY KEY (owner_id,notice_id)
);
CREATE TABLE IF NOT EXISTS poketto_bookmarks (
	user_id text NOT NULL REFERENCES poketto_users(id) ON DELETE CASCADE,
	post_id text NOT NULL REFERENCES poketto_public_posts(id) ON DELETE CASCADE,
	created_at timestamptz NOT NULL DEFAULT statement_timestamp(),
	PRIMARY KEY(user_id,post_id)
);
`

func New(ctx context.Context, pool *pgxpool.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("community store requires a PostgreSQL pool")
	}
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('poketto.community.schema', 0))"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, schema)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("initialize community: %w", err)
	}
	return &Store{pool: pool}, nil
}

func publicID() string {
	var id [16]byte
	rand.Read(id[:])
	return hex.EncodeToString(id[:])
}

func isHex(value string, size int) bool {
	if len(value) != size {
		return false
	}
	for i := range len(value) {
		c := value[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

var usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{3,32}$`)

func textOK(value string, limit int) bool {
	return utf8.ValidString(value) && utf8.RuneCountInString(value) <= limit && !strings.ContainsRune(value, 0)
}

func shortText(value string, limit int) bool {
	return textOK(value, limit) && !strings.ContainsAny(value, "\n\r\v\f\u0085\u2028\u2029")
}

func in(value string, options ...string) bool {
	return slices.Contains(options, value)
}

func rowError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}
