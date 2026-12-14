package agents

import (
	"errors"
	"github.com/core607/poketto-go/internal/account"
	"github.com/core607/poketto-go/internal/testdb"
	"testing"
)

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
	for _, p := range []Permissions{{}, {Write: true}, {Draft: true, Read: true}} {
		if _, err := store.Issue(ctx, u.ID, "device", p); !errors.Is(err, ErrInvalid) {
			t.Fatal("invalid access was granted")
		}
	}
	secret, err := store.Issue(ctx, u.ID, "desk", Permissions{Read: true})
	if err != nil {
		t.Fatal(err)
	}
	key, err := store.Resolve(ctx, secret)
	if err != nil || key.Owner != u.ID || key.Write || key.Draft {
		t.Fatal("incorrect scope")
	}
	if err := store.Update(ctx, other.ID, key.ID, Permissions{Read: true, Write: true}); !errors.Is(err, ErrDenied) {
		t.Fatal("modified someone else's key")
	}
	if err := store.Revoke(ctx, other.ID, key.ID); !errors.Is(err, ErrDenied) {
		t.Fatal("revoked someone else's key")
	}
	if err := store.Current(ctx, key); err != nil {
		t.Fatal(err)
	}
	if err := store.Update(ctx, u.ID, key.ID, Permissions{Read: true, Profile: true}); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(store.Current(ctx, key), ErrDenied) {
		t.Fatal("old permissions accepted")
	}
	if _, err := pool.Exec(ctx, "UPDATE poketto_agent_keys SET expires_at=now()-interval '1 second' WHERE id=$1", key.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Resolve(ctx, secret); !errors.Is(err, ErrDenied) {
		t.Fatal("expired key accepted")
	}
	if keys, err := store.List(ctx, u.ID); err != nil || len(keys) != 0 {
		t.Fatal("expired key listed")
	}
}
