package site_test

import (
	"context"
	"encoding/json"
	"github.com/core607/poketto-go/internal/agents"
	"github.com/core607/poketto-go/internal/sandbox"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Retire only this test schema's volumes before the database fixture goes away.
func cleanWorkspaces(t *testing.T, pool *pgxpool.Pool, socket string) {
	t.Helper()
	connect := sandbox.New
	if os.Getenv("POKETTO_SB_SAVES") == "on" {
		connect = sandbox.NewStagingClient
	}
	runner, err := connect(socket, os.Getenv("POKETTO_SANDCRAB_PROFILE"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		store, err := agents.New(ctx, pool)
		if err != nil {
			t.Error(err)
			return
		}
		if _, err := pool.Exec(ctx, "UPDATE poketto_agent_copies SET expires='epoch'"); err != nil {
			t.Error(err)
			return
		}
		if err := store.CollectCopies(ctx, sandbox.Local(runner).Remove); err != nil {
			t.Error(err)
		}
	})
}

type workspaceReceipt struct {
	State, Stdout string
	Saved         []struct{ ID, Revision string }
	Draft         json.RawMessage
}

func runWorkspace(t *testing.T, client *mcp.ClientSession, cmd string) workspaceReceipt {
	t.Helper()
	raw := invoke(t, client, "repo_exec", args{"command": cmd}, false)
	var result workspaceReceipt
	if json.Unmarshal([]byte(raw), &result) != nil || result.State != "succeeded" {
		t.Fatalf("workspace command failed: %s", raw)
	}
	return result
}

// A missing command fails in the guest. A forbidden host call fails the MCP request.
func unavailableCommand(t *testing.T, client *mcp.ClientSession, cmd string) {
	t.Helper()
	raw := invoke(t, client, "repo_exec", args{"command": cmd}, false)
	includes(t, raw, `"state":"failed"`)
	excludes(t, raw, `"saved"`, `"draft"`)
}

func testOwnerPublication(t *testing.T) {
	owner, guest := agentBrowser(t)
	owner.get(t, "/mcp", http.StatusUnauthorized)
	token, client := grantAgent(t, owner, "read")
	grants := func() string { return invoke(t, client, "repo_exec", args{}, false) }
	run := func(cmd string) workspaceReceipt {
		t.Helper()
		return runWorkspace(t, client, cmd)
	}
	const note = "printf 'private draft' > hidden.md && sb notes save hidden.md --title Hidden"
	const profile = `echo '{"display_name":"Home","world_intro":"exclusive intro","theme":"tools","order":"games","bio":"Rail writer"}' > p.json && sb profile draft p.json`
	includes(t, grants(), `"steam":false`, `"write_notes":false`, `"profile_draft":false`)
	unavailableCommand(t, client, note)
	unavailableCommand(t, client, profile)

	csrf := formFields(t, owner.get(t, "/steam", 200).body, "csrf")
	owner.form(t, "/steam/demo", csrf, 303)
	includes(t, grants(), `"steam":false`)
	unavailableCommand(t, client, "sb steam library")
	form := agentFields(t, owner.get(t, "/agents", 200).body, "csrf", "id", "revision", "link")
	for _, scope := range []string{"steam", "draft", "read", "write", "profile"} {
		form.Set(scope, "on")
	}
	owner.form(t, "/agents/update", form, 303)
	includes(t, grants(), `"steam":true`, `"write_notes":true`, `"profile_draft":true`)
	includes(t, run("set -e; sb --help; sb steam --help; sb steam games --help").Stdout, "steam", "games", "--limit")
	raw := run("test ! -e hidden.md && cp connections/steam/library.json .tmp/cache && cat .tmp/cache").Stdout
	includes(t, raw, "日落铁路", `"demo":true`, `"playtime_minutes":null`, `"recently_played":true`)
	includes(t, raw, `"total_playtime_status":"unknown"`, `"total_playtime_status":"zero_recorded"`, `"total_playtime_status":"played"`, `"purchase_status":"unknown"`)
	excludes(t, raw, form.Get("link"), "steam_id", token)
	includes(t, run("sb steam achievements 4000000001 && cat connections/steam/achievements.json").Stdout, "初次出发")
	invoke(t, client, "repo_exec", args{"command": "sb steam achievements 999"}, true)

	showcase := func(data string) string { return "echo '" + data + "' > s.json && sb steam draft s.json" }
	for _, invalid := range []string{
		`{"app_ids":[4000000001],"reviews":[{"app_id":4000000004,"review":"Not selected"}]}`,
		`{"app_ids":[999]}`,
	} {
		invoke(t, client, "repo_exec", args{"command": showcase(invalid)}, true)
	}
	prepared := run(showcase(`{"app_ids":[4000000001,4000000004],"title":"Late trains","description":"My selection","reviews":[{"app_id":4000000001,"review":"Morning ride"}]}`))
	includes(t, string(prepared.Draft), `"published":false`)
	includes(t, owner.get(t, "/api/steam", 200).body, "Late trains", "My selection", "Morning ride")
	includes(t, string(run(profile).Draft), `"published":false`)
	includes(t, owner.get(t, "/api/profile", 200).body, `"worldTheme":"tools"`)
	guest.get(t, "/world/Writer", 404)
	guest.get(t, "/u/Writer", 404)
	edit := owner.get(t, "/profile?draft=1", 200).body
	includes(t, edit, "exclusive intro", "Rail writer")
	card := owner.get(t, "/profile/card", 200).body
	includes(t, card, "查看 AI 草稿")
	excludes(t, card, "exclusive intro")

	saved := run(note).Saved
	if len(saved) != 1 || len(saved[0].ID) != 32 || saved[0].Revision == "" {
		t.Fatal("new private note missing")
	}
	ref := saved[0]
	includes(t, owner.get(t, "/notes/"+ref.ID, 200).body, "private draft")
	update := "printf 'second draft' > hidden.md && sb notes save hidden.md --title Updated --id " + ref.ID + " --revision " + ref.Revision
	run(update)
	invoke(t, client, "repo_exec", args{"command": update}, true)
	includes(t, run("sb notes read "+ref.ID+" && cat input/note.md && sb notes index && cat index.json").Stdout, "second draft", "Updated")

	selection := formFields(t, owner.get(t, "/steam", 200).body, "csrf", "connection", "draft_revision")
	selection["app_id"] = []string{"4000000001", "4000000004"}
	owner.form(t, "/steam/showcase", selection, 303)
	preview := owner.get(t, "/steam/preview", 200)
	includes(t, preview.body, "Late trains", "My selection", "Morning ride", "日落铁路", "窗边四季")
	excludes(t, guest.get(t, "/discover", 200).body, "日落铁路", "second draft")
	confirmation := formFields(t, preview.body, "csrf", "preview_version")
	confirmation.Set("confirm", "yes")
	posted := owner.form(t, "/steam/publish", confirmation, 303)
	share := communityRedirectPath(t, posted)
	if !strings.HasPrefix(share, "/p/") {
		t.Fatal("publication did not return a share link")
	}
	public := guest.get(t, share, 200)
	includes(t, public.body, "Late trains", "My selection", "Morning ride", "日落铁路", "窗边四季")
	excludes(t, public.body, "second draft", "exclusive intro", "微型博物馆", form.Get("link"), token)

	excludes(t, guest.get(t, "/u/Writer", 200).body, "Rail writer", "exclusive intro")
	adopt := formFields(t, edit, "csrf", "revision")
	adopt.Set("name", "Home")
	adopt.Set("world_intro", "exclusive intro")
	adopt.Set("theme", "tools")
	adopt.Set("order", "games")
	adopt.Set("bio", "Rail writer")
	adopt.Set("selection", "all")
	owner.form(t, "/profile", adopt, 303)
	includes(t, guest.get(t, "/u/Writer", 200).body, "Rail writer")
	guest.get(t, "/world/Writer", 404)
	enable := formFields(t, owner.get(t, "/profile/card", 200).body, "csrf", "revision")
	enable.Set("sharing", "share")
	owner.form(t, "/profile/card", enable, 303)
	includes(t, guest.get(t, "/world/Writer", 200).body, "exclusive intro", "theme-tools")

	// Reconnecting invalidates both the cached snapshot and live reads.
	run("test -s .tmp/cache")
	revoke := formFields(t, owner.get(t, "/steam", 200).body, "csrf", "connection")
	owner.form(t, "/steam/revoke", revoke, 303)
	owner.form(t, "/steam/demo", csrf, 303)
	if formFields(t, owner.get(t, "/agents", 200).body, "link").Get("link") == form.Get("link") {
		t.Fatal("reconnected Steam link reused its prior ID")
	}
	includes(t, grants(), `"steam":false`)
	run("test ! -e connections/steam && test ! -e .tmp/cache && test -f notes/" + ref.ID + ".md")
	unavailableCommand(t, client, "sb steam library")
	owner.form(t, "/agents/revoke", form, 303)
	req, err := http.NewRequestWithContext(t.Context(), "POST", owner.base+"/mcp", nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err := (agentTransport{token}).RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusUnauthorized {
		t.Fatal("revoked credential still usable")
	}
}

func testImageScopes(t *testing.T) {
	owner, other := agentBrowser(t)
	picture := agentImageFixture(t)
	form := formFields(t, owner.get(t, "/new", 200).body, "csrf")
	form.Set("title", "Still life")
	form.Set("body", "Private content")
	id := strings.TrimPrefix(communityRedirectPath(t, owner.save(t, form, picture, 303)), "/notes/")
	excludes(t, owner.get(t, "/agents", 200).body, `name="read" checked`, `name="media" checked`)
	_, client := grantAgent(t, owner, "read")
	directory := runWorkspace(t, client, "sb notes index --query LIFE >/dev/null && cat index.json").Stdout
	includes(t, directory, id, `"images":1`)
	excludes(t, directory, "Private content")
	excludes(t, runWorkspace(t, client, "sb notes index --query 'Something else' && cat index.json").Stdout, id)
	var index struct{ Notes []struct{ Revision string } }
	if json.Unmarshal([]byte(directory), &index) != nil || len(index.Notes) != 1 || index.Notes[0].Revision == "" {
		t.Fatal("missing note metadata")
	}
	rev := index.Notes[0].Revision
	image := func(revision string) string { return "sb notes image " + id + " --revision " + revision }
	readImage := func(revision string) {
		t.Helper()
		cmd := "rm -f input/image out.png && " + image(revision) + " --index 0 && cp input/image out.png"
		requireAgentImage(t, client, "repo_exec", args{"command": cmd, "artifact": "out.png"}, picture)
	}
	unavailableCommand(t, client, image(rev)+" --index 0")
	update := agentFields(t, owner.get(t, "/agents", 200).body, "csrf", "id", "revision")
	update.Set("media", "on")
	owner.form(t, "/agents/update", update, 422)
	update.Set("read", "on")
	update.Set("write", "on")
	owner.form(t, "/agents/update", update, 303)
	includes(t, invoke(t, client, "repo_exec", args{}, false), `"read_images":true`)
	readImage(rev)
	invoke(t, client, "repo_exec", args{"command": image(rev) + " --index 1"}, true)
	other.authenticate(t, "/register", "Other")
	_, foreign := grantAgent(t, other, "read", "media")
	runWorkspace(t, foreign, "test ! -e out.png && test ! -e input/image && test ! -e notes/"+id+".md")
	invoke(t, foreign, "repo_exec", args{"command": image(rev) + " --index 0"}, true)
	changed := runWorkspace(t, client, "printf changed > edit.md && sb notes save edit.md --title Renamed --id "+id+" --revision "+rev).Saved
	if len(changed) != 1 || changed[0].ID != id || changed[0].Revision == rev || changed[0].Revision == "" {
		t.Fatal("missing saved revision")
	}
	invoke(t, client, "repo_exec", args{"command": image(rev) + " --index 0"}, true)
	readImage(changed[0].Revision)
	update.Set("revision", formFields(t, owner.get(t, "/agents", 200).body, "revision").Get("revision"))
	update.Del("media")
	owner.form(t, "/agents/update", update, 303)
	includes(t, invoke(t, client, "repo_exec", args{}, false), `"read_images":false`)
	unavailableCommand(t, client, image(changed[0].Revision)+" --index 0")
	includes(t, runWorkspace(t, client, "test ! -e out.png && test ! -e input/image && cat notes/"+id+".md").Stdout, "changed")
}
