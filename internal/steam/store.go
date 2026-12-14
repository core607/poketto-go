// Package steam owns verified, read-only Steam connections and private showcase drafts.
package steam

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotConnected  = errors.New("Steam is not connected")
	ErrChanged       = errors.New("Steam connection or preview changed")
	ErrInvalid       = errors.New("invalid Steam selection")
	ErrUnavailable   = errors.New("Steam data is unavailable")
	ErrUnconfigured  = errors.New("Steam integration is not configured")
	ErrAlreadyLinked = errors.New("Steam account is already linked")
	ErrVerification  = errors.New("Steam identity could not be verified")
	ErrRateLimited   = errors.New("Steam operation is temporarily rate limited")
	ErrProvider      = errors.New("Steam provider request failed")
)

// Status describes whether a Steam response established coverage of a collection.
type Status string

const (
	StatusUnknown     Status = "unknown"
	StatusAvailable   Status = "available"
	StatusUnavailable Status = "unavailable"
)

type Game struct {
	AppID           uint32 `json:"app_id"`
	Name            string `json:"name"`
	PlaytimeMinutes *int   `json:"playtime_minutes,omitempty"`
	RecentMinutes   *int   `json:"recent_minutes,omitempty"`
	InLibrary       bool   `json:"in_library"`
	RecentlyPlayed  bool   `json:"recently_played"`
}

type Achievement struct {
	Name     string `json:"name"`
	Unlocked bool   `json:"unlocked"`
}

type Achievements struct {
	AppID  uint32        `json:"app_id"`
	Status Status        `json:"status"`
	Items  []Achievement `json:"items"`
}

type Connection struct {
	ID        string    `json:"id"`
	SteamID   string    `json:"-"`
	Demo      bool      `json:"demo"`
	Library   Status    `json:"library"`
	Recent    Status    `json:"recent"`
	Games     []Game    `json:"games"`
	UpdatedAt time.Time `json:"updated_at"`
}

type snapshot struct {
	Library Status `json:"library"`
	Recent  Status `json:"recent"`
	Games   []Game `json:"games"`
}

type linkState struct {
	Connection
	savedDraft *ShowcaseDraft
}

// Store uses the shared account database and a host-only Steam Web API key.
type Store struct {
	pool     *pgxpool.Pool
	provider provider
}

const schema = `
CREATE TABLE IF NOT EXISTS poketto_steam_links (
	owner_id text PRIMARY KEY REFERENCES poketto_users(id) ON DELETE CASCADE,
	link_id text NOT NULL UNIQUE,
	steam_id text UNIQUE,
	demo boolean NOT NULL CHECK (demo = (steam_id IS NULL)),
	snapshot jsonb,
	updated_at timestamptz,
	draft jsonb,
	refresh_after timestamptz NOT NULL DEFAULT 'epoch',
	achievements_after timestamptz NOT NULL DEFAULT 'epoch'
);
CREATE TABLE IF NOT EXISTS poketto_steam_attempts (
	owner_id text PRIMARY KEY REFERENCES poketto_users(id) ON DELETE CASCADE,
	state_digest bytea NOT NULL,
	origin text NOT NULL,
	expires_at timestamptz NOT NULL
);
CREATE TABLE IF NOT EXISTS poketto_steam_nonces (
	digest bytea PRIMARY KEY,
	expires_at timestamptz NOT NULL
);
`

