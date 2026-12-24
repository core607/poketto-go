package agents

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/core607/poketto-go/internal/account"
	"github.com/core607/poketto-go/internal/sandbox"
	"github.com/core607/poketto-go/internal/steam"
	"github.com/core607/poketto-go/internal/testdb"
)

type workspaceTest struct {
	*testing.T
	*Store
	ctx   context.Context
	owner string
	steam *steam.Store
}

func workspaceSetup(t *testing.T) *workspaceTest {
	w := &workspaceTest{T: t}
	ctx, db := testdb.Open(t)
	w.ctx = ctx
	users, err := account.New(ctx, db, nil)
	w.check(err)
	u, _, err := users.Register(ctx, "Writer", "a local example password")
	w.check(err)
	w.owner = u.ID
	w.steam, err = steam.New(ctx, db)
	w.check(err)
	w.Store, err = New(ctx, db)
	w.check(err)
	return w
}

func (w *workspaceTest) check(err error) {
	w.Helper()
	if err != nil {
		w.Fatal(err)
	}
}

func (w *workspaceTest) issue(link string) Key {
	w.Helper()
	token, err := w.Issue(w.ctx, w.owner, "workspace", Permissions{Workspace: true, Read: true, SteamID: link})
	w.check(err)
	k, err := w.Resolve(w.ctx, token)
	w.check(err)
	return k
}

func (w *workspaceTest) reserve(k Key, wantFresh bool) Copy {
	w.Helper()
	c, fresh, err := w.BeginWorkspace(w.ctx, k)
	w.check(err)
	if fresh != wantFresh || c.Volume == "" || (fresh && len(c.Baseline) != 0) {
		w.Fatal("unexpected workspace state", fresh)
	}
	return c
}

func (w *workspaceTest) claim(k Key, wantFresh bool) Copy {
	w.Helper()
	c := w.reserve(k, wantFresh)
	if wantFresh {
		w.check(w.RecordGrant(w.ctx, &c, sandbox.Grant{ByteLimit: 8 << 20, InodeLimit: 128}))
	}
	return c
}

func TestWorkspaceAbandonBeforePlacement(t *testing.T) {
	w := workspaceSetup(t)
	k := w.issue("")
	empty := w.reserve(k, true)
	w.check(w.AbandonUnplaced(w.ctx, empty))
	actual := w.claim(k, true)
	if err := w.AbandonUnplaced(w.ctx, empty); !errors.Is(err, ErrCopy) {
		t.Fatal("stale admission changed the new reservation", err)
	}
	w.check(w.FinishCopy(w.ctx, &actual, false))
	live := w.claim(k, false)
	if err := w.AbandonUnplaced(w.ctx, live); !errors.Is(err, ErrCopy) {
		t.Fatal("a reusable volume lost its cleanup record", err)
	}
	w.check(w.FinishCopy(w.ctx, &live, false))
	w.check(w.CollectCopies(w.ctx, func(context.Context, string, string, sandbox.Grant) error {
		t.Fatal("unplaced reservation queued for remote cleanup")
		return nil
	}))
}

func TestWorkspaceGrantRequiresCurrentReservation(t *testing.T) {
	w := workspaceSetup(t)
	k := w.issue("")
	c := w.reserve(k, true)
	expectStale := func(err error) {
		t.Helper()
		if !errors.Is(err, ErrCopy) {
			t.Fatal("invalid grant transition", err)
		}
	}
	expectStale(w.FinishCopy(w.ctx, &c, false))
	for _, invalid := range []sandbox.Grant{{}, {ByteLimit: 1}, {InodeLimit: 1}, {ByteLimit: -1, InodeLimit: 1}} {
		expectStale(w.RecordGrant(w.ctx, &c, invalid))
	}
	grant := sandbox.Grant{ByteLimit: 5 << 30, InodeLimit: 9102}
	for _, change := range []func(*Copy){
		func(f *Copy) { f.ID = "other" },
		func(f *Copy) { f.Volume = "other" },
		func(f *Copy) { f.ticket = "other" },
	} {
		f := c
		change(&f)
		expectStale(w.RecordGrant(w.ctx, &f, grant))
	}
	w.check(w.RecordGrant(w.ctx, &c, grant))
	expectStale(w.AbandonUnplaced(w.ctx, c))
	expectStale(w.RecordGrant(w.ctx, &c, sandbox.Grant{ByteLimit: 1, InodeLimit: 1}))
	before := c.Expires
	w.check(w.ReleaseIdle(w.ctx, &c))
	live := w.claim(k, false)
	if c.Grant != grant || live.Grant != grant || !before.Equal(live.Expires) {
		t.Fatal("changed an existing grant or renewed a refused command")
	}
}

