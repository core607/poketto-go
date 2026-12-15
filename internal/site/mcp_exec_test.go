package site

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"slices"
	"strings"
	"testing"

	"github.com/core607/poketto-go/internal/account"
	"github.com/core607/poketto-go/internal/agents"
	"github.com/core607/poketto-go/internal/media"
	"github.com/core607/poketto-go/internal/notes"
	"github.com/core607/poketto-go/internal/sandbox"
	"github.com/core607/poketto-go/internal/testdb"
	"github.com/modelcontextprotocol/go-sdk/mcp"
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
	token, err := keys.Issue(ctx, owner.ID, "offline", agents.Permissions{Read: true, Write: true, Execute: true, Media: true})
	check(err)
	grant, err := keys.Resolve(ctx, token)
	check(err)
	s := site{keys: keys, media: images, notes: ns, uploads: make(chan struct{}, 2)}
	var picture bytes.Buffer
	check(png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	in := execInput{Command: "test", Artifact: "image.png", Save: &captureNote{Title: "Private album", File: "report.md", Image: "image.png"}}
	request, err := s.prepareGuest(ctx, grant, in)
	check(err)
	if !slices.Equal(request.Capture, []string{"report.md", "image.png"}) {
		t.Fatalf("capture list %v", request.Capture)
	}
	exit := 0
	result := sandbox.Result{State: "succeeded", ExitCode: &exit, Files: map[string][]byte{"report.md": []byte("draft body"), "image.png": picture.Bytes()}}
	result.Truncated = true
	if _, _, err := s.finishGuest(ctx, grant, in, result); err == nil {
		t.Fatal("saved truncated output")
	}
	result.Truncated = false
	result.Files["report.md"] = []byte{0xff, 0}
	if _, _, err := s.finishGuest(ctx, grant, in, result); err == nil {
		t.Fatal("binary snapshot was accepted as Markdown")
	}
	result.Files["report.md"] = []byte("draft body")
	res, _, err := s.finishGuest(ctx, grant, in, result)
	check(err)
	if !bytes.Equal(res.Content[1].(*mcp.ImageContent).Data, picture.Bytes()) {
		t.Fatal("artifact was not returned")
	}
	list, err := ns.List(ctx, owner.ID)
	check(err)
	if len(list) != 1 || len(list[0].Attachments) != 1 {
		t.Fatal("capture lost image or saved an extra note")
	}
	note := list[0]
	zero := 0
	data, err := s.prepareGuest(ctx, grant, execInput{Command: "test", NoteIndex: true, NoteImage: &imageSelection{ID: note.ID, Revision: note.Revision, Index: &zero}})
	check(err)
	index := string(data.Files["index.json"])
	if !strings.Contains(index, note.ID) || strings.Contains(index, "draft body") || strings.Contains(index, note.Attachments[0]) || !bytes.Equal(data.Files["input/image"], picture.Bytes()) {
		t.Fatal("unexpected guest projection")
	}
	check(keys.Revoke(ctx, owner.ID, grant.ID))
	if reply, body, err := s.finishGuest(ctx, grant, in, result); !errors.Is(err, agents.ErrDenied) || reply != nil || body != nil {
		t.Fatal("revoked grant received output")
	}
	list, err = ns.List(ctx, owner.ID)
	check(err)
	if len(list) != 1 {
		t.Fatal("revoked grant saved output")
	}
}
