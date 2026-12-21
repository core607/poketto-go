package site

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/core607/poketto-go/internal/account"
	"github.com/core607/poketto-go/internal/agents"
	"github.com/core607/poketto-go/internal/testdb"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestOperationReceiptAfterDisconnect(t *testing.T) {
	var empty execInput
	if json.Unmarshal([]byte(`{"operation_id":""}`), &empty) == nil {
		t.Fatal("empty operation ID bypassed protection")
	}
	ctx, db := testdb.Open(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	users, err := account.New(ctx, db, nil)
	check(err)
	owner, _, err := users.Register(ctx, "Writer", "a secure test password")
	check(err)
	s := site{copies: true}
	s.keys, err = agents.New(ctx, db)
	check(err)
	token, err := s.keys.Issue(ctx, owner.ID, "device", agents.Permissions{Read: true, Write: true, Workspace: true})
	check(err)
	k, err := s.keys.Resolve(ctx, token)
	check(err)
	ctx = context.WithValue(ctx, agentContext{}, k)
	id := "0123456789abcdef0123456789abcdef"
	in := execInput{OperationID: operationID(id), Command: "secret command", Artifact: "secret.png"}
	// Simulate losing the transport just as the private save finishes.
	first, drop := context.WithCancel(ctx)
	defer drop()
	_, _, _ = s.execOnce(first, k, in, func(context.Context, agents.Key, execInput) (*mcp.CallToolResult, responseMap, error) {
		drop()
		return nil, responseMap{"state": "succeeded", "stdout": "secret output", "artifact": "secret bytes",
			"saved": []responseMap{{"id": "note", "revision": "rev", "file": "secret.md"}}}, nil
	})
	s.keys, err = agents.New(ctx, db)
	check(err)
	_, out, err := s.agentExec(ctx, nil, in)
	check(err)
	raw, err := json.Marshal(out)
	check(err)
	if out["operation_status"] != "completed" || strings.Contains(string(raw), "secret") || !strings.Contains(string(raw), `"revision":"rev"`) {
		t.Fatal("unexpected duplicate reply", out)
	}
	var row string
	check(db.QueryRow(ctx, "SELECT row_to_json(o)::text FROM poketto_agent_operations o").Scan(&row))
	if strings.Contains(row, "secret") {
		t.Fatal("request or result retained")
	}
	conflict := in
	conflict.Artifact = "other.png"
	if _, _, err = s.agentExec(ctx, nil, conflict); !errors.Is(err, agents.ErrOperationConflict) {
		t.Fatal("artifact conflict", err)
	}
	check(s.keys.Revoke(ctx, k.Owner, k.ID))
	if _, _, err = s.agentExec(ctx, nil, in); !errors.Is(err, agents.ErrDenied) {
		t.Fatal("revoked receipt", err)
	}
}