// New initializes Steam storage after the user table has been created.
func New(ctx context.Context, pool *pgxpool.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("Steam store requires a database pool")
	}
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('poketto.steam.schema', 0))`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, schema)
		return err
	}); err != nil {
		return nil, failedOperation("initialize Steam", err)
	}
	transport := &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		TLSHandshakeTimeout: 5 * time.Second,
		ForceAttemptHTTP2:   true,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     time.Minute,
	}
	return &Store{
		pool: pool,
		provider: provider{
			client: &http.Client{
				Transport: transport,
				Timeout:   10 * time.Second,
				CheckRedirect: func(*http.Request, []*http.Request) error {
					return http.ErrUseLastResponse
				},
			},
			key:   strings.TrimSpace(os.Getenv("POKETTO_STEAM_API_KEY")),
			slots: make(chan struct{}, 4),
		},
	}, nil
}

// Configured reports whether the host has enabled live Steam.
func (s *Store) Configured() bool {
	return s.provider.key != ""
}

type rowSource interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func readLink(ctx context.Context, db rowSource, ownerID string, lock bool) (linkState, error) {
	query := `
		SELECT link_id, COALESCE(steam_id, ''), demo, snapshot, updated_at, draft
		FROM poketto_steam_links WHERE owner_id = $1
	`
	if lock {
		query += " FOR UPDATE"
	}
	var state linkState
	var seenAt *time.Time
	var snapshotJSON, draftJSON []byte
	err := db.QueryRow(ctx, query, ownerID).
		Scan(&state.ID, &state.SteamID, &state.Demo, &snapshotJSON, &seenAt, &draftJSON)
	if errors.Is(err, pgx.ErrNoRows) {
		return linkState{}, ErrNotConnected
	}
	if err != nil {
		return linkState{}, failedOperation("read Steam connection", err)
	}
	if seenAt != nil {
		state.UpdatedAt = *seenAt
	}
	values := snapshot{Library: StatusUnknown, Recent: StatusUnknown, Games: []Game{}}
	if len(snapshotJSON) > 0 {
		if err := json.Unmarshal(snapshotJSON, &values); err != nil {
			return linkState{}, failedOperation("decode Steam snapshot", err)
		}
	}
	state.Library, state.Recent, state.Games = values.Library, values.Recent, values.Games
	if len(draftJSON) > 0 {
		if err := json.Unmarshal(draftJSON, &state.savedDraft); err != nil {
			return linkState{}, failedOperation("decode Steam showcase draft", err)
		}
	}
	return state, nil
}

// Connection returns the current private snapshot for ownerID.
func (s *Store) Connection(ctx context.Context, ownerID string) (Connection, error) {
	link, err := readLink(ctx, s.pool, ownerID, false)
	return link.Connection, err
}

func (s *Store) withOwner(ctx context.Context, ownerID string, action func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var id string
		err := tx.QueryRow(ctx, `SELECT id FROM poketto_users WHERE id = $1 FOR NO KEY UPDATE`, ownerID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotConnected
		}
		if err != nil {
			return failedOperation("lock Steam connection", err)
		}
		return action(tx)
	})
}

// Revoke deletes the private snapshot, draft and any pending link attempt.
func (s *Store) Revoke(ctx context.Context, ownerID string) error {
	return s.revoke(ctx, ownerID, "")
}

// RevokeExpected removes only the connection shown to the owner in the form.
func (s *Store) RevokeExpected(ctx context.Context, ownerID, linkID string) error {
	if linkID == "" {
		return ErrInvalid
	}
	return s.revoke(ctx, ownerID, linkID)
}

func (s *Store) revoke(ctx context.Context, ownerID, linkID string) error {
	return s.withOwner(ctx, ownerID, func(tx pgx.Tx) error {
		if linkID != "" {
			state, err := readLink(ctx, tx, ownerID, true)
			if errors.Is(err, ErrNotConnected) || err == nil && linkID != state.ID {
				return ErrChanged
			}
			if err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM poketto_steam_attempts WHERE owner_id = $1`, ownerID); err != nil {
			return failedOperation("clear Steam link attempt", err)
		}
		_, err := tx.Exec(ctx, `DELETE FROM poketto_steam_links WHERE owner_id = $1`, ownerID)
		if err != nil {
			return failedOperation("revoke Steam connection", err)
		}
		return nil
	})
}

