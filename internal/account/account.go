// Package account provides local accounts and revocable PostgreSQL sessions.
package account

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SessionTTL is the fixed lifetime of a newly issued session.
const SessionTTL time.Duration = 7 * 24 * time.Hour

var (
	ErrInvalid     = errors.New("invalid username or password")
	ErrTaken       = errors.New("username already in use")
	ErrCredentials = errors.New("incorrect username or password")
	ErrSession     = errors.New("invalid or expired session")

	usernameFormat = regexp.MustCompile(`^[a-zA-Z0-9_-]{3,32}$`)
	tokenFormat    = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

const schema = `
CREATE TABLE IF NOT EXISTS poketto_users (
	id text PRIMARY KEY CHECK (id COLLATE "C" ~ '^[0-9a-f]{32}$'),
	username text NOT NULL CHECK (username COLLATE "C" ~ '^[a-zA-Z0-9_-]{3,32}$'),
	username_key text COLLATE "C" GENERATED ALWAYS AS (lower(username COLLATE "C")) STORED UNIQUE,
	password_salt bytea NOT NULL CHECK (octet_length(password_salt) = 16),
	password_hash bytea NOT NULL CHECK (octet_length(password_hash) = 32)
);
ALTER TABLE poketto_users ADD COLUMN IF NOT EXISTS is_bot boolean NOT NULL DEFAULT false;
CREATE TABLE IF NOT EXISTS poketto_sessions (
	token_digest bytea PRIMARY KEY CHECK (octet_length(token_digest) = 32),
	user_id text NOT NULL REFERENCES poketto_users (id) ON DELETE CASCADE,
	expires_at timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS poketto_sessions_user_expiry ON poketto_sessions (user_id, expires_at);
`

// User identifies an account. Username retains its registered spelling.
type User struct {
	ID       string
	Username string
	IsBot    bool
}

// Store manages accounts and sessions using a caller-owned connection pool.
type Store struct {
	pool        *pgxpool.Pool
	provision   func(context.Context, string) error
	unknownSalt [saltSize]byte
}

// New initializes the schema. When provided, provision must finish creating
// the user's storage before returning and must not acquire a connection from pool.
func New(ctx context.Context, pool *pgxpool.Pool, provision func(context.Context, string) error) (*Store, error) {
	if pool == nil {
		return nil, errors.New("account store requires a PostgreSQL pool")
	}

	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// IF NOT EXISTS alone does not serialize simultaneous catalog changes.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('poketto.account.schema', 0))`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, schema)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("initialize accounts: %w", err)
	}

	store := &Store{pool: pool, provision: provision}
	rand.Read(store.unknownSalt[:])
	return store, nil
}

// Register creates an account with its storage and issues its first session.
// An error prevents the database from publishing an account with failed storage.
func (s *Store) Register(ctx context.Context, username, password string) (User, string, error) {
	if !validCredentials(username, password) {
		return User{}, "", ErrInvalid
	}

	var salt [saltSize]byte
	rand.Read(salt[:])
	hash, err := derivePassword(ctx, password, salt[:])
	if err != nil {
		return User{}, "", err
	}

	user := User{ID: randomHex(16), Username: username}
	var token string
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		result, err := tx.Exec(ctx, `
			INSERT INTO poketto_users (id, username, password_salt, password_hash)
			VALUES ($1, $2, $3, $4) ON CONFLICT (username_key) DO NOTHING
		`, user.ID, user.Username, salt[:], hash)
		if err != nil {
			return fmt.Errorf("create account: %w", err)
		}
		if result.RowsAffected() == 0 {
			return ErrTaken
		}
		if s.provision != nil {
			if err := s.provision(ctx, user.ID); err != nil {
				return fmt.Errorf("provision account storage: %w", err)
			}
		}

		token, err = issueSession(ctx, tx, user.ID)
		return err
	})
	if err != nil {
		return User{}, "", err
	}
	return user, token, nil
}

// Login verifies the password and issues an independent session.
func (s *Store) Login(ctx context.Context, username, password string) (User, string, error) {
	if !validCredentials(username, password) {
		return User{}, "", ErrCredentials
	}

	var user User
	var salt, storedHash []byte
	err := s.pool.QueryRow(ctx, `
		SELECT id, username, is_bot, password_salt, password_hash
		FROM poketto_users WHERE username_key = $1
	`, strings.ToLower(username)).Scan(&user.ID, &user.Username, &user.IsBot, &salt, &storedHash)
	missing := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !missing {
		return User{}, "", fmt.Errorf("look up account: %w", err)
	}
	if missing {
		// Unknown users pay the same password-derivation cost.
		salt = s.unknownSalt[:]
	}

	hash, err := derivePassword(ctx, password, salt)
	if err != nil {
		return User{}, "", err
	}
	if missing || subtle.ConstantTimeCompare(hash, storedHash) != 1 {
		return User{}, "", ErrCredentials
	}

	token, err := issueSession(ctx, s.pool, user.ID)
	if err != nil {
		return User{}, "", err
	}
	return user, token, nil
}

// Session resolves a live session to its owner.
func (s *Store) Session(ctx context.Context, token string) (User, error) {
	if !tokenFormat.MatchString(token) {
		return User{}, ErrSession
	}
	digest := sha256.Sum256([]byte(token))
	var user User
	err := s.pool.QueryRow(ctx, `
		SELECT u.id, u.username, u.is_bot
		FROM poketto_sessions s JOIN poketto_users u ON u.id = s.user_id
		WHERE s.token_digest = $1 AND s.expires_at > statement_timestamp()
	`, digest[:]).Scan(&user.ID, &user.Username, &user.IsBot)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrSession
	}
	if err != nil {
		return User{}, fmt.Errorf("look up session: %w", err)
	}
	return user, nil
}

// Logout revokes the given session. Absent and already revoked tokens are safe to repeat.
func (s *Store) Logout(ctx context.Context, token string) error {
	if !tokenFormat.MatchString(token) {
		return nil
	}
	digest := sha256.Sum256([]byte(token))
	if _, err := s.pool.Exec(ctx, `DELETE FROM poketto_sessions WHERE token_digest = $1`, digest[:]); err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	return nil
}

type sessionWriter interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

func issueSession(ctx context.Context, db sessionWriter, userID string) (string, error) {
	token := randomHex(32)
	digest := sha256.Sum256([]byte(token))
	_, err := db.Exec(ctx, `
		WITH expired AS (
			DELETE FROM poketto_sessions WHERE user_id = $1 AND expires_at <= statement_timestamp()
		)
		INSERT INTO poketto_sessions (user_id, token_digest, expires_at)
		VALUES ($1, $2, statement_timestamp() + $3::integer * interval '1 second')
	`, userID, digest[:], int32(SessionTTL/time.Second))
	if err != nil {
		return "", fmt.Errorf("issue session: %w", err)
	}
	return token, nil
}

func validCredentials(username, password string) bool {
	return len(password) >= 10 && len(password) <= 128 && usernameFormat.MatchString(username)
}

func randomHex(size int) string {
	value := make([]byte, size)
	rand.Read(value)
	return hex.EncodeToString(value)
}