func TestWorkspaceUnknownGrantIsCleanupOnly(t *testing.T) {
	w := workspaceSetup(t)
	k := w.issue("")
	lost := w.reserve(k, true)
	w.check(w.FinishCopy(w.ctx, &lost, true))
	expired := w.reserve(k, true)
	_, err := w.db.Exec(w.ctx, "UPDATE poketto_agent_copies SET busy_until='epoch' WHERE id=$1", expired.ID)
	w.check(err)
	for _, c := range []Copy{lost, expired} {
		if err := w.RecordGrant(w.ctx, &c, sandbox.Grant{ByteLimit: 1, InodeLimit: 2}); !errors.Is(err, ErrCopy) {
			t.Fatal("accepted a late grant", err)
		}
	}
	w.Store, err = New(w.ctx, w.db)
	w.check(err)
	pending := map[string]bool{lost.Volume: true, expired.Volume: true}
	w.check(w.CollectCopies(w.ctx, func(_ context.Context, owner, volume string, grant sandbox.Grant) error {
		if owner != w.owner || !pending[volume] || grant != (sandbox.Grant{}) {
			t.Fatal("changed an unknown allocation")
		}
		delete(pending, volume)
		return nil
	}))
	if len(pending) != 0 {
		t.Fatal("lost a cleanup record")
	}
}

func TestWorkspaceMigratesLegacyLimits(t *testing.T) {
	w := workspaceSetup(t)
	k := w.issue("")
	old := w.claim(k, true)
	w.check(w.FinishCopy(w.ctx, &old, false))
	_, err := w.db.Exec(w.ctx, "ALTER TABLE poketto_agent_copies DROP COLUMN byte_limit, DROP COLUMN inode_limit")
	w.check(err)
	w.Store, err = New(w.ctx, w.db)
	w.check(err)
	c := w.claim(k, false)
	if c.Volume != old.Volume || c.Grant != (sandbox.Grant{ByteLimit: 64 << 20, InodeLimit: 4096}) {
		t.Fatal("lost the original volume limits")
	}
}

func TestWorkspaceIgnoresExplicitCopies(t *testing.T) {
	w := workspaceSetup(t)
	k := w.issue("")
	old := w.claim(k, true)
	w.check(w.FinishCopy(w.ctx, &old, false))
	// Simulate the table before automatic workspaces.
	_, err := w.db.Exec(w.ctx, "ALTER TABLE poketto_agent_copies DROP COLUMN workspace")
	w.check(err)
	w.Store, err = New(w.ctx, w.db)
	w.check(err)
	c := w.claim(k, true)
	w.check(w.FinishCopy(w.ctx, &c, false))
	if c.Volume == old.Volume {
		t.Fatal("adopted explicit copy")
	}
}

func TestLegacyExecutionAloneCannotOpenWorkspace(t *testing.T) {
	w := workspaceSetup(t)
	k := w.issue("")
	_, err := w.db.Exec(w.ctx, "UPDATE poketto_agent_keys SET retain=false WHERE id=$1", k.ID)
	w.check(err)
	if _, _, err := w.BeginWorkspace(w.ctx, k); !errors.Is(err, ErrDenied) {
		t.Fatal("stale grant admitted", err)
	}
	keys, err := w.List(w.ctx, k.Owner)
	w.check(err)
	if keys[0].Workspace {
		t.Fatal("old key gained storage")
	}
	if _, _, err := w.BeginWorkspace(w.ctx, keys[0]); !errors.Is(err, ErrDenied) {
		t.Fatal("old key admitted", err)
	}
}

