package site

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/core607/poketto-go/internal/agents"
	"github.com/core607/poketto-go/internal/notes"
	"github.com/core607/poketto-go/internal/steam"
	"github.com/core607/poketto-go/internal/testdb"
	"github.com/core607/sandcrab/sdk/go/sb"
)

func TestSourceTools(t *testing.T) {
	ctx, pool := testdb.Open(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	h, err := New(ctx, pool, t.TempDir())
	check(err)
	s := h.site
	owner, _, err := s.accounts.Register(ctx, "Reader", "a secure test password")
	check(err)
	link, err := s.steam.ConnectDemo(ctx, owner.ID)
	check(err)
	draft, err := s.steam.SaveDraft(ctx, owner.ID, steam.ShowcaseDraft{ConnectionID: link.ID, AppIDs: []uint32{4000000001}})
	check(err)
	token, err := s.keys.Issue(ctx, owner.ID, "sources", agents.Permissions{Workspace: true, Read: true, Media: true, SteamID: link.ID, Draft: true})
	check(err)
	k, err := s.keys.Resolve(ctx, token)
	check(err)
	var picture bytes.Buffer
	check(png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 1, 1))))
	digest, err := s.media.Put(k.Owner, bytes.NewReader(picture.Bytes()))
	check(err)
	n, err := s.notes.Save(ctx, k.Owner, notes.Note{Title: "Flowers", Body: strings.Repeat("abc", 30000), Credit: "source", Attachments: []string{digest}}, "")
	check(err)
	c := agents.Copy{ID: "private-copy", SteamID: link.ID, Baseline: map[string]agents.Baseline{"draft.md": {ID: n.ID, Revision: "old"}}}
	p := sourceTools{site: s, k: k, c: &c}
	call := func(name, args, path, want string) string {
		t.Helper()
		r, err := sb.New(p.tools()...)
		check(err)
		var got string
		p.deliver = func(_ context.Context, file string, data []byte) error {
			if file != path || path == "" {
				t.Fatalf("%s delivered to %s", name, file)
			}
			got = string(data)
			return nil
		}
		reply, err := r.Dispatch(ctx, []byte(fmt.Sprintf(`{"command":%q,"args":%s}`, name, args)), nil)
		if (err == nil) != (path != "") || !strings.Contains(got, want) || strings.Contains(got, c.ID) || strings.Contains(got, link.ID) || len(reply) > 65536 {
			t.Fatalf("unexpected %s result: %d bytes, %v", name, len(got), err)
		}
		return string(reply)
	}
	read := fmt.Sprintf(`{"id":%q,"revision":%q}`, n.ID, n.Revision)
	im := fmt.Sprintf(`{"id":%q,"revision":%q,"index":0}`, n.ID, n.Revision)
	call("notes index", `{"query":"LOW"}`, "index.json", n.ID)
	call("notes index", `{"query":"CAB"}`, "index.json", n.ID)
	call("notes inspect", "{}", "input/status.json", `"conflict":true`)
	if meta := call("notes read", read, "input/note.md", n.Body); !strings.Contains(meta, `"credit":"source"`) || !strings.Contains(meta, n.Revision) {
		t.Fatal(meta)
	}
	call("notes image", im, "input/image", picture.String())
	files, err := s.workspaceFiles(ctx, k, &c, false)
	check(err)
	for _, field := range []string{"playtime_minutes", "recent_minutes", "purchase"} {
		if !bytes.Contains(files["AGENTS.md"], []byte(field)) {
			t.Fatalf("missing Steam guidance for %s", field)
		}
	}
	call("steam library", "{}", "connections/steam/library.json", draft.Revision)
	call("steam library", `{"offset":7}`, "connections/steam/library.json", `"total_playtime_status":"unknown"`)
	call("steam achievements", `{"app_id":4000000001,"offset":1}`, "connections/steam/achievements.json", "发现一条新路线")
	call("steam achievements", `{"app_id":8294967297}`, "", "")
	call("steam library", `{"offset":-1}`, "", "")
	call("notes image", read, "", "")
	call("notes read", `{"id":"../outside"}`, "", "")
	p.k.Media = false
	call("notes image", im, "", "")
	p.k.Read = false
	call("notes index", "{}", "", "")
	call("notes read", read, "", "")
	call("notes inspect", "{}", "", "")
	c.SteamID = "other"
	call("steam achievements", `{"app_id":4000000001}`, "", "")
	c.SteamID = ""
	call("steam library", "{}", "", "")
	files, err = s.workspaceFiles(ctx, p.k, &c, false)
	check(err)
	if bytes.Contains(files["AGENTS.md"], []byte("playtime_minutes")) {
		t.Fatal("Steam guidance without a linked workspace")
	}

	_, err = pool.Exec(ctx, `UPDATE poketto_steam_links SET snapshot=jsonb_set(snapshot,'{games}',
		(SELECT jsonb_agg(jsonb_build_object('app_id',i,'name',repeat('a',150))) FROM generate_series(1,12000) i))
		WHERE owner_id=$1`, k.Owner)
	check(err)
	data, err := s.libraryBytes(ctx, k, nil)
	check(err)
	if !bytes.Contains(data, []byte(`"total":12000`)) || bytes.Count(data, []byte(`"app_id":`)) != 1000 {
		t.Fatal("oversized preload lost its total or first page")
	}
}
