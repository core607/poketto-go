package site_test

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func agentImageFixture(t *testing.T) []byte {
	t.Helper()
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 2, 1))); err != nil {
		t.Fatal(err)
	}
	return picture.Bytes()
}

func requireAgentImage(t *testing.T, client *mcp.ClientSession, tool string, input args, want []byte) {
	t.Helper()
	res, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: input})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError || len(res.Content) != 2 {
		t.Fatalf("%s missing image result", tool)
	}
	img, ok := res.Content[1].(*mcp.ImageContent)
	if !ok || img.MIMEType != "image/png" || !bytes.Equal(img.Data, want) {
		t.Fatal("unexpected image type or bytes")
	}
}

func TestAgentImageScope(t *testing.T) {
	owner, other := agentBrowser(t)
	picture := agentImageFixture(t)
	form := formFields(t, owner.get(t, "/new", 200).body, "csrf")
	form.Set("title", "Still life")
	form.Set("body", "Private content")
	id := strings.TrimPrefix(communityRedirectPath(t, owner.save(t, form, picture, 303)), "/notes/")
	excludes(t, owner.get(t, "/agents", 200).body, `name="read" checked`, `name="media" checked`)
	_, client := grantAgent(t, owner, "read")
	directory := invoke(t, client, "notebook", args{"action": "list", "q": "LIFE"}, false)
	includes(t, directory, id, `"images":1`)
	excludes(t, directory, "Private content")
	excludes(t, invoke(t, client, "notebook", args{"action": "list", "q": "Something else"}, false), id)
	var index struct{ Notes []struct{ Revision string } }
	if json.Unmarshal([]byte(directory), &index) != nil || len(index.Notes) != 1 {
		t.Fatal("missing note metadata")
	}
	req := args{"action": "image", "id": id, "revision": index.Notes[0].Revision, "image_index": 0}
	invoke(t, client, "notebook", req, true)
	update := formFields(t, owner.get(t, "/agents", 200).body, "csrf", "id", "revision")
	update.Set("media", "on")
	owner.form(t, "/agents/update", update, 422)
	update.Set("read", "on")
	update.Set("write", "on")
	owner.form(t, "/agents/update", update, 303)
	includes(t, invoke(t, client, "access", args{}, false), `"read_images":true`)
	requireAgentImage(t, client, "notebook", req, picture)
	req["image_index"] = 1
	invoke(t, client, "notebook", req, true)
	req["image_index"] = 0
	other.authenticate(t, "/register", "Other")
	_, foreign := grantAgent(t, other, "read", "media")
	invoke(t, foreign, "notebook", req, true)
	changed := invoke(t, client, "notebook", args{"action": "save", "id": id, "revision": req["revision"], "title": "Renamed", "body": "changed"}, false)
	invoke(t, client, "notebook", req, true)
	var current struct{ Revision string }
	if json.Unmarshal([]byte(changed), &current) != nil {
		t.Fatal("missing saved revision")
	}
	req["revision"] = current.Revision
	requireAgentImage(t, client, "notebook", req, picture)
	update.Set("revision", formFields(t, owner.get(t, "/agents", 200).body, "revision").Get("revision"))
	update.Del("media")
	owner.form(t, "/agents/update", update, 303)
	invoke(t, client, "notebook", req, true)
	includes(t, invoke(t, client, "notebook", args{"action": "read", "id": id}, false), "changed")
}