// ConnectDemo explicitly installs fictional local data without contacting Steam.
func (s *Store) ConnectDemo(ctx context.Context, ownerID string) (Connection, error) {
	var connected Connection
	err := s.withOwner(ctx, ownerID, func(tx pgx.Tx) error {
		existing, err := readLink(ctx, tx, ownerID, true)
		if err == nil {
			if existing.Demo {
				connected = existing.Connection
				return nil
			}
			return ErrAlreadyLinked
		}
		if !errors.Is(err, ErrNotConnected) {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM poketto_steam_attempts WHERE owner_id = $1`, ownerID); err != nil {
			return err
		}
		data := demoSnapshot()
		id := randomHex()
		err = tx.QueryRow(ctx, `
			INSERT INTO poketto_steam_links (owner_id, link_id, demo, snapshot, updated_at)
			VALUES ($1, $2, true, $3, statement_timestamp()) RETURNING updated_at
		`, ownerID, id, data).Scan(&connected.UpdatedAt)
		if err != nil {
			return failedOperation("connect Steam demo", err)
		}
		connected.ID, connected.Demo = id, true
		connected.Library, connected.Recent, connected.Games = data.Library, data.Recent, data.Games
		return nil
	})
	if err != nil {
		return Connection{}, err
	}
	return connected, nil
}

// Refresh replaces the cached coverage after a Steam read succeeds.
func (s *Store) Refresh(ctx context.Context, ownerID string) (Connection, error) {
	link, err := s.Connection(ctx, ownerID)
	if err != nil {
		return Connection{}, err
	}
	var data snapshot
	if link.Demo {
		data = demoSnapshot()
	} else {
		if !s.Configured() {
			return Connection{}, ErrUnconfigured
		}
		if err := s.reserveProviderRead(ctx, ownerID, link.ID, true); err != nil {
			return Connection{}, err
		}
		data, err = s.provider.snapshot(ctx, link.SteamID)
		if err != nil {
			return Connection{}, err
		}
	}
	err = s.pool.QueryRow(ctx, `
		UPDATE poketto_steam_links SET snapshot = $3, updated_at = statement_timestamp()
		WHERE owner_id = $1 AND link_id = $2 RETURNING updated_at
	`, ownerID, link.ID, data).Scan(&link.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Connection{}, ErrChanged
	}
	if err != nil {
		return Connection{}, failedOperation("save Steam snapshot", err)
	}
	link.Library, link.Recent, link.Games = data.Library, data.Recent, data.Games
	return link, nil
}

// Achievements fetches one game's private achievement coverage on demand.
func (s *Store) Achievements(ctx context.Context, ownerID, expectedLink string, appID uint32) (Achievements, error) {
	link, err := s.Connection(ctx, ownerID)
	if err != nil {
		return Achievements{}, err
	}
	if expectedLink == "" || link.ID != expectedLink {
		return Achievements{}, ErrChanged
	}
	if _, exists := gameByID(link.Games, appID); !exists {
		return Achievements{}, ErrInvalid
	}
	if link.Demo {
		return demoAchievements(appID), nil
	}
	if !s.Configured() {
		return Achievements{}, ErrUnconfigured
	}
	if err := s.reserveProviderRead(ctx, ownerID, link.ID, false); err != nil {
		return Achievements{}, err
	}
	answer, err := s.provider.achievements(ctx, link.SteamID, appID)
	if err != nil {
		return Achievements{}, err
	}
	var current bool
	err = s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM poketto_steam_links WHERE owner_id=$1 AND link_id=$2)`, ownerID, link.ID).Scan(&current)
	if err != nil {
		return Achievements{}, failedOperation("check Steam connection", err)
	}
	if !current {
		return Achievements{}, ErrChanged
	}
	return answer, nil
}

func (s *Store) reserveProviderRead(ctx context.Context, ownerID, id string, refresh bool) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE poketto_steam_links SET
			refresh_after = CASE WHEN $3 THEN statement_timestamp() + interval '30 seconds' ELSE refresh_after END,
			achievements_after = CASE WHEN $3 THEN achievements_after ELSE statement_timestamp() + interval '5 seconds' END
		WHERE owner_id = $1 AND link_id = $2
			AND (CASE WHEN $3 THEN refresh_after ELSE achievements_after END) <= statement_timestamp()
	`, ownerID, id, refresh)
	if err != nil {
		return failedOperation("reserve Steam read", err)
	}
	if tag.RowsAffected() == 1 {
		return nil
	}
	link, err := s.Connection(ctx, ownerID)
	if errors.Is(err, ErrNotConnected) || err == nil && link.ID != id {
		return ErrChanged
	}
	if err != nil {
		return err
	}
	return ErrRateLimited
}

func randomHex() string {
	var value [32]byte
	rand.Read(value[:])
	return hex.EncodeToString(value[:])
}

func rankGames(games []Game) {
	sort.Slice(games, func(i, j int) bool {
		a, b := games[i], games[j]
		am, bm := sortMinutes(a.PlaytimeMinutes), sortMinutes(b.PlaytimeMinutes)
		if am != bm {
			return am > bm
		}
		am, bm = sortMinutes(a.RecentMinutes), sortMinutes(b.RecentMinutes)
		if am != bm {
			return am > bm
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.AppID < b.AppID
	})
}

func sortMinutes(minutes *int) int {
	if minutes == nil {
		return -1
	}
	return *minutes
}

func gameByID(games []Game, id uint32) (Game, bool) {
	for _, game := range games {
		if game.AppID == id {
			return game, true
		}
	}
	return Game{}, false
}

func uniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
