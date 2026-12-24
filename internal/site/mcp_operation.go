package site

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"time"

	"github.com/core607/poketto-go/internal/agents"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Omission preserves the original command interface. An explicitly empty
// ID must never silently opt a caller out of duplicate protection.
type operationID string

// Refusals carry only a bounded public classification. An unconfirmed command
// must never acquire this type, even if transport cleanup succeeds.
type refusal string

func (r refusal) Error() string {
	return string(r) + "; command not executed"
}

func (id *operationID) UnmarshalText(raw []byte) error {
	if len(raw) == 0 {
		return agents.ErrOperationID
	}
	*id = operationID(raw)
	return nil
}

type commandRunner func(context.Context, agents.Key, execInput) (*mcp.CallToolResult, responseMap, error)

// Keep the durable claim outside workspace leases, sandbox admission and Git.
// A delivery can disappear after any of these independent effects.
func (s *site) execOnce(ctx context.Context, k agents.Key, in execInput, run commandRunner) (*mcp.CallToolResult, responseMap, error) {
	id := string(in.OperationID)
	raw, err := json.Marshal([4]string{k.ID, id, in.Command, in.Artifact})
	if err != nil {
		return nil, nil, agents.ErrInvalid
	}
	hash := sha256.Sum256(raw)
	receipt, err := s.keys.ClaimOperation(ctx, k, id, hash)
	switch err {
	case nil:
	case agents.ErrDenied, agents.ErrOperationID, agents.ErrOperationConflict, agents.ErrOperationLimit, agents.ErrUnconfirmed:
		return nil, nil, err
	default:
		return nil, nil, errors.New("operation status unavailable. Retry only with the same operation_id and arguments")
	}
	if receipt != nil {
		if s.keys.Current(ctx, k) != nil {
			return nil, nil, agents.ErrDenied
		}
		if receipt.Refusal != "" {
			return nil, nil, refusal(receipt.Refusal)
		}
		out := responseMap{"operation_status": "completed", "state": receipt.State, "hint": "Already completed. No rerun or output replay."}
		if k.Read && len(receipt.Saved) > 0 {
			out["saved"] = receipt.Saved
		}
		return nil, out, nil
	}
	result, out, err := run(ctx, k, in)
	var refused refusal
	if err != nil && !errors.As(err, &refused) {
		return nil, nil, err
	}
	// Whitelist only the terminal state and committed note references. Never
	// persist output, artifacts, guest paths or draft contents.
	state, _ := out["state"].(string)
	r := agents.Receipt{State: state}
	if refused != "" {
		r.State = "refused"
		r.Refusal = string(refused)
	}
	saved, _ := out["saved"].([]responseMap)
	for _, n := range saved {
		note, _ := n["id"].(string)
		rev, _ := n["revision"].(string)
		r.Saved = append(r.Saved, agents.SavedRevision{ID: note, Revision: rev})
	}
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
	defer cancel()
	if s.keys.CompleteOperation(finish, k, id, hash, r) != nil {
		return nil, nil, agents.ErrUnconfirmed
	}
	if s.keys.Current(ctx, k) != nil {
		return nil, nil, agents.ErrDenied
	}
	return result, out, err
}
