package agents

import (
	"errors"
	"testing"

	"github.com/core607/poketto-go/internal/account"
	"github.com/core607/poketto-go/internal/testdb"
)

func TestAgentRevisionUpgradeAndConcurrentUpdates(t *testing.T) {
	ctx, pool := testdb.Open(t)
	accounts, err := account.New(ctx, pool, nil)
	if err != nil {
		t.Fatal(err)
	}
	owner, _, err := accounts.Register(ctx, "Owner", "a local example password")
	if err != nil {
		t.Fatal(err)
	}
	store, err := New(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	initial := Permissions{Read: true}
	token, err := store.Issue(ctx, owner.ID, "desk", initial)
	if err != nil {
		t.Fatal(err)
	}
	// Recreate the previous table shape only inside this test's disposable schema.
	if _, err := pool.Exec(ctx, "ALTER TABLE poketto_agent_keys DROP COLUMN revision"); err != nil {
		t.Fatal(err)
	}
	store, err = New(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	key, err := store.Resolve(ctx, token)
	if err != nil || key.Revision != 1 || key.Permissions != initial {
		t.Fatal("upgrade changed the existing grant", err)
	}

	start := make(chan struct{})
	results := make(chan error, 2)
	for _, grant := range []Permissions{{Read: true, Write: true}, {Profile: true}} {
		go func() {
			<-start
			results <- store.Update(ctx, owner.ID, key.ID, key.Revision, grant)
		}()
	}
	close(start)
	one, two := <-results, <-results
	if one != nil {
		one, two = two, one
	}
	if one != nil || !errors.Is(two, ErrConflict) {
		t.Fatal("expected one accepted edit and one conflict", one, two)
	}
	current, err := store.Resolve(ctx, token)
	if err != nil || current.Revision != 2 || current.Write == current.Profile {
		t.Fatal("concurrent grants merged or lost", err)
	}
}

func TestAgentLifetimeAndIsolation(t *testing.T) {
	ctx, pool := testdb.Open(t)
	users, err := account.New(ctx, pool, nil)
	if err != nil {
		t.Fatal(err)
	}
	store, err := New(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	u, _, err := users.Register(ctx, "Reader", "a local example password")
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := users.Register(ctx, "Friend", "a local example password")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []Permissions{{}, {Write: true}, {Media: true, Workspace: true}, {Draft: true, Read: true}} {
		if _, err := store.Issue(ctx, u.ID, "device", p); !errors.Is(err, ErrInvalid) {
			t.Fatal("invalid access was granted")
		}
	}
	secret, err := store.Issue(ctx, u.ID, "desk", Permissions{Read: true})
	if err != nil {
		t.Fatal(err)
	}
	key, err := store.Resolve(ctx, secret)
	if err != nil || key.Owner != u.ID || key.Revision != 1 || key.Write || key.Draft || key.Media {
		t.Fatal("incorrect scope")
	}
	if err := store.Update(ctx, other.ID, key.ID, key.Revision, Permissions{Read: true, Write: true}); !errors.Is(err, ErrDenied) {
		t.Fatal("modified someone else's key")
	}
	if err := store.Revoke(ctx, other.ID, key.ID); !errors.Is(err, ErrDenied) {
		t.Fatal("revoked someone else's key")
	}
	if err := store.Current(ctx, key); err != nil {
		t.Fatal(err)
	}
	if err := store.Update(ctx, u.ID, key.ID, key.Revision, Permissions{Read: true, Media: true}); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(store.Current(ctx, key), ErrDenied) {
		t.Fatal("old permissions accepted")
	}
	if err := store.Update(ctx, u.ID, key.ID, key.Revision, Permissions{Read: true, Write: true}); !errors.Is(err, ErrConflict) {
		t.Fatal("stale grant accepted", err)
	}
	current, err := store.Resolve(ctx, secret)
	if err != nil || current.Revision != 2 || !current.Media || current.Write {
		t.Fatal("unexpected permissions after conflict", err)
	}
	if err := store.Update(ctx, u.ID, key.ID, current.Revision, key.Permissions); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(store.Current(ctx, key), ErrDenied) {
		t.Fatal("grant revived after permissions changed back")
	}
	if _, err := pool.Exec(ctx, "UPDATE poketto_agent_keys SET expires_at=now()-interval '1 second' WHERE id=$1", key.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Resolve(ctx, secret); !errors.Is(err, ErrDenied) {
		t.Fatal("expired key accepted")
	}
	if err := store.Update(ctx, u.ID, key.ID, key.Revision, key.Permissions); !errors.Is(err, ErrDenied) {
		t.Fatal("expired key disclosed", err)
	}
	if keys, err := store.List(ctx, u.ID); err != nil || len(keys) != 0 {
		t.Fatal("expired key listed")
	}
}
