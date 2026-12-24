package steam

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
)

// SyncLibraries runs one bounded, paced worker when real Steam access is enabled.
func (s *Store) SyncLibraries(ctx context.Context) {
	if !s.Configured() {
		return
	}
	tick := time.NewTicker(5 * time.Minute)
	defer tick.Stop()
	for ctx.Err() == nil {
		batch, cancel := context.WithTimeout(ctx, 4*time.Minute)
		s.syncBatch(batch)
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Store) syncBatch(ctx context.Context) {
	// Claim only when ready to send. Give foreground reads priority during
	// a provider outage and spread overdue links after a restart.
	for range 32 {
		_, err := s.refresh(ctx, "", true)
		if errors.Is(err, pgx.ErrNoRows) || ctx.Err() != nil {
			return
		}
		if err != nil && !errors.Is(err, ErrChanged) {
			log.Print("Steam background refresh failed. The previous snapshot remains available.")
			if !errors.Is(err, ErrProvider) {
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}

// Refresh lets the owner request an update between scheduled reads.
func (s *Store) Refresh(ctx context.Context, ownerID string) (Connection, error) {
	return s.refresh(ctx, ownerID, false)
}

func (s *Store) refresh(ctx context.Context, ownerID string, scheduled bool) (Connection, error) {
	var link Connection
	var ticket, next time.Time
	// One statement reserves the same 30-second window for manual and
	// scheduled reads. Reserve a retry before releasing the row lock so a
	// failed request or a stopped process backs off for 5 to 80 minutes.
	err := s.pool.QueryRow(ctx, `
		WITH candidate AS (
			SELECT link_id FROM poketto_steam_links
			WHERE (demo OR ($3 AND refresh_after <= statement_timestamp()))
				AND (CASE WHEN $2 THEN NOT demo AND
					COALESCE(sync_after, updated_at + interval '30 minutes', 'epoch') <= statement_timestamp()
					ELSE owner_id = $1 END)
			ORDER BY COALESCE(sync_after, updated_at + interval '30 minutes', 'epoch'), link_id
			LIMIT 1 FOR UPDATE SKIP LOCKED
		)
		UPDATE poketto_steam_links l SET
			refresh_after = statement_timestamp() + interval '30 seconds',
			sync_after = statement_timestamp() + interval '5 minutes' * (1 << sync_failures),
			sync_failures = LEAST(4, sync_failures + 1)
		FROM candidate WHERE l.link_id = candidate.link_id
		RETURNING owner_id, l.link_id, COALESCE(steam_id, ''), demo, refresh_after,
			statement_timestamp() + interval '30 minutes'
	`, ownerID, scheduled, s.Configured()).Scan(&ownerID, &link.ID, &link.SteamID, &link.Demo, &ticket, &next)
	if errors.Is(err, pgx.ErrNoRows) {
		if scheduled {
			return Connection{}, err
		}
		if _, err := s.Connection(ctx, ownerID); err != nil {
			return Connection{}, err
		}
		if !s.Configured() {
			return Connection{}, ErrUnconfigured
		}
		return Connection{}, ErrRateLimited
	}
	if err != nil {
		return Connection{}, failedOperation("reserve Steam refresh", err)
	}
	var data snapshot
	if link.Demo {
		data = demoSnapshot()
	} else {
		data, err = s.readSnapshot(ctx, link, ticket)
		if err != nil {
			return Connection{}, err
		}
	}
	// The reservation timestamp changes on every new live read. A late
	// response must still match both the link and its latest reservation.
	err = s.pool.QueryRow(ctx, `
		UPDATE poketto_steam_links SET snapshot = $3, updated_at = statement_timestamp(),
			sync_after = $4, sync_failures = 0
		WHERE owner_id = $1 AND link_id = $2 AND refresh_after = $5 RETURNING updated_at
	`, ownerID, link.ID, data, next, ticket).Scan(&link.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Connection{}, ErrChanged
	}
	if err != nil {
		return Connection{}, failedOperation("save Steam snapshot", err)
	}
	link.Library, link.Recent, link.Games = data.Library, data.Recent, data.Games
	return link, nil
}

func (s *Store) readSnapshot(ctx context.Context, link Connection, ticket time.Time) (snapshot, error) {
	libraryStatus, library, err := s.provider.games(ctx, link.SteamID, true)
	if err != nil {
		return snapshot{}, err
	}
	// Unlinking while the first request was in flight cancels the second.
	var current bool
	if err := s.pool.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM poketto_steam_links WHERE link_id=$1 AND refresh_after=$2)
	`, link.ID, ticket).Scan(&current); err != nil {
		return snapshot{}, failedOperation("check Steam reservation", err)
	}
	if !current {
		return snapshot{}, ErrChanged
	}
	recentStatus, recent, err := s.provider.games(ctx, link.SteamID, false)
	if err != nil {
		return snapshot{}, err
	}
	return mergeGames(libraryStatus, library, recentStatus, recent), nil
}
