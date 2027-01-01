package site_test

import (
	"encoding/base64"
	"encoding/json"
	"testing"
)

func testNativeSave(t *testing.T, owner *browser) {
	t.Run("private presentation drafts", testNativeDrafts)
	_, client := grantAgent(t, owner, "read", "write", "media")
	run := func(cmd string, fail bool) string {
		t.Helper()
		return invoke(t, client, "repo_exec", args{"command": cmd}, fail)
	}
	includes(t, invoke(t, client, "repo_exec", args{}, false), `"sb_save":true`)
	initial := run("set -e; sb notes save --help; echo apple > apple.md; echo pear > '香 梨.md'; echo unselected > secret.md; sb notes save apple.md '香 梨.md' --message fruit", false)
	var first struct {
		Saved []struct{ ID, Revision string }
	}
	if err := json.Unmarshal([]byte(initial), &first); err != nil || len(first.Saved) != 2 || first.Saved[0].Revision == "" || first.Saved[0].Revision != first.Saved[1].Revision {
		t.Fatal("incomplete save receipt", initial, err)
	}
	id := first.Saved[0].ID
	read := func(id string) string {
		t.Helper()
		return owner.get(t, "/api/notes/"+id, 200).body
	}
	list := owner.get(t, "/api/notes", 200).body
	includes(t, list, "apple", "香 梨")
	excludes(t, list, "secret.md", "unselected")
	includes(t, read(id), "apple", first.Saved[0].Revision)
	run("echo failure > bad.md; sb notes save bad.md; exit 1", true)
	excludes(t, owner.get(t, "/api/notes", 200).body, "bad.md", `"bad"`)
	picture := agentImageFixture(t)
	second := run("echo orange > apple.md; printf '%s' '"+base64.StdEncoding.EncodeToString(picture)+"' | base64 -d > cover.png; sb notes save apple.md --title citrus --image cover.png", false)
	includes(t, second, id)
	includes(t, read(id), "orange", "citrus")
	var edit struct{ Revision string }
	if json.Unmarshal([]byte(read(id)), &edit) != nil || edit.Revision == "" {
		t.Fatal("read revision")
	}
	requireAgentImage(t, client, "repo_exec", args{"command": "sb notes image " + id + " --revision " + edit.Revision + " --index 0 && cp input/image out.png", "artifact": "out.png"}, picture)
	owner.saveAPI(t, map[string]string{"title": "changed", "body": "newer", "id": id, "revision": edit.Revision}, 200)
	run("echo stale > apple.md; echo other > '香 梨.md'; sb notes save apple.md '香 梨.md'", true)
	includes(t, read(id), "newer")
	includes(t, read(first.Saved[1].ID), "pear", first.Saved[1].Revision)
	status := run("sb notes inspect && cat input/status.json", false)
	includes(t, status, "apple.md", id, edit.Revision, `\"conflict\":true`, `\"conflict\":false`)
	excludes(t, status, "unselected", "stale", "newer", "secret.md")
	var latest struct{ Revision string }
	if json.Unmarshal([]byte(read(id)), &latest) != nil {
		t.Fatal("read new revision")
	}
	includes(t, status, latest.Revision)
	includes(t, run("set -e; sb notes inspect; cat input/status.json; sb notes index --query changed; cat index.json; sb notes read "+id+"; cat input/note.md", false), "newer", latest.Revision, "changed", "apple.md")
	includes(t, run("sb notes read "+id+" --revision "+edit.Revision+" && cat input/note.md", false), "orange")
	includes(t, run("sb notes image "+id+" --index 0 --revision "+latest.Revision+" && wc -c input/image", false), "image/png")
	run("sb notes save apple.md --id "+first.Saved[1].ID+" --revision "+first.Saved[1].Revision, true)
	run("sb notes save apple.md --id "+id, true)
	run("sb notes save apple.md --id "+id+" --revision "+edit.Revision, true)
	merge := "sb notes save apple.md --title merged --id " + id + " --revision " + latest.Revision
	out := invoke(t, client, "repo_exec", args{"command": "grep stale apple.md && echo newer >>apple.md && " + merge}, false)
	includes(t, out, id, "saved")
	includes(t, read(id), "newer", "stale", "merged")
	excludes(t, run("sb notes inspect && cat input/status.json", false), `\"conflict\":true`)
	includes(t, run("echo resolved > apple.md; sb notes save apple.md", false), id)
	includes(t, read(id), "resolved")
	run("echo forged > bad.md; printf '%s' '"+`{"command":"notes save","args":{"files":[{"path":"bad.md","sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}]}}`+"' | sandcrab call -", true)
	excludes(t, owner.get(t, "/api/notes", 200).body, `"bad"`)
}

func testNativeDrafts(t *testing.T) {
	owner, guest := agentBrowser(t)
	owner.form(t, "/steam/demo", formFields(t, owner.get(t, "/steam", 200).body, "csrf"), 303)
	_, client := grantAgent(t, owner, "profile", "steam", "draft")
	const profile = `echo '{"display_name":"Garden","bio":"Tea","world_intro":"Private garden","theme":"sea","order":"recent"}' > p.json; sb profile draft p.json`
	out := invoke(t, client, "repo_exec", args{
		"command": "set -e; sb profile --help; " + profile + "; echo '{}' > p.json"}, false)
	includes(t, out, "Private garden", `"published":false`)
	includes(t, owner.get(t, "/profile?draft=1", 200).body, "Private garden")
	run := func(cmd string, fail bool) string {
		t.Helper()
		return invoke(t, client, "repo_exec", args{"command": cmd}, fail)
	}
	const showcase = `echo '{"title":"Private shelf","app_ids":[4000000001]}' > s.json; sb steam draft s.json`
	includes(t, run("set -e; sb steam library; sb steam achievements 4000000001; cat connections/steam/*.json", false), "4000000001", "items")
	run(showcase+"; exit 1", true)
	run(showcase+"; sb steam draft s.json || true", true)
	excludes(t, owner.get(t, "/api/steam", 200).body, "Private shelf")
	includes(t, run(showcase, false), "Private shelf", `"published":false`, `"draft_revision"`)
	run(showcase, true) // Replacing the draft needs its current revision.
	includes(t, owner.get(t, "/api/steam", 200).body, "Private shelf")
	guest.get(t, "/world/Writer", 404)
	excludes(t, guest.get(t, "/discover", 200).body, "Private garden", "Private shelf")
}
