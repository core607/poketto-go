package site_test

import (
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func testNativeSave(t *testing.T, owner *browser, reader *mcp.ClientSession) {
	t.Run("private presentation drafts", testNativeDrafts)
	_, client := grantAgent(t, owner, "read", "write", "media", "execute", "retain")
	run := func(copy, cmd string, fail bool) string {
		t.Helper()
		return invoke(t, client, "repo_exec", args{"copy": copy, "command": cmd}, fail)
	}
	includes(t, invoke(t, client, "repo_exec", args{}, false), `"sb_save":true`)
	initial := run("new", "set -e; sb save --help; echo apple > apple.md; echo pear > '香 梨.md'; echo unselected > secret.md; sb save apple.md '香 梨.md' --message fruit", false)
	var first struct {
		Copy  string
		Saved []struct{ ID, Revision string }
	}
	if err := json.Unmarshal([]byte(initial), &first); err != nil || first.Copy == "" || len(first.Saved) != 2 || first.Saved[0].Revision == "" || first.Saved[0].Revision != first.Saved[1].Revision {
		t.Fatal("incomplete save receipt", initial, err)
	}
	id := first.Saved[0].ID
	read := func(id string) string {
		t.Helper()
		return invoke(t, reader, "notebook", args{"action": "read", "id": id}, false)
	}
	list := invoke(t, reader, "notebook", args{"action": "list"}, false)
	includes(t, list, "apple", "香 梨")
	excludes(t, list, "secret.md", "unselected")
	includes(t, read(id), "apple", first.Saved[0].Revision)
	run(first.Copy, "echo failure > bad.md; sb save bad.md; exit 1", true)
	excludes(t, invoke(t, reader, "notebook", args{"action": "list"}, false), "bad.md", `"bad"`)
	picture := agentImageFixture(t)
	second := run(first.Copy, "echo orange > apple.md; printf '%s' '"+base64.StdEncoding.EncodeToString(picture)+"' | base64 -d > cover.png; sb save apple.md --title citrus --image cover.png", false)
	includes(t, second, id)
	includes(t, read(id), "orange", "citrus")
	var edit struct{ Revision string }
	if json.Unmarshal([]byte(read(id)), &edit) != nil || edit.Revision == "" {
		t.Fatal("read revision")
	}
	requireAgentImage(t, reader, "notebook", args{"action": "image", "id": id, "revision": edit.Revision, "image_index": 0}, picture)
	invoke(t, reader, "notebook", args{"action": "save", "title": "changed", "body": "newer", "id": id, "revision": edit.Revision}, false)
	run(first.Copy, "echo stale > apple.md; echo other > '香 梨.md'; sb save apple.md '香 梨.md'", true)
	includes(t, read(id), "newer")
	includes(t, read(first.Saved[1].ID), "pear", first.Saved[1].Revision)
	status := invoke(t, client, "repo_exec", args{"copy": first.Copy}, false)
	includes(t, status, "apple.md", id, edit.Revision, `"conflict":true`, `"conflict":false`)
	excludes(t, status, "unselected", "stale", "newer", "secret.md")
	includes(t, invoke(t, client, "repo_exec", args{"note_ids": []string{id}, "command": "cat notes/" + id + ".md"}, false), "newer")
	var latest struct{ Revision string }
	if json.Unmarshal([]byte(read(id)), &latest) != nil {
		t.Fatal("read new revision")
	}
	includes(t, status, latest.Revision)
	invoke(t, client, "repo_exec", args{"copy": first.Copy, "command": "true", "save": args{"file": "apple.md", "title": "accidental duplicate"}}, true)
	includes(t, run(first.Copy, "set -e; sb inspect; cat input/status.json; sb index --query changed; cat index.json; sb read "+id+"; cat input/note.md", false), "newer", latest.Revision, "changed", "apple.md")
	includes(t, run(first.Copy, "sb read "+id+" --revision "+edit.Revision+" && cat input/note.md", false), "orange")
	includes(t, run(first.Copy, "sb image "+id+" --index 0 --revision "+latest.Revision+" && wc -c input/image", false), "image/png")
	run(first.Copy, "sb save apple.md --id "+first.Saved[1].ID+" --revision "+first.Saved[1].Revision, true)
	run(first.Copy, "sb save apple.md --id "+id, true)
	run(first.Copy, "sb save apple.md --id "+id+" --revision "+edit.Revision, true)
	merge := "sb save apple.md --title merged --id " + id + " --revision " + latest.Revision
	out := invoke(t, client, "repo_exec", args{"copy": first.Copy, "command": "grep stale apple.md && echo newer >>apple.md && " + merge}, false)
	includes(t, out, id, "saved")
	includes(t, read(id), "newer", "stale", "merged")
	excludes(t, invoke(t, client, "repo_exec", args{"copy": first.Copy}, false), `"conflict":true`)
	includes(t, run(first.Copy, "echo resolved > apple.md; sb save apple.md", false), id)
	includes(t, read(id), "resolved")
	run(first.Copy, "echo forged > bad.md; printf '%s' '"+`{"command":"save","args":{"files":[{"path":"bad.md","sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}]}}`+"' | sandcrab call -", true)
	excludes(t, invoke(t, reader, "notebook", args{"action": "list"}, false), `"bad"`)
	invoke(t, client, "repo_exec", args{"copy": first.Copy, "discard": true}, false)
}

func testNativeDrafts(t *testing.T) {
	owner, guest := agentBrowser(t)
	owner.form(t, "/steam/demo", formFields(t, owner.get(t, "/steam", 200).body, "csrf"), 303)
	_, client := grantAgent(t, owner, "execute", "retain", "profile", "steam", "draft")
	const profile = `echo '{"display_name":"Garden","bio":"Tea","world_intro":"Private garden","theme":"sea","order":"recent"}' > p.json; sb draft profile p.json`
	out := invoke(t, client, "repo_exec", args{"copy": "new", "steam": true,
		"command": "set -e; sb draft --help; " + profile + "; echo '{}' > p.json"}, false)
	includes(t, out, "Private garden", `"published":false`)
	includes(t, owner.get(t, "/profile?draft=1", 200).body, "Private garden")
	var copy struct{ Copy string }
	if json.Unmarshal([]byte(out), &copy) != nil || copy.Copy == "" {
		t.Fatal(out)
	}
	run := func(cmd string, fail bool) string {
		t.Helper()
		return invoke(t, client, "repo_exec", args{"copy": copy.Copy, "command": cmd}, fail)
	}
	const showcase = `echo '{"title":"Private shelf","app_ids":[4000000001]}' > s.json; sb draft showcase s.json`
	includes(t, run("set -e; sb library; sb achievements 4000000001; cat connections/steam/*.json", false), "4000000001", "items")
	run(showcase+"; exit 1", true)
	run(showcase+"; sb draft showcase s.json || true", true)
	excludes(t, owner.get(t, "/api/steam", 200).body, "Private shelf")
	includes(t, run(showcase, false), "Private shelf", `"published":false`, `"draft_revision"`)
	run(showcase, true) // Replacing the draft needs its current revision.
	includes(t, owner.get(t, "/api/steam", 200).body, "Private shelf")
	guest.get(t, "/world/Writer", 404)
	excludes(t, guest.get(t, "/discover", 200).body, "Private garden", "Private shelf")
	invoke(t, client, "repo_exec", args{"copy": copy.Copy, "discard": true}, false)
}
