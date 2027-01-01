package site

import (
	"context"
	"crypto/sha256"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/core607/poketto-go/internal/agents"
	"github.com/core607/poketto-go/internal/community"
	"github.com/core607/poketto-go/internal/sandbox"
	"github.com/core607/poketto-go/internal/testdb"
)

func stagingRequest(name, data string) []byte {
	digest := sha256.Sum256([]byte(data))
	args := fmt.Sprintf(`"file":{"path":"draft.json","sha256":"%x"}`, digest)
	if name == "notes save" {
		args = fmt.Sprintf(`"files":[{"path":"note.md","sha256":"%x"}]`, digest)
	}
	return []byte(fmt.Sprintf(`{"command":%q,"args":{%s}}`, name, args))
}

func TestDraftCommands(t *testing.T) {
	for _, p := range []agents.Permissions{
		{Profile: true}, {SteamID: "link", Draft: true}, {Read: true, Write: true, SteamID: "link"},
		{Profile: true, Draft: true}, {Read: true, Write: true, Profile: true, SteamID: "link", Draft: true},
	} {
		p.Workspace = true
		for name, want := range map[string]bool{"notes save": p.Write, "profile draft": p.Profile, "steam draft": p.Draft && p.SteamID != ""} {
			req := sandbox.Request{Files: map[string][]byte{}}
			var staged stagedCommand
			if err := staged.bind(&req, &sourceTools{site: &site{stageSaves: true}, c: &agents.Copy{SteamID: p.SteamID}, k: agents.Key{Permissions: p}}, func(context.Context) bool { return true }); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(req.Files[".sb/commands.json"]), `"name":"`+name+`"`) != want {
				t.Fatalf("unexpected command %s for %+v", name, p)
			}
			if strings.Contains(string(req.Files["AGENTS.md"]), "Stage once") != (p.Write || p.Profile || p.Draft && p.SteamID != "") {
				t.Fatal("staging guidance does not match grants")
			}
			read := false
			_, err := req.OnCall(t.Context(), stagingRequest(name, "{}"), func(context.Context, string) ([]byte, error) {
				read = true
				return []byte("{}"), nil
			}, nil)
			if read != want || (err == nil) != want {
				t.Fatalf("unexpected dispatch %s for %+v: %v", name, p, err)
			}
		}
	}
}

func TestDraftStaging(t *testing.T) {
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
	s.stageSaves = true
	owner, _, err := s.accounts.Register(ctx, "Writer", "a secure test password")
	check(err)
	link, err := s.steam.ConnectDemo(ctx, owner.ID)
	check(err)
	token, err := s.keys.Issue(ctx, owner.ID, "drafts", agents.Permissions{Workspace: true, Profile: true, SteamID: link.ID, Draft: true, Read: true, Write: true})
	check(err)
	k, err := s.keys.Resolve(ctx, token)
	check(err)
	ctx = context.WithValue(ctx, agentContext{}, k)
	const profile = `{"display_name":"Garden","bio":"Tea","world_intro":"Private","theme":"sea","order":"recent"}`
	const shelf = `{"title":"Private shelf","app_ids":[4000000001]}`
	var req sandbox.Request
	var staged stagedCommand
	start := func() {
		staged = stagedCommand{}
		check(staged.bind(&req, &sourceTools{site: s, c: &agents.Copy{SteamID: k.SteamID}, k: k}, func(ctx context.Context) bool { return s.executionCurrent(ctx, k, false) }))
	}
	call := func(name, data, actual string) error {
		_, err := req.OnCall(ctx, stagingRequest(name, data), func(context.Context, string) ([]byte, error) { return []byte(actual), nil }, nil)
		return err
	}
	exit := 0
	result := sandbox.Result{State: "succeeded", ExitCode: &exit}
	finish := func() error { return s.finishStaged(ctx, k, &agents.Copy{}, staged, result, responseMap{}) }
	rejected := func() bool {
		err := finish()
		return err != nil && !errors.Is(err, agents.ErrDenied)
	}
	start()
	if call("profile draft", profile, "{}") == nil || call("profile draft", profile, profile) == nil || !rejected() {
		t.Fatal("accepted a changed file or retried after rejection")
	}
	for _, pair := range [][2]string{{"notes save", "profile draft"}, {"profile draft", "notes save"}, {"profile draft", "steam draft"}} {
		start()
		check(call(pair[0], profile, profile))
		if call(pair[1], profile, profile) == nil || !rejected() {
			t.Fatal("accepted two operations", pair)
		}
	}
	start()
	check(call("profile draft", profile, profile))
	result.Truncated = true
	if finish() == nil {
		t.Fatal("accepted a truncated command")
	}
	if _, err := s.community.ProfileDraft(ctx, owner.ID); !errors.Is(err, community.ErrNotFound) {
		t.Fatal("profile draft exists before successful completion", err)
	}
	if list, err := s.notes.List(ctx, owner.ID); err != nil || len(list) != 0 {
		t.Fatal("rejected selection saved a note", err)
	}
	start()
	check(call("profile draft", profile, profile))
	result.Truncated = false
	check(finish())
	if draft, err := s.community.ProfileDraft(ctx, owner.ID); err != nil || draft.DisplayName != "Garden" {
		t.Fatal("profile draft missing", err)
	}
	start()
	check(call("steam draft", shelf, shelf))
	check(finish())
	if draft, err := s.steam.Draft(ctx, owner.ID); err != nil || draft.Title != "Private shelf" || draft.Revision == "" {
		t.Fatal("showcase draft missing", err)
	}
	start()
	check(call("steam draft", shelf, shelf))
	check(s.steam.Revoke(ctx, owner.ID))
	_, err = s.steam.ConnectDemo(ctx, owner.ID)
	check(err)
	if !errors.Is(finish(), agents.ErrDenied) {
		t.Fatal("old Steam link could prepare a draft")
	}
	if draft, err := s.steam.Draft(ctx, owner.ID); err != nil || draft.Revision != "" {
		t.Fatal("a draft leaked into the new connection", err)
	}
	start()
	changed := strings.Replace(profile, "Garden", "Changed", 1)
	check(call("profile draft", changed, changed))
	check(s.keys.Update(ctx, owner.ID, k.ID, k.Revision, k.Permissions))
	if !errors.Is(finish(), agents.ErrDenied) {
		t.Fatal("old grant revision could prepare a draft")
	}
	if draft, err := s.community.ProfileDraft(ctx, owner.ID); err != nil || draft.DisplayName != "Garden" {
		t.Fatal("stale grant replaced the previous draft", err)
	}
}

func TestProfileDraftRequiresMCPFields(t *testing.T) {
	want := profileInput{Name: "Writer", Bio: "", Intro: "Summer", Theme: "sea", Order: "recent"}
	raw, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := decodeProfileDraft(raw); !ok || got != want {
		t.Fatalf("complete draft: %+v, accepted=%t", got, ok)
	}
	for _, invalid := range []string{`null`, `{}`, `{"bio":"partial"}`} {
		if _, ok := decodeProfileDraft([]byte(invalid)); ok {
			t.Fatalf("accepted %s", invalid)
		}
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	reject := func() {
		t.Helper()
		b, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := decodeProfileDraft(b); ok {
			t.Fatalf("accepted %s", b)
		}
	}
	for k, value := range fields {
		delete(fields, k)
		reject()
		fields[k] = nil
		reject()
		fields[k] = 1
		reject()
		fields[k] = value
	}
	fields["publish"] = "true"
	reject()
	delete(fields, "bio")
	reject()
}
