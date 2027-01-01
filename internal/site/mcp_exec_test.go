package site

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/core607/poketto-go/internal/account"
	"github.com/core607/poketto-go/internal/agents"
	"github.com/core607/poketto-go/internal/media"
	"github.com/core607/poketto-go/internal/notes"
	"github.com/core607/poketto-go/internal/sandbox"
	"github.com/core607/poketto-go/internal/testdb"
	notehost "github.com/core607/poketto-go/internal/tools/notes/host"
	"github.com/core607/sandcrab/sdk/go/sb"
)

func TestAgentOutputChecks(t *testing.T) {
	s := site{uploads: make(chan struct{}, 2)}
	for name, data := range map[string][]byte{"bad.png": []byte("test"), "invalid.txt": {255}, "binary": {0}, "large.md": make([]byte, maxTransfer+1)} {
		if _, err := s.agentArtifact(name, data, responseMap{}); err == nil {
			t.Fatalf("accepted %s", name)
		}
	}
	out := responseMap{}
	if im, err := s.agentArtifact("album.txt", []byte("Summer"), out); err != nil || im != nil || out["artifact"].(responseMap)["text"] != "Summer" {
		t.Fatal("text artifact missing")
	}
}

// The native release test supplies real command results. This test drives the
// host's input and output boundaries directly on every PostgreSQL test run.
func TestAgentPrivateOutputs(t *testing.T) {
	ctx, pool := testdb.Open(t)
	root := t.TempDir()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ns, err := notes.New(root)
	check(err)
	images, err := media.New(root)
	check(err)
	users, err := account.New(ctx, pool, ns.Ensure)
	check(err)
	keys, err := agents.New(ctx, pool)
	check(err)
	owner, _, err := users.Register(ctx, "PrivateOutputs", "a secure test password")
	check(err)
	token, err := keys.Issue(ctx, owner.ID, "offline", agents.Permissions{Read: true, Write: true, Workspace: true, Media: true})
	check(err)
	grant, err := keys.Resolve(ctx, token)
	check(err)
	s := site{keys: keys, media: images, notes: ns, uploads: make(chan struct{}, 2)}
	var picture bytes.Buffer
	check(png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	in := execInput{Command: "test", Artifact: "image.png"}
	exit := 0
	result := sandbox.Result{State: "succeeded", ExitCode: &exit, Truncated: true, Files: map[string][]byte{"image.png": picture.Bytes()}}
	if _, _, err := s.commandOutput(in, result); err == nil {
		t.Fatal("accepted truncated output")
	}
	result.Truncated = false
	res, _, err := s.commandOutput(in, result)
	check(err)
	if !bytes.Equal(res.Data, picture.Bytes()) {
		t.Fatal("missing artifact")
	}
	c := agents.Copy{Baseline: map[string]agents.Baseline{}}
	draft := notehost.Selection{Files: []sb.File{{Path: "report.md", Bytes: []byte{0xff, 0}}}, Title: "Private album", Image: sb.File{Path: "image.png", Bytes: picture.Bytes()}}
	if _, err := s.commitSelection(ctx, grant, &c, draft); err == nil {
		t.Fatal("binary Markdown accepted")
	}
	draft.Files[0].Bytes = []byte("draft body")
	_, err = s.commitSelection(ctx, grant, &c, draft)
	check(err)
	list, err := ns.List(ctx, owner.ID)
	check(err)
	if len(list) != 1 || len(list[0].Attachments) != 1 {
		t.Fatal("capture lost image or saved an extra note")
	}
	note := list[0]
	zero := 0
	data, err := s.workspaceFiles(ctx, grant, &c, true)
	check(err)
	index := string(data["index.json"])
	im, err := s.selectedImage(ctx, grant, imageSelection{ID: note.ID, Revision: note.Revision, Index: &zero})
	check(err)
	if !strings.Contains(index, note.ID) || strings.Contains(index, "draft body") || strings.Contains(index, note.Attachments[0]) || !bytes.Equal(im.Data, picture.Bytes()) || string(data["notes/"+note.ID+".md"]) != "draft body" {
		t.Fatal("unexpected projection")
	}
	check(keys.Revoke(ctx, owner.ID, grant.ID))
	if _, err := s.commitSelection(ctx, grant, &c, draft); !errors.Is(err, agents.ErrDenied) {
		t.Fatal("revoked key saved output")
	}
	list, err = ns.List(ctx, owner.ID)
	check(err)
	if len(list) != 1 {
		t.Fatal("revoked grant saved output")
	}
}
