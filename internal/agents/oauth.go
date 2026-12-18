package agents

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const oauthSchema = `
ALTER TABLE poketto_agent_keys ADD COLUMN IF NOT EXISTS oauth boolean NOT NULL DEFAULT false;
CREATE TABLE IF NOT EXISTS poketto_oauth_grants (
 key_id text PRIMARY KEY REFERENCES poketto_agent_keys(id) ON DELETE CASCADE,
 client_id text NOT NULL, redirect_uri text NOT NULL, resource text NOT NULL, challenge text NOT NULL
);
CREATE TABLE IF NOT EXISTS poketto_oauth_tokens (
 token_hash bytea PRIMARY KEY CHECK(octet_length(token_hash)=32),
 key_id text NOT NULL REFERENCES poketto_oauth_grants(key_id) ON DELETE CASCADE,
 kind text NOT NULL CHECK(kind IN ('code','access','refresh')), used boolean NOT NULL DEFAULT false,
 expires_at timestamptz NOT NULL, issued_revision bigint
);
CREATE INDEX IF NOT EXISTS poketto_oauth_tokens_key ON poketto_oauth_tokens(key_id,expires_at);
`

type CodeGrant struct {
	ClientID, RedirectURI, Resource, Challenge string
}

type Tokens struct {
	AccessToken, RefreshToken string
	ExpiresIn                 int
	Permissions               Permissions
}

func (p Permissions) Scope() string {
	var scopes []string
	for _, s := range []struct {
		name    string
		allowed bool
	}{
		{"read", p.Read}, {"media", p.Media}, {"write", p.Write},
		{"profile", p.Profile}, {"steam", p.SteamID != ""}, {"draft", p.Draft},
	} {
		if s.allowed {
			scopes = append(scopes, s.name)
		}
	}
	return strings.Join(scopes, " ")
}

func sameScope(a, b string) bool {
	x, y := strings.Split(a, " "), strings.Split(b, " ")
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}

