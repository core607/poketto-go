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
ALTER TABLE poketto_agent_copies ADD COLUMN IF NOT EXISTS workspace boolean NOT NULL DEFAULT false;
-- Legacy rows and older writers requested exactly these limits. New writers
-- reserve 0/0 explicitly until Sandcrab confirms the actual grant.
ALTER TABLE poketto_agent_copies ADD COLUMN IF NOT EXISTS byte_limit bigint NOT NULL DEFAULT 67108864;
ALTER TABLE poketto_agent_copies ADD COLUMN IF NOT EXISTS inode_limit bigint NOT NULL DEFAULT 4096
 CHECK ((byte_limit=0 AND inode_limit=0 AND phase<>'ready') OR (byte_limit>0 AND inode_limit>0));
CREATE UNIQUE INDEX IF NOT EXISTS poketto_workspace_agent ON poketto_agent_copies(agent)
 WHERE workspace AND phase<>'removing';
`

var ErrCopy = errors.New("working copy expired, busy or unavailable for this key")

const workspaceLimit = 8

var ErrCopyLimit = errors.New("account workspace limit reached. No files were removed. Retry after a workspace has been idle for 30 minutes")

// Baselines never come from a guest. They describe the exact revision and
// content made available at preparation or after a confirmed private save.
type Baseline struct{ ID, Revision, SHA256, Title string }

type Copy struct {
	ID, Volume, SteamID string
	Grant               sandbox.Grant
	Baseline            map[string]Baseline
	Expires             time.Time
	ticket              string
}

func createCopy(ctx context.Context, tx pgx.Tx, k Key, c *Copy) error {
	c.ID = randomID(16)
	c.Volume = sandbox.NewVolumeID()
	return tx.QueryRow(ctx, `INSERT INTO poketto_agent_copies
          (id,volume,owner,agent,revision,steam_link,phase,ticket,busy_until,expires,workspace,byte_limit,inode_limit)
          VALUES ($1,$2,$3,$4,$5,$6,'creating',$7,statement_timestamp()+interval '3 minutes',
                  statement_timestamp()+interval '30 minutes',true,0,0)
          RETURNING expires`, c.ID, c.Volume, k.Owner, k.ID, k.Revision, c.SteamID, c.ticket).Scan(&c.Expires)
}

// BeginWorkspace waits for the key's previous command without holding a
// transaction or a pool connection. A fresh volume must be created by the
// caller. Abandon before placement or retire with FinishCopy after placement.
func (s *Store) BeginWorkspace(ctx context.Context, k Key) (Copy, bool, error) {
	if !k.Workspace || k.ID == "" {
		return Copy{}, false, ErrDenied
	}
	for {
		c, fresh, err := s.tryWorkspace(ctx, k)
		if err != ErrCopy {
			return c, fresh, err
		}
		select {
		case <-ctx.Done():
			return Copy{}, false, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// The collector and the account budget agree on which grants are live.
const copyAuthorized = `EXISTS (
        SELECT 1 FROM poketto_agent_keys k WHERE k.id=c.agent AND k.owner=c.owner
        AND k.revision=c.revision AND k.expires_at>statement_timestamp() AND k.execute AND k.retain
      ) AND (c.steam_link='' OR EXISTS (
        SELECT 1 FROM poketto_steam_links l WHERE l.owner_id=c.owner AND l.link_id=c.steam_link
      ))`

func (s *Store) tryWorkspace(ctx context.Context, k Key) (Copy, bool, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Copy{}, false, err
	}
	defer tx.Rollback(ctx)
	// Serialize admissions under the same account budget and Steam link lock.
	if _, err = tx.Exec(ctx, "SELECT id FROM poketto_users WHERE id=$1 FOR NO KEY UPDATE", k.Owner); err != nil {
		return Copy{}, false, err
	}
	current, err := scan(tx.QueryRow(ctx, projection+"owner=$1 AND id=$2 FOR SHARE", k.Owner, k.ID))
	if err != nil {
		return Copy{}, false, err
	}
	if current.Revision != k.Revision || current.Permissions != k.Permissions {
		return Copy{}, false, ErrDenied
	}
	c := Copy{ticket: randomID(16), Baseline: map[string]Baseline{}}
	if k.SteamID != "" {
		err = tx.QueryRow(ctx, `SELECT link_id FROM poketto_steam_links WHERE owner_id=$1 AND link_id=$2`,
			k.Owner, k.SteamID).Scan(&c.SteamID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return Copy{}, false, err
		}
	}
	var busy, reusable bool
	err = tx.QueryRow(ctx, `SELECT id, busy_until>statement_timestamp(),
        phase='ready' AND ticket='' AND expires>statement_timestamp() AND revision=$3 AND steam_link=$4
        FROM poketto_agent_copies WHERE owner=$1 AND agent=$2 AND workspace AND phase<>'removing'
        FOR UPDATE`, k.Owner, k.ID, k.Revision, c.SteamID).Scan(&c.ID, &busy, &reusable)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Copy{}, false, err
	}
	if busy {
		return Copy{}, false, ErrCopy
	}
	if reusable {
		err = tx.QueryRow(ctx, `UPDATE poketto_agent_copies
            SET ticket=$1,busy_until=statement_timestamp()+interval '3 minutes'
            WHERE id=$2 RETURNING volume,baseline,expires,byte_limit,inode_limit`, c.ticket, c.ID).
			Scan(&c.Volume, &c.Baseline, &c.Expires, &c.Grant.ByteLimit, &c.Grant.InodeLimit)
	} else {
		if c.ID != "" {
			if _, err = tx.Exec(ctx, `UPDATE poketto_agent_copies SET phase='removing',ticket='' WHERE id=$1`, c.ID); err != nil {
				return Copy{}, false, err
			}
		}
		var count int
		err = tx.QueryRow(ctx, `SELECT count(*) FROM poketto_agent_copies c
            WHERE owner=$1 AND workspace AND phase<>'removing'
              AND (busy_until>statement_timestamp() OR (phase='ready' AND ticket='' AND expires>statement_timestamp()))
              AND `+copyAuthorized, k.Owner).Scan(&count)
		if err != nil {
			return Copy{}, false, err
		}
		if count >= workspaceLimit {
			return Copy{}, false, ErrCopyLimit
		}
		err = createCopy(ctx, tx, k, &c)
	}
	if err != nil {
		return Copy{}, false, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Copy{}, false, err
	}
	return c, !reusable, nil
}

// RecordGrant seals a fresh volume's limits before its first use. Even a
// revoked key needs a cleanup record. Execution checks authority separately.
func (s *Store) RecordGrant(ctx context.Context, c *Copy, grant sandbox.Grant) error {
	if grant.ByteLimit <= 0 || grant.InodeLimit <= 0 {
		return ErrCopy
	}
	tag, err := s.db.Exec(ctx, `UPDATE poketto_agent_copies SET byte_limit=$4,inode_limit=$5
        WHERE id=$1 AND volume=$2 AND ticket=$3 AND ticket<>'' AND workspace
          AND phase='creating' AND busy_until>statement_timestamp() AND byte_limit=0 AND inode_limit=0`,
		c.ID, c.Volume, c.ticket, grant.ByteLimit, grant.InodeLimit)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrCopy
	}
	c.Grant = grant
	return nil
}

// AbandonUnplaced releases the caller's fresh reservation only when placement
// failed before allocation or the SDK confirmed an existing volume ID.
// Never use it to resolve uncertain writes.
func (s *Store) AbandonUnplaced(ctx context.Context, c Copy) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM poketto_agent_copies
        WHERE id=$1 AND volume=$2 AND ticket=$3 AND ticket<>'' AND workspace
          AND phase='creating' AND busy_until>statement_timestamp() AND byte_limit=0 AND inode_limit=0`, c.ID, c.Volume, c.ticket)
	if err == nil && tag.RowsAffected() != 1 {
		return ErrCopy
	}
	return err
}