func TestWorkspaceBindsGrantAndLiveSteamLink(t *testing.T) {
	w := workspaceSetup(t)
	link, err := w.steam.ConnectDemo(w.ctx, w.owner)
	w.check(err)
	k := w.issue(link.ID)
	c := w.claim(k, true)
	if c.SteamID != link.ID {
		t.Fatal("missing authorized Steam link")
	}
	c.Baseline["draft.md"] = Baseline{ID: "one", Revision: "two"}
	w.check(w.FinishCopy(w.ctx, &c, false))
	w.Store, err = New(w.ctx, w.db)
	w.check(err)
	again := w.claim(k, false)
	if again.Volume != c.Volume || again.Grant != c.Grant || again.Baseline["draft.md"] != c.Baseline["draft.md"] {
		t.Fatal("restart lost the workspace")
	}
	w.check(w.FinishCopy(w.ctx, &again, false))

	w.check(w.steam.Revoke(w.ctx, w.owner))
	replacement, err := w.steam.ConnectDemo(w.ctx, w.owner)
	w.check(err)
	notes := w.claim(k, true)
	if notes.Volume == c.Volume || notes.SteamID != "" {
		t.Fatal("read a stale volume or inherited new Steam access")
	}
	w.check(w.FinishCopy(w.ctx, &notes, false))
	w.check(w.Update(w.ctx, k.Owner, k.ID, k.Revision, k.Permissions))
	if _, _, err := w.BeginWorkspace(w.ctx, k); !errors.Is(err, ErrDenied) {
		t.Fatal("admitted a stale grant", err)
	}
	k.Revision++
	current := w.claim(k, true)
	if current.Volume == notes.Volume || current.SteamID != "" {
		t.Fatal("grant revision did not isolate the workspace")
	}
	w.check(w.FinishCopy(w.ctx, &current, false))
	for _, mutate := range []func(*Key){
		func(f *Key) { f.Owner = "another" },
		func(f *Key) { f.SteamID = replacement.ID },
		func(f *Key) { f.Write = true },
		func(f *Key) { f.Workspace = false },
	} {
		forged := k
		mutate(&forged)
		if _, _, err := w.BeginWorkspace(w.ctx, forged); !errors.Is(err, ErrDenied) {
			t.Fatal("invalid authority accepted", err)
		}
	}
}

func TestWorkspaceWaitsAcrossStores(t *testing.T) {
	w := workspaceSetup(t)
	other, err := New(w.ctx, w.db)
	w.check(err)
	k := w.issue("")
	first := w.claim(k, true)
	short, cancel := context.WithTimeout(w.ctx, 150*time.Millisecond)
	defer cancel()
	if _, _, err := other.BeginWorkspace(short, k); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("busy admission did not respect timeout", err)
	}

	// More callers than pool connections must still let the holder finish.
	ctx, stop := context.WithTimeout(w.ctx, 5*time.Second)
	defer stop()
	done := make(chan error, 6)
	for range cap(done) {
		go func() {
			next, fresh, err := other.BeginWorkspace(ctx, k)
			if err == nil {
				if fresh || next.Volume != first.Volume {
					err = errors.New("concurrent callers split the workspace")
				} else {
					next.Baseline[strconv.Itoa(len(next.Baseline))] = Baseline{ID: "edit"}
					err = other.FinishCopy(ctx, &next, false)
				}
			}
			done <- err
		}()
	}
	select {
	case err := <-done:
		t.Fatal("workspace claimed before release", err)
	case <-time.After(150 * time.Millisecond):
	}
	w.check(w.FinishCopy(ctx, &first, false))
	for range cap(done) {
		w.check(<-done)
	}
	last := w.claim(k, false)
	if len(last.Baseline) != cap(done) {
		t.Fatal("concurrent writes lost an edit")
	}
	go func() {
		_, _, err := other.BeginWorkspace(ctx, k)
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatal("claim returned before revocation", err)
	case <-time.After(150 * time.Millisecond):
	}
	w.check(w.Revoke(ctx, k.Owner, k.ID))
	if err := <-done; !errors.Is(err, ErrDenied) {
		t.Fatal("waiting caller ignored revocation", err)
	}
	w.check(w.FinishCopy(ctx, &last, true))
}

