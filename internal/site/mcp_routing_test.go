package site

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/core607/poketto-go/internal/account"
	"github.com/core607/poketto-go/internal/agents"
	"github.com/core607/poketto-go/internal/steam"
	"github.com/core607/poketto-go/internal/testdb"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/sync/semaphore"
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
	s := site{mcpBuffers: semaphore.NewWeighted(12 << 20)}
	s.steam, err = steam.New(ctx, db)
	check(err)
	check(s.mcpBuffers.Acquire(ctx, 12<<20))
	s.keys, err = agents.New(ctx, db)
	check(err)
	token, err := s.keys.Issue(ctx, owner.ID, "device", agents.Permissions{Read: true, Workspace: true})
	check(err)
	k, err := s.keys.Resolve(ctx, token)
	check(err)
	// No router is installed. A busy admission must never try to resolve a node.
	in := execInput{OperationID: "10101010101010101010101010101010", Command: "true"}
	_, _, err = s.execOnce(ctx, k, in, s.execCopy)
	if !errors.Is(err, refusal("application input budget busy")) {
		t.Fatal("expected explicit refusal", err)
	}
	mustNotRun := func(context.Context, agents.Key, execInput) (*mcp.CallToolResult, responseMap, error) {
		t.Fatal("replayed request")
		return nil, nil, nil
	}
	_, _, again := s.execOnce(ctx, k, in, mustNotRun)
	if !errors.Is(again, err) {
		t.Fatal("refusal not preserved", again)
	}
	var count int
	check(db.QueryRow(ctx, "SELECT count(*) FROM poketto_agent_copies").Scan(&count))
	if count != 0 {
		t.Fatal("queued cleanup for unplaced volumes")
	}
	c, fresh, err := s.keys.BeginWorkspace(ctx, k)
	check(err)
	if !fresh {
		t.Fatal("unexpected stale lease")
	}
	check(s.keys.FinishCopy(ctx, &c, false))
	var before, after time.Time
	check(db.QueryRow(ctx, "UPDATE poketto_agent_copies SET expires=now()+interval '1 minute' RETURNING expires").Scan(&before))
	if _, _, err = s.execCopy(ctx, k, in); !errors.Is(err, refusal("application input budget busy")) {
		t.Fatal(err)
	}
	check(db.QueryRow(ctx, "SELECT expires FROM poketto_agent_copies WHERE ticket='' AND phase='ready'").Scan(&after))
	if !before.Equal(after) {
		t.Fatal("refusal renewed the idle lease")
	}
	// An ambiguous delivery is still not replayable and cannot be reported
	// as a definite refusal.
	in.OperationID = "12121212121212121212121212121212"
	_, _, err = s.execOnce(ctx, k, in, func(context.Context, agents.Key, execInput) (*mcp.CallToolResult, responseMap, error) {
		return nil, nil, context.DeadlineExceeded
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	_, _, err = s.execOnce(ctx, k, in, mustNotRun)
	if !errors.Is(err, agents.ErrUnconfirmed) {
		t.Fatal(err)
	}
}