// FinishCopy fences late completions. Once marked removing, a volume can only
// be collected, even if a previously revoked permission is granted again.
func (s *Store) FinishCopy(ctx context.Context, c *Copy, discard bool) error {
	return s.checkpoint(ctx, c, discard, !discard)
}

// ReleaseIdle returns a borrowed workspace after a definite refusal. Repeated
// rejections must not prolong access to files past the prior idle deadline.
func (s *Store) ReleaseIdle(ctx context.Context, c *Copy) error {
	return s.checkpoint(ctx, c, false, false)
}

func (s *Store) checkpoint(ctx context.Context, c *Copy, discard, renew bool) error {
	// Check authority inside the checkpoint using its independent cleanup
	// context. A cancelled command or a failed permission query cannot prove
	// the owner revoked a grant.
	err := s.db.QueryRow(ctx, `UPDATE poketto_agent_copies c SET ticket='',
        phase=CASE WHEN $1 OR NOT (`+copyAuthorized+`) THEN 'removing' ELSE 'ready' END,
        busy_until='epoch',expires=CASE WHEN $5 THEN now()+interval '30 minutes' ELSE expires END,baseline=$2
        WHERE id=$3 AND ticket=$4 AND ticket<>'' AND phase<>'removing' AND busy_until>now()
          AND ($1 OR (byte_limit>0 AND inode_limit>0))
        RETURNING expires`, discard, c.Baseline, c.ID, c.ticket, renew).Scan(&c.Expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrCopy
	}
	return err
}

// CollectCopies claims a bounded batch before doing any disk work. A failed
// removal stays inaccessible and retryable even if this process exits.
// A leftover busy ticket may mean a Git commit succeeded without recording
// the new baseline. Retire such copies instead of replaying an old selection.
func (s *Store) CollectCopies(ctx context.Context, remove func(context.Context, string, string, sandbox.Grant) error) error {
	rows, err := s.db.Query(ctx, `WITH expired AS (
      SELECT c.id FROM poketto_agent_copies c
      WHERE busy_until<=now() AND (phase<>'ready' OR ticket<>'' OR expires<=now() OR NOT (`+copyAuthorized+`))
      ORDER BY busy_until,c.id LIMIT 8 FOR UPDATE SKIP LOCKED
    ) UPDATE poketto_agent_copies SET phase='removing',ticket='',busy_until=now()+interval '2 minutes'
      FROM expired WHERE poketto_agent_copies.id=expired.id RETURNING owner,volume,byte_limit,inode_limit`)
	if err != nil {
		return err
	}
	volumes, err := pgx.CollectRows(rows, pgx.RowToStructByPos[struct {
		Owner, Volume         string
		ByteLimit, InodeLimit int64
	}])
	if err != nil {
		return err
	}
	var failure error
	for _, v := range volumes {
		if err := remove(ctx, v.Owner, v.Volume, sandbox.Grant{ByteLimit: v.ByteLimit, InodeLimit: v.InodeLimit}); err != nil {
			failure = errors.Join(failure, err)
			continue
		}
		if _, err := s.db.Exec(ctx, "DELETE FROM poketto_agent_copies WHERE volume=$1 AND phase='removing'", v.Volume); err != nil {
			return errors.Join(failure, err)
		}
	}
	return errors.Join(failure, s.collectOperations(ctx))
}
