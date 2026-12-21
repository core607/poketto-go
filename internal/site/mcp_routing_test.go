package site

import (
	"errors"
	"testing"

	"github.com/core607/poketto-go/internal/account"
	"github.com/core607/poketto-go/internal/agents"
	"github.com/core607/poketto-go/internal/sandbox"
	"github.com/core607/poketto-go/internal/steam"
	"github.com/core607/poketto-go/internal/testdb"
)

func TestBusyCommandReservesNoNode(t *testing.T) {
	ctx, db := testdb.Open(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	users, err := account.New(ctx, db, nil)
	check(err)
	owner, _, err := users.Register(ctx, "Writer", "a local example password")
	check(err)
	s := site{executions: make(chan struct{}, 1)}
	s.steam, err = steam.New(ctx, db)
	check(err)
	s.executions <- struct{}{}
	s.keys, err = agents.New(ctx, db)
	check(err)
	token, err := s.keys.Issue(ctx, owner.ID, "device", agents.Permissions{Read: true, Workspace: true})
	check(err)
	k, err := s.keys.Resolve(ctx, token)
	check(err)
	// No router is installed. A busy admission must never try to resolve a node.
	for range 2 {
		if _, _, err := s.execCopy(ctx, k, execInput{Command: "true"}); !errors.Is(err, sandbox.ErrBusy) {
			t.Fatal("expected busy admission", err)
		}
	}
	var count int
	check(db.QueryRow(ctx, "SELECT count(*) FROM poketto_agent_copies").Scan(&count))
	if count != 0 {
		t.Fatal("queued cleanup for unplaced volumes")
	}
}
