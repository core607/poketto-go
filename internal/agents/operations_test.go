package agents

import (
	"errors"
	"testing"

	"github.com/core607/poketto-go/internal/account"
)

func TestOperationClaims(t *testing.T) {
	w := workspaceSetup(t)
	ctx := w.ctx
	k := w.issue("")
	id := randomID(16)
	hash := [32]byte{1}
	for _, bad := range []string{"", "a", id + "a", "ZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZ"} {
		if _, err := w.ClaimOperation(ctx, k, bad, hash); !errors.Is(err, ErrOperationID) {
			t.Fatal("invalid id accepted", err)
		}
	}
	results := make(chan error, 12)
	for range cap(results) {
		go func() { _, err := w.ClaimOperation(ctx, k, id, hash); results <- err }()
	}
	winners := 0
	for range cap(results) {
		switch err := <-results; err {
		case nil:
			winners++
		case ErrUnconfirmed:
		default:
			t.Fatal(err)
		}
	}
	if winners != 1 {
		t.Fatalf("%d winners", winners)
	}
	// A process can die after the effect but before its receipt is durable.
	restarted, err := New(ctx, w.db)
	w.check(err)
	if _, err := restarted.ClaimOperation(ctx, k, id, hash); !errors.Is(err, ErrUnconfirmed) {
		t.Fatal("restarted an interrupted operation", err)
	}
	receipt := Receipt{State: "succeeded", Saved: []SavedRevision{{ID: "draft", Revision: "original"}}}
	w.check(w.CompleteOperation(ctx, k, id, hash, receipt))
	if err := w.CompleteOperation(ctx, k, id, hash, Receipt{State: "failed"}); err == nil {
		t.Fatal("overwrote a receipt")
	}
	_, err = w.db.Exec(ctx, `INSERT INTO poketto_agent_operations(agent,operation,revision,fingerprint)
 SELECT $1,lpad(to_hex(i),32,'0'),$2,$3 FROM generate_series(1,$4::int) i`, k.ID, k.Revision, hash[:], OperationLimit-1)
	w.check(err)
	if _, err := w.ClaimOperation(ctx, k, randomID(16), hash); !errors.Is(err, ErrOperationLimit) {
		t.Fatal("limit ignored", err)
	}
	got, err := restarted.ClaimOperation(ctx, k, id, hash)
	w.check(err)
	if got == nil || got.State != receipt.State || len(got.Saved) != 1 || got.Saved[0] != receipt.Saved[0] {
		t.Fatal("receipt lost at capacity", got)
	}
	if _, err := w.ClaimOperation(ctx, k, id, [32]byte{}); !errors.Is(err, ErrOperationConflict) {
		t.Fatal("changed arguments", err)
	}
	users, err := account.New(ctx, w.db, nil)
	w.check(err)
	u, _, err := users.Register(ctx, "OtherOwner", "another secure test password")
	w.check(err)
	other := k
	other.Owner = u.ID
	if _, err := w.ClaimOperation(ctx, other, id, hash); !errors.Is(err, ErrDenied) {
		t.Fatal("owner mismatch", err)
	}
	token, err := w.Issue(ctx, u.ID, "another", k.Permissions)
	w.check(err)
	other, err = w.Resolve(ctx, token)
	w.check(err)
	for _, independent := range []Key{other, w.issue("")} {
		got, err := w.ClaimOperation(ctx, independent, id, hash)
		w.check(err)
		if got != nil {
			t.Fatal("cross-connection receipt")
		}
	}
	w.check(w.Update(ctx, k.Owner, k.ID, k.Revision, k.Permissions))
	if _, err := w.ClaimOperation(ctx, k, id, hash); !errors.Is(err, ErrDenied) {
		t.Fatal("stale key", err)
	}
	k.Revision++
	if _, err := w.ClaimOperation(ctx, k, id, hash); !errors.Is(err, ErrOperationConflict) {
		t.Fatal("grant changed", err)
	}
	w.check(w.Revoke(ctx, k.Owner, k.ID))
	if _, err := w.ClaimOperation(ctx, k, id, hash); !errors.Is(err, ErrDenied) {
		t.Fatal("revoked", err)
	}
	_, err = w.db.Exec(ctx, "DELETE FROM poketto_users WHERE id=$1", u.ID)
	w.check(err)
	checkCount := func(want int) {
		var n int
		w.check(w.db.QueryRow(ctx, "SELECT count(*) FROM poketto_agent_operations").Scan(&n))
		if n != want {
			t.Fatalf("found %d claims, want %d", n, want)
		}
	}
	w.check(w.collectOperations(ctx))
	checkCount(1)
	_, err = w.db.Exec(ctx, "UPDATE poketto_agent_keys SET expires_at=now()")
	w.check(err)
	w.check(w.collectOperations(ctx))
	checkCount(0)
}
