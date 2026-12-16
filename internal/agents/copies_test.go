package agents

import (
	"context"
	"errors"
	"testing"

	"github.com/core607/poketto-go/internal/account"
	"github.com/core607/poketto-go/internal/steam"
	"github.com/core607/poketto-go/internal/testdb"
)

func TestCopiesSurviveRestartAndDenyStaleAccess(t *testing.T) {
	ctx, db := testdb.Open(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	accounts, err := account.New(ctx, db, nil)
	check(err)
	steamStore, err := steam.New(ctx, db)
	check(err)
	keys, err := New(ctx, db)
	check(err)
	owner, _, err := accounts.Register(ctx, "Writer", "a local example password")
	check(err)
	other, _, err := accounts.Register(ctx, "Reader", "a local example password")
	check(err)
	link, err := steamStore.ConnectDemo(ctx, owner.ID)
	check(err)
	issue := func(user string, p Permissions) Key {
		token, e := keys.Issue(ctx, user, "copy client", p)
		check(e)
		k, e := keys.Resolve(ctx, token)
		check(e)
		return k
	}
	if _, e := keys.Issue(ctx, owner.ID, "invalid", Permissions{Retain: true, Read: true}); !errors.Is(e, ErrInvalid) {
		t.Fatal(e)
	}
	old := issue(owner.ID, Permissions{Execute: true})
	if _, e := keys.BeginCopy(ctx, old, "new", false); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
	grant := Permissions{Execute: true, Retain: true}
	k := issue(owner.ID, grant)
	another := issue(owner.ID, grant)
	foreign := issue(other.ID, grant)
	copy1, e := keys.BeginCopy(ctx, k, "new", false)
	check(e)
	base := Baseline{ID: "1", Revision: "2", SHA256: "3", Title: "draft"}
	copy1.Baseline["file.md"] = base
	deny := func(actor Key, id string) {
		t.Helper()
		if _, e := keys.BeginCopy(ctx, actor, id, false); e == nil {
			t.Fatal("unexpected copy access")
		}
	}
	deny(k, copy1.ID)
	check(keys.FinishCopy(ctx, &copy1, false))
	deny(another, copy1.ID)
	deny(foreign, copy1.ID)
	deny(k, copy1.Volume)
	keys, err = New(ctx, db)
	check(err)
	reopened, e := keys.BeginCopy(ctx, k, copy1.ID, false)
	check(e)
	if reopened.Volume != copy1.Volume || reopened.Baseline["file.md"] != base {
		t.Fatal("copy lost on restart")
	}
	if !errors.Is(keys.FinishCopy(ctx, &copy1, true), ErrCopy) {
		t.Fatal("late release allowed")
	}
	check(keys.FinishCopy(ctx, &reopened, false))
	// Simulate losing the server after committing a new path but before
	// checkpointing the baseline. Reusing this copy could create duplicates.
	abandoned, e := keys.BeginCopy(ctx, another, "new", false)
	check(e)
	check(keys.FinishCopy(ctx, &abandoned, false))
	_, e = keys.BeginCopy(ctx, another, abandoned.ID, false)
	check(e)
	_, e = db.Exec(ctx, "UPDATE poketto_agent_copies SET busy_until='epoch' WHERE id=$1", abandoned.ID)
	check(e)
	deny(another, abandoned.ID)
	cleaned := false
	check(keys.CollectCopies(ctx, func(_ context.Context, volume string) error {
		if volume != abandoned.Volume {
			t.Fatal("collected idle copy")
		}
		cleaned = true
		return nil
	}))
	if !cleaned {
		t.Fatal("abandoned ticket not collected")
	}

	withSteam := issue(owner.ID, Permissions{Execute: true, Retain: true, SteamID: link.ID})
	st, e := keys.BeginCopy(ctx, withSteam, "new", true)
	check(e)
	check(keys.FinishCopy(ctx, &st, false))
	check(steamStore.Revoke(ctx, owner.ID))
	deny(withSteam, st.ID)
	stale, e := keys.BeginCopy(ctx, another, "new", false)
	check(e)
	check(keys.FinishCopy(ctx, &stale, false))
	_, e = db.Exec(ctx, "UPDATE poketto_agent_copies SET expires=now()-interval '1 second' WHERE id=$1", stale.ID)
	check(e)
	deny(another, stale.ID)
	lost, e := keys.BeginCopy(ctx, another, "new", false)
	check(e)
	if _, e = keys.BeginCopy(ctx, k, "new", false); !errors.Is(e, ErrCopyLimit) {
		t.Fatalf("owner budget %v", e)
	}
	check(keys.Update(ctx, owner.ID, k.ID, k.Revision, k.Permissions))
	deny(k, copy1.ID)
	check(keys.Revoke(ctx, owner.ID, another.ID))
	deny(another, stale.ID)
	removed := map[string]bool{}
	collect := func(ctx context.Context, id string) error {
		if id == lost.Volume {
			t.Fatal("collected active operation")
		}
		removed[id] = true
		return nil
	}
	check(keys.CollectCopies(ctx, collect))
	if len(removed) != 3 || !removed[copy1.Volume] || !removed[st.Volume] || !removed[stale.Volume] {
		t.Fatal("wrong cleanup set", removed)
	}
	_, e = db.Exec(ctx, "UPDATE poketto_agent_copies SET busy_until='epoch'")
	check(e)
	fail := errors.New("disk unavailable")
	if e := keys.CollectCopies(ctx, func(context.Context, string) error { return fail }); !errors.Is(e, fail) {
		t.Fatal(e)
	}
	_, e = db.Exec(ctx, "UPDATE poketto_agent_copies SET busy_until='epoch'")
	check(e)
	check(keys.CollectCopies(ctx, func(_ context.Context, id string) error { removed[id] = true; return nil }))
	if !removed[lost.Volume] {
		t.Fatal("lost retry after crash")
	}
	var n int
	check(db.QueryRow(ctx, "SELECT count(*) FROM poketto_agent_copies").Scan(&n))
	if n != 0 {
		t.Fatal("cleanup ledger not empty")
	}
}
