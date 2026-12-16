package site_test

import (
	"strings"
	"testing"
)

func TestWanderReadsOnlyCurrentPublicSnapshots(t *testing.T) {
	owner, other := agentBrowser(t)
	other.authenticate(t, "/register", "Visitor")
	_, client := grantAgent(t, owner, "profile")
	_, reader := grantAgent(t, other, "read")
	call := func(command string) string {
		return invoke(t, client, "wander", args{"command": command}, false)
	}
	includes(t, call("--help"), "search WORDS")
	invoke(t, client, "wander", args{"command": "comment x"}, true)
	draft := formFields(t, owner.get(t, "/new", 200).body, "csrf")
	draft.Set("title", "Mountain train")
	draft.Set("body", strings.Repeat("山", 4000)+"尾页")
	privatePath := communityRedirectPath(t, owner.save(t, draft, nil, 303))
	id := strings.TrimPrefix(privatePath, "/notes/")
	excludes(t, call("search Mountain"), "Mountain train")
	invoke(t, client, "wander", args{"command": "read " + id}, true)
	preview := "/publish/" + id
	confirm := formFields(t, owner.get(t, preview, 200).body, "csrf", "revision", "version")
	path := communityRedirectPath(t, owner.form(t, preview, confirm, 303))
	for _, cmd := range []string{"look", "search Mountain", "author Writer"} {
		out := call(cmd)
		includes(t, out, "Mountain train", path, "Writer")
		excludes(t, out, id, confirm.Get("revision"), "尾页")
	}
	edit := formFields(t, owner.get(t, privatePath, 200).body, "csrf", "id", "revision")
	edit.Set("title", "Updated privately")
	edit.Set("body", "DRAFT ONLY")
	owner.save(t, edit, nil, 303)
	post := call("read " + path)
	includes(t, post, "Mountain train", "山", `"more":true`)
	excludes(t, post, id, "DRAFT ONLY", "尾页", "sourceId", confirm.Get("revision"))
	includes(t, invoke(t, reader, "wander", args{"command": "read " + path, "page": 2}, false), "尾页")
	withdraw := formFields(t, owner.get(t, path, 200).body, "csrf", "version")
	owner.form(t, path+"/unpublish", withdraw, 303)
	invoke(t, reader, "wander", args{"command": "read " + path}, true)
	excludes(t, call("look"), "Mountain train")
	excludes(t, call("search Mountain"), "Mountain train")
}