// Keep the backing key's 90-day default independent of daylight saving.
func (s *Store) oauthTx(ctx context.Context) (pgx.Tx, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec(ctx, "SET LOCAL TIME ZONE 'UTC'; SET LOCAL lock_timeout='2s'"); err != nil {
		tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}

// Authorize binds the reviewed permissions and exact callback to one connection.
func (s *Store) Authorize(ctx context.Context, owner, name, alias string, p Permissions, g CodeGrant) (string, error) {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(g.Challenge)
	if g.ClientID == "" || g.RedirectURI == "" || g.Resource == "" || err != nil || len(raw) != 32 || len(g.Challenge) != 43 {
		return "", ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tx, err := s.oauthTx(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	id, err := insertKey(ctx, tx, owner, name, alias, p, "")
	if err != nil {
		return "", err
	}
	code := "pkc_" + randomID(32)
	_, err = tx.Exec(ctx, `WITH expired AS (
 DELETE FROM poketto_agent_keys WHERE owner=$7 AND oauth AND expires_at<=now()
), grant_row AS (
 INSERT INTO poketto_oauth_grants(key_id,client_id,redirect_uri,resource,challenge)
 VALUES ($1,$2,$3,$4,$5) RETURNING key_id
)
INSERT INTO poketto_oauth_tokens(token_hash,key_id,kind,expires_at)
 SELECT $6,key_id,'code',now()+interval '5 minutes' FROM grant_row`,
		id, g.ClientID, g.RedirectURI, g.Resource, g.Challenge, digest(code), owner)
	if err != nil {
		return "", err
	}
	if err = tx.Commit(ctx); err != nil {
		return "", err
	}
	return code, nil
}

var verifierFormat = regexp.MustCompile(`^[a-zA-Z0-9._~-]{43,128}$`)

func (s *Store) Exchange(ctx context.Context, g CodeGrant, code, verifier string, refreshable bool) (Tokens, error) {
	if !verifierFormat.MatchString(verifier) {
		return Tokens{}, ErrDenied
	}
	g.Challenge = base64.RawURLEncoding.EncodeToString(digest(verifier))
	return s.redeem(ctx, g, "code", code, "", refreshable)
}

func (s *Store) Refresh(ctx context.Context, clientID, resource, refresh, scope string) (Tokens, error) {
	return s.redeem(ctx, CodeGrant{ClientID: clientID, Resource: resource}, "refresh", refresh, scope, true)
}

// Lock the backing key first, then read consumption in a fresh statement.
// A concurrent loser must see the winner's commit before deciding replay.
// Keep spent proof digests until the connection expires, even after later rotations.
func (s *Store) redeem(ctx context.Context, g CodeGrant, kind, secret, scope string, refreshable bool) (Tokens, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tx, err := s.oauthTx(ctx)
	if err != nil {
		return Tokens{}, err
	}
	defer tx.Rollback(ctx)
	hash := digest(secret)
	k, err := scan(tx.QueryRow(ctx, projection+`oauth AND id=(
 SELECT key_id FROM poketto_oauth_tokens JOIN poketto_oauth_grants USING(key_id)
 WHERE token_hash=$1 AND kind=$2 AND client_id=$3 AND resource=$4
 AND (kind='refresh' OR (redirect_uri=$5 AND challenge=$6))
) FOR UPDATE`, hash, kind, g.ClientID, g.Resource, g.RedirectURI, g.Challenge))
	if err != nil {
		return Tokens{}, err
	}
	var used bool
	err = tx.QueryRow(ctx, `SELECT used FROM poketto_oauth_tokens
 WHERE token_hash=$1 AND (used OR expires_at>statement_timestamp())`, hash).Scan(&used)
	if errors.Is(err, pgx.ErrNoRows) {
		return Tokens{}, ErrDenied
	}
	if err != nil {
		return Tokens{}, err
	}
	if used {
		if _, err = tx.Exec(ctx, "DELETE FROM poketto_agent_keys WHERE id=$1", k.ID); err != nil {
			return Tokens{}, err
		}
		if err = tx.Commit(ctx); err != nil {
			return Tokens{}, err
		}
		return Tokens{}, ErrDenied
	}
	if scope != "" && !sameScope(k.Scope(), scope) {
		return Tokens{}, ErrInvalid
	}
	if _, err = tx.Exec(ctx, "UPDATE poketto_oauth_tokens SET used=true WHERE token_hash=$1", hash); err != nil {
		return Tokens{}, err
	}
	t := Tokens{AccessToken: "pka_" + randomID(32), Permissions: k.Permissions}
	if refreshable {
		t.RefreshToken = "pkr_" + randomID(32)
		if _, err = tx.Exec(ctx, `INSERT INTO poketto_oauth_tokens(token_hash,key_id,kind,expires_at)
        VALUES ($1,$2,'refresh',least($3::timestamptz,statement_timestamp()+interval '720 hours'))`, digest(t.RefreshToken), k.ID, k.Expires); err != nil {
			return Tokens{}, err
		}
	}
	err = tx.QueryRow(ctx, `WITH cleanup AS (
 DELETE FROM poketto_oauth_tokens WHERE key_id=$1 AND kind='access' AND expires_at<=statement_timestamp()
)
 INSERT INTO poketto_oauth_tokens(token_hash,key_id,kind,expires_at,issued_revision)
 VALUES ($2,$1,'access',least($3::timestamptz,statement_timestamp()+interval '10 minutes'),$4)
 RETURNING floor(extract(epoch FROM expires_at-statement_timestamp()))::int`,
		k.ID, digest(t.AccessToken), k.Expires, k.Revision).Scan(&t.ExpiresIn)
	if err != nil {
		return Tokens{}, err
	}
	if t.ExpiresIn <= 0 {
		return Tokens{}, ErrDenied
	}
	if err = tx.Commit(ctx); err != nil {
		return Tokens{}, err
	}
	return t, nil
}

const liveAccess = `EXISTS (SELECT 1 FROM poketto_oauth_tokens t
 WHERE t.key_id=poketto_agent_keys.id AND t.token_hash=$2 AND t.kind='access'
 AND t.issued_revision=poketto_agent_keys.revision AND t.expires_at>statement_timestamp())`

func (s *Store) ResolveOAuth(ctx context.Context, token, resource string) (Key, error) {
	if len(token) != 68 || !strings.HasPrefix(token, "pka_") {
		return Key{}, ErrDenied
	}
	hash := sha256.Sum256([]byte(token))
	k, err := scan(s.db.QueryRow(ctx, projection+`oauth AND id IN
 (SELECT key_id FROM poketto_oauth_grants WHERE resource=$1) AND `+liveAccess, resource, hash[:]))
	if err != nil {
		return Key{}, err
	}
	k.accessHash = hash
	return k, nil
}