func TestWorkspaceCapacityAndCollection(t *testing.T) {
	w := workspaceSetup(t)
	k := w.issue("")
	failed := w.claim(k, true)
	w.check(w.FinishCopy(w.ctx, &failed, true))
	lost := w.claim(k, true)
	age := func(c Copy) {
		_, err := w.db.Exec(w.ctx, "UPDATE poketto_agent_copies SET busy_until='epoch' WHERE id=$1", c.ID)
		w.check(err)
	}
	age(lost)
	ready := w.claim(k, true)
	if err := w.FinishCopy(w.ctx, &lost, false); !errors.Is(err, ErrCopy) {
		t.Fatal("late creation accepted", err)
	}
	w.check(w.FinishCopy(w.ctx, &ready, false))
	busy := w.claim(k, false)
	age(busy)
	stale := w.claim(k, true)
	w.check(w.FinishCopy(w.ctx, &stale, false))
	_, err := w.db.Exec(w.ctx, "UPDATE poketto_agent_copies SET expires='epoch' WHERE id=$1", stale.ID)
	w.check(err)

	active := w.claim(k, true)
	if active.Volume == stale.Volume || active.Volume == busy.Volume {
		t.Fatal("claimed an expired workspace")
	}
	revoke := w.issue("")
	retired := w.claim(revoke, true)
	w.check(w.FinishCopy(w.ctx, &retired, false))
	for range workspaceLimit - 2 {
		w.claim(w.issue(""), true)
	}
	extra := w.issue("")
	if _, _, err := w.BeginWorkspace(w.ctx, extra); !errors.Is(err, ErrCopyLimit) {
		t.Fatal("exceeded workspace budget", err)
	}
	w.check(w.Revoke(w.ctx, revoke.Owner, revoke.ID))
	w.claim(extra, true)
	removed := map[string]bool{}
	w.check(w.CollectCopies(w.ctx, func(_ context.Context, owner, v string, _ sandbox.Grant) error {
		if owner != w.owner {
			t.Fatal("lost owner")
		}
		removed[v] = true
		return nil
	}))
	for _, c := range []Copy{failed, lost, busy, stale, retired} {
		if !removed[c.Volume] {
			t.Fatal("missed a retired workspace")
		}
	}
	if len(removed) != 5 {
		t.Fatal("collected an active workspace")
	}
}

func TestWorkspaceIdleExpiryAndCleanupRetry(t *testing.T) {
	w := workspaceSetup(t)
	k := w.issue("")
	idle := w.claim(k, true)
	w.check(w.FinishCopy(w.ctx, &idle, false))
	var renewed bool
	w.check(w.db.QueryRow(w.ctx, `SELECT expires BETWEEN now()+interval '29 minutes' AND now()+interval '30 minutes'
		FROM poketto_agent_copies WHERE id=$1`, idle.ID).Scan(&renewed))
	if !renewed {
		t.Fatal("unexpected idle deadline")
	}
	_, err := w.db.Exec(w.ctx, "UPDATE poketto_agent_copies SET expires='epoch' WHERE id=$1", idle.ID)
	w.check(err)
	for range workspaceLimit {
		w.claim(w.issue(""), true)
	}
	unavailable := errors.New("unavailable")
	err = w.CollectCopies(w.ctx, func(_ context.Context, owner, v string, grant sandbox.Grant) error {
		if owner != k.Owner || v != idle.Volume || grant != idle.Grant {
			t.Fatal("wrong volume or grant")
		}
		return unavailable
	})
	if !errors.Is(err, unavailable) {
		t.Fatal("missed failed removal", err)
	}
	_, err = w.db.Exec(w.ctx, "UPDATE poketto_agent_copies SET busy_until='epoch' WHERE id=$1", idle.ID)
	w.check(err)
	w.Store, err = New(w.ctx, w.db)
	w.check(err)
	var retried string
	w.check(w.CollectCopies(w.ctx, func(_ context.Context, owner, v string, grant sandbox.Grant) error {
		if owner != k.Owner || grant != idle.Grant {
			t.Fatal("lost owner or grant")
		}
		retried = v
		return nil
	}))
	if retried != idle.Volume {
		t.Fatal("restart lost a cleanup retry")
	}
}

func TestIndependentClientsKeepTheirVolumesAtCapacity(t *testing.T) {
	w := workspaceSetup(t)
	clients := make(map[string]Key)
	for range 8 {
		key := w.issue("")
		c := w.claim(key, true)
		if _, shared := clients[c.Volume]; shared {
			t.Fatal("distinct connections shared a volume")
		}
		clients[c.Volume] = key
		w.check(w.FinishCopy(w.ctx, &c, false))
	}
	waiting := w.issue("")
	if _, _, err := w.BeginWorkspace(w.ctx, waiting); !errors.Is(err, ErrCopyLimit) {
		t.Fatal("expected capacity rejection", err)
	}
	for volume, key := range clients {
		c := w.claim(key, false)
		if c.Volume != volume {
			t.Fatal("workspace was replaced at capacity")
		}
		w.check(w.FinishCopy(w.ctx, &c, false))
	}
}
