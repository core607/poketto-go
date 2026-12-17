// Package agents owns revocable, account-bound capabilities for personal clients.
package agents

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrDenied = errors.New("agent permission missing or expired")
var ErrInvalid = errors.New("invalid agent settings")
var ErrConflict = errors.New("agent permissions changed")

type Store struct{ db *pgxpool.Pool }

type Permissions struct {
	Read, Write, Profile, Media bool
	Workspace                   bool   // Set by the server when the owner accepts the current workspace policy.
	SteamID                     string // Local immutable connection ID, never a provider account ID.
	Draft                       bool
}

type Key struct {
	ID, Owner, Name string
	Expires         time.Time
	Revision        int64
	Permissions
}

func New(ctx context.Context, db *pgxpool.Pool) (*Store, error) {
	_, err := db.Exec(ctx, `CREATE TABLE IF NOT EXISTS poketto_agent_keys (
 id text PRIMARY KEY, owner text NOT NULL REFERENCES poketto_users(id) ON DELETE CASCADE,
 name text NOT NULL, token_hash bytea UNIQUE NOT NULL CHECK(octet_length(token_hash)=32),
 expires_at timestamptz NOT NULL DEFAULT now()+interval '90 days',
 read_notes boolean NOT NULL, write_notes boolean NOT NULL, execute boolean NOT NULL, profile boolean NOT NULL,
 steam_link text NOT NULL, draft boolean NOT NULL,
 CHECK (NOT draft OR steam_link <> ''), CHECK (NOT write_notes OR read_notes)
 );
 ALTER TABLE poketto_agent_keys ADD COLUMN IF NOT EXISTS read_images boolean NOT NULL DEFAULT false CHECK (NOT read_images OR read_notes);
 ALTER TABLE poketto_agent_keys ADD COLUMN IF NOT EXISTS revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0);
 ALTER TABLE poketto_agent_keys ADD COLUMN IF NOT EXISTS retain boolean NOT NULL DEFAULT false CHECK (NOT retain OR execute);
 CREATE INDEX IF NOT EXISTS poketto_keys_owner ON poketto_agent_keys(owner,expires_at);`+copySchema)
	if err != nil {
		return nil, err
	}
	return &Store{db}, nil
}

func randomID(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func (p Permissions) valid() bool {
	return (!(p.Write || p.Media) || p.Read) && (!p.Draft || p.SteamID != "") && (p.Read || p.Profile || p.SteamID != "")
}

// Issue returns the secret exactly once. Browser sessions are never agent keys.
func (s *Store) Issue(ctx context.Context, owner, name string, p Permissions) (string, error) {
	name = strings.TrimSpace(name)
	if !p.valid() || name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 48 || strings.ContainsAny(name, "\x00\r\n") {
		return "", ErrInvalid
	}
	token := "pkt_" + randomID(32)
	digest := sha256.Sum256([]byte(token))
	_, err := s.db.Exec(ctx, `INSERT INTO poketto_agent_keys
 (id,owner,name,token_hash,read_notes,write_notes,execute,steam_link,draft,profile,read_images,retain)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$7)`, randomID(16), owner, name, digest[:], p.Read, p.Write, p.Workspace, p.SteamID, p.Draft, p.Profile, p.Media)
	if err != nil {
		return "", err
	}
	return token, nil
}

// Read both legacy columns together so enabling the workspace service never
// upgrades an execution-only key. New grants always write the same value.
const projection = `SELECT id,owner,name,expires_at,read_notes,write_notes,(execute AND retain),steam_link,draft,profile,read_images,revision
 FROM poketto_agent_keys WHERE expires_at > statement_timestamp() AND `

func scan(row pgx.Row) (Key, error) {
	var k Key
	err := row.Scan(&k.ID, &k.Owner, &k.Name, &k.Expires, &k.Read, &k.Write, &k.Workspace, &k.SteamID, &k.Draft, &k.Profile, &k.Media, &k.Revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return Key{}, ErrDenied
	}
	return k, err
}

func (s *Store) Resolve(ctx context.Context, token string) (Key, error) {
	if !strings.HasPrefix(token, "pkt_") || len(token) != 68 {
		return Key{}, ErrDenied
	}
	digest := sha256.Sum256([]byte(token))
	return scan(s.db.QueryRow(ctx, projection+"token_hash=$1", digest[:]))
}

func (s *Store) Current(ctx context.Context, k Key) error {
	latest, err := scan(s.db.QueryRow(ctx, projection+"owner=$1 AND id=$2", k.Owner, k.ID))
	if err != nil || latest.Revision != k.Revision || latest.Permissions != k.Permissions {
		return ErrDenied
	}
	return nil
}

func (s *Store) List(ctx context.Context, owner string) ([]Key, error) {
	rows, err := s.db.Query(ctx, projection+"owner=$1 ORDER BY expires_at DESC", owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var keys []Key
	for rows.Next() {
		key, err := scan(rows)
		if err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, rows.Err()
}

// Update only applies the grant the owner reviewed. Even restoring identical
// permissions must invalidate requests admitted under an earlier revision.
func (s *Store) Update(ctx context.Context, owner, id string, expected int64, p Permissions) error {
	if !p.valid() {
		return ErrInvalid
	}
	tag, err := s.db.Exec(ctx, `UPDATE poketto_agent_keys SET read_notes=$3,write_notes=$4,execute=$5,steam_link=$6,draft=$7,profile=$8,read_images=$9,retain=$5,revision=revision+1
 WHERE owner=$1 AND id=$2 AND revision=$10 AND expires_at > statement_timestamp()`, owner, id, p.Read, p.Write, p.Workspace, p.SteamID, p.Draft, p.Profile, p.Media, expected)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		if _, err := scan(s.db.QueryRow(ctx, projection+"owner=$1 AND id=$2", owner, id)); err != nil {
			return err
		}
		return ErrConflict
	}
	return nil
}

func (s *Store) Revoke(ctx context.Context, owner, id string) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM poketto_agent_keys WHERE owner=$1 AND id=$2`, owner, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrDenied
	}
	return nil
}
