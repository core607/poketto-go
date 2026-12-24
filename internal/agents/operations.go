package agents

import (
	"context"
	"errors"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
)

// The globally unique backing key belongs to exactly one owner. Access token
// rotation and workspace expiry must leave every claim on that key intact.
const operationSchema = `
CREATE TABLE IF NOT EXISTS poketto_agent_operations (
 agent text NOT NULL REFERENCES poketto_agent_keys(id) ON DELETE CASCADE,
 operation text NOT NULL, revision bigint NOT NULL, fingerprint bytea NOT NULL,
 receipt jsonb, PRIMARY KEY(agent,operation)
);`

const OperationLimit = 4096

var (
	operationID          = regexp.MustCompile("^[0-9a-f]{32}$")
	ErrOperationID       = errors.New("operation_id requires 32 lowercase hexadecimal digits")
	ErrOperationConflict = errors.New("operation_id already used with different arguments or permissions")
	ErrOperationLimit    = errors.New("4096 operation IDs used on this connection. Existing receipts are still available. Ask the owner for a new connection for new work")
	ErrUnconfirmed       = errors.New("operation unconfirmed or in progress. Do not repeat with a new ID. Inspect the workspace and private history")
)

type SavedRevision struct {
	ID       string `json:"id"`
	Revision string `json:"revision"`
}

type Receipt struct {
	State   string          `json:"state"`
	Refusal string          `json:"refusal,omitempty"`
	Saved   []SavedRevision `json:"saved,omitempty"`
}

// ClaimOperation returns a nil receipt and nil error only to the first delivery,
// after the claim commits. An interrupted attempt never becomes eligible again.
func (s *Store) ClaimOperation(ctx context.Context, k Key, id string, hash [32]byte) (*Receipt, error) {
	if !operationID.MatchString(id) {
		return nil, ErrOperationID
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	// Serialize the capacity check and insertion under this connection. Read
	// prior claims in a fresh statement after any competing writer commits.
	current, err := scan(tx.QueryRow(ctx, projection+"owner=$1 AND id=$3 AND (NOT oauth OR "+liveAccess+") FOR UPDATE", k.Owner, k.accessHash[:], k.ID))
	if err != nil || !current.Workspace || current.Revision != k.Revision || current.Permissions != k.Permissions {
		return nil, ErrDenied
	}
	var same bool
	var receipt *Receipt
	err = tx.QueryRow(ctx, `SELECT revision=$3 AND fingerprint=$4,receipt FROM poketto_agent_operations
 WHERE agent=$1 AND operation=$2`, k.ID, id, k.Revision, hash[:]).Scan(&same, &receipt)
	if err == nil {
		if !same {
			return nil, ErrOperationConflict
		}
		if receipt == nil {
			return nil, ErrUnconfirmed
		}
		return receipt, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	tag, err := tx.Exec(ctx, `INSERT INTO poketto_agent_operations(agent,operation,revision,fingerprint)
 SELECT $1,$2,$3,$4 WHERE (SELECT count(*) FROM poketto_agent_operations WHERE agent=$1)<$5`, k.ID, id, k.Revision, hash[:], OperationLimit)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() != 1 {
		return nil, ErrOperationLimit
	}
	return nil, tx.Commit(ctx)
}

func (s *Store) CompleteOperation(ctx context.Context, k Key, id string, hash [32]byte, r Receipt) error {
	tag, err := s.db.Exec(ctx, `UPDATE poketto_agent_operations o SET receipt=$6
 FROM poketto_agent_keys k WHERE k.owner=$1 AND k.id=$2 AND k.revision=$3 AND k.expires_at>statement_timestamp()
 AND o.agent=k.id AND o.revision=k.revision AND o.operation=$4 AND o.fingerprint=$5 AND o.receipt IS NULL AND k.execute AND k.retain`,
		k.Owner, k.ID, k.Revision, id, hash[:], r)
	if err != nil || tag.RowsAffected() != 1 {
		return ErrUnconfirmed
	}
	return nil
}

// Only the backing key's fixed expiry ends protection. Access tokens expire
// sooner and can rotate without changing the connection or its receipts.
func (s *Store) collectOperations(ctx context.Context) error {
	_, err := s.db.Exec(ctx, `WITH expired AS (
 SELECT o.agent,o.operation FROM poketto_agent_keys k
 JOIN poketto_agent_operations o ON k.id=o.agent
 WHERE k.expires_at<=statement_timestamp() LIMIT 512 FOR UPDATE OF o SKIP LOCKED
 ) DELETE FROM poketto_agent_operations o USING expired e
 WHERE (o.agent,o.operation)=(e.agent,e.operation)`)
	return err
}
