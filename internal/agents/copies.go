package agents

import (
	"context"
	"errors"
	"time"

	"github.com/core607/poketto-go/internal/sandbox"
	"github.com/jackc/pgx/v5"
)

// A retired key must leave enough information to remove the native volume.
// The ledger stores no credentials or file bodies. Owner and key deletion deliberately
// do not cascade through this cleanup ledger.
const copySchema = `
CREATE TABLE IF NOT EXISTS poketto_agent_copies (
 id text PRIMARY KEY, volume text NOT NULL UNIQUE, owner text NOT NULL, agent text NOT NULL,
 revision bigint NOT NULL, steam_link text NOT NULL DEFAULT '',
 phase text NOT NULL CHECK (phase IN ('creating','ready','removing')),
 ticket text NOT NULL, busy_until timestamptz NOT NULL, expires timestamptz NOT NULL,
 baseline jsonb NOT NULL DEFAULT '{}'
);
CREATE INDEX IF NOT EXISTS poketto_copies_owner ON poketto_agent_copies(owner);
CREATE INDEX IF NOT EXISTS poketto_copies_expiry ON poketto_agent_copies(expires);
`

var ErrCopy = errors.New("working copy expired, busy or unavailable for this key")
var ErrCopyLimit = errors.New("working copy limit reached; discard an idle copy")

// Baselines never come from a guest. They describe the exact revision and
// content made available at preparation or after a confirmed private save.
type Baseline struct{ ID, Revision, SHA256, Title string }

type Copy struct {
	ID, Volume, SteamID string
	Baseline            map[string]Baseline
	Expires             time.Time
	ticket              string
}

// BeginCopy journals a new volume before creation or exclusively claims an
// existing copy. The busy deadline outlasts the bounded command and cleanup.
func (s *Store) BeginCopy(ctx context.Context, k Key, id string, steam bool) (Copy, error) {
	if !k.Execute || !k.Retain || k.ID == "" || (steam && k.SteamID == "") {
		return Copy{}, ErrDenied
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Copy{}, err
	}
	defer tx.Rollback(ctx)
	if id == "new" {
		// All keys of one account share the same storage budget.
		if _, err = tx.Exec(ctx, "SELECT id FROM poketto_users WHERE id=$1 FOR UPDATE", k.Owner); err != nil {
			return Copy{}, err
		}
	}
	current, err := scan(tx.QueryRow(ctx, projection+"owner=$1 AND id=$2 FOR SHARE", k.Owner, k.ID))
	if err != nil || current.Revision != k.Revision || current.Permissions != k.Permissions {
		return Copy{}, ErrDenied
	}
	c := Copy{ID: id, ticket: randomID(16), Baseline: map[string]Baseline{}}
	if id == "new" {
		var count int
		if err = tx.QueryRow(ctx, "SELECT count(*) FROM poketto_agent_copies WHERE owner=$1", k.Owner).Scan(&count); err != nil {
			return Copy{}, err
		}
		if count >= 4 {
			return Copy{}, ErrCopyLimit
		}
		c.ID = randomID(16)
		c.Volume = sandbox.NewVolumeID()
		if steam {
			var linked bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM poketto_steam_links WHERE owner_id=$1 AND link_id=$2)", k.Owner, k.SteamID).Scan(&linked); err != nil || !linked {
				return Copy{}, ErrDenied
			}
			c.SteamID = k.SteamID
		}
		err = tx.QueryRow(ctx, `INSERT INTO poketto_agent_copies
          (id,volume,owner,agent,revision,steam_link,phase,ticket,busy_until,expires)
          VALUES ($1,$2,$3,$4,$5,$6,'creating',$7,now()+interval '3 minutes',now()+interval '30 minutes')
          RETURNING expires`, c.ID, c.Volume, k.Owner, k.ID, k.Revision, c.SteamID, c.ticket).Scan(&c.Expires)
	} else {
		err = tx.QueryRow(ctx, `UPDATE poketto_agent_copies
          SET ticket=$1,busy_until=now()+interval '3 minutes'
          WHERE id=$2 AND owner=$3 AND agent=$4 AND revision=$5 AND phase='ready'
           AND expires>now() AND ticket='' AND busy_until<=now() AND (steam_link='' OR (steam_link=$6 AND EXISTS (
             SELECT 1 FROM poketto_steam_links WHERE owner_id=$3 AND link_id=$6)))
          RETURNING volume,steam_link,baseline,expires`, c.ticket, id, k.Owner, k.ID, k.Revision, k.SteamID).
			Scan(&c.Volume, &c.SteamID, &c.Baseline, &c.Expires)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return Copy{}, ErrCopy
	}
	if err != nil {
		return Copy{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Copy{}, err
	}
	return c, nil
}

// FinishCopy fences late completions. Once marked removing, a volume can only
// be collected, even if a previously revoked permission is granted again.
func (s *Store) FinishCopy(ctx context.Context, c *Copy, discard bool) error {
	phase := "ready"
	if discard {
		phase = "removing"
	}
	err := s.db.QueryRow(ctx, `UPDATE poketto_agent_copies
        SET ticket='',phase=$1,busy_until='epoch',expires=now()+interval '30 minutes',baseline=$2
        WHERE id=$3 AND ticket=$4 AND ticket<>'' AND phase<>'removing' AND busy_until>now()
        RETURNING expires`, phase, c.Baseline, c.ID, c.ticket).Scan(&c.Expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrCopy
	}
	return err
}

// CollectCopies claims a bounded batch before doing any disk work. A failed
// removal stays inaccessible and retryable even if this process exits.
// A leftover busy ticket may mean a Git commit succeeded without recording
// the new baseline. Retire such copies instead of replaying an old selection.
func (s *Store) CollectCopies(ctx context.Context, remove func(context.Context, string) error) error {
	rows, err := s.db.Query(ctx, `WITH expired AS (
      SELECT c.id FROM poketto_agent_copies c
      WHERE busy_until<=now() AND (phase<>'ready' OR ticket<>'' OR expires<=now() OR NOT EXISTS (
        SELECT 1 FROM poketto_agent_keys k WHERE k.id=c.agent AND k.owner=c.owner
        AND k.revision=c.revision AND k.expires_at>now() AND k.execute AND k.retain
      ) OR (steam_link<>'' AND NOT EXISTS (
        SELECT 1 FROM poketto_steam_links l WHERE l.owner_id=c.owner AND l.link_id=c.steam_link
      ))) ORDER BY busy_until,c.id LIMIT 8 FOR UPDATE SKIP LOCKED
    ) UPDATE poketto_agent_copies SET phase='removing',ticket='',busy_until=now()+interval '2 minutes'
      FROM expired WHERE poketto_agent_copies.id=expired.id RETURNING volume`)
	if err != nil {
		return err
	}
	volumes, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	var failure error
	for _, v := range volumes {
		if err := remove(ctx, v); err != nil {
			failure = errors.Join(failure, err)
			continue
		}
		if _, err := s.db.Exec(ctx, "DELETE FROM poketto_agent_copies WHERE volume=$1 AND phase='removing'", v); err != nil {
			return errors.Join(failure, err)
		}
	}
	return failure
}
