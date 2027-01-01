package site

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/core607/poketto-go/internal/agents"
	"github.com/core607/poketto-go/internal/sandbox"
)

func TestWorkspaceCatalog(t *testing.T) {
	for _, tc := range []struct {
		name   string
		bridge bool
		grant  agents.Permissions
		link   string
		host   bool
		want   []string
	}{
		{"scratch", true, agents.Permissions{}, "", false, []string{"status"}},
		{"offline notes", false, agents.Permissions{Read: true, Write: true, Media: true}, "", false, []string{"notes list", "status"}},
		{"offline steam", false, agents.Permissions{SteamID: "link", Draft: true}, "link", false, []string{"status", "steam games"}},
		{"linked", true, agents.Permissions{SteamID: "link"}, "link", true, []string{"status", "steam achievements", "steam games", "steam library"}},
		{"disconnected", true, agents.Permissions{SteamID: "link", Draft: true}, "", false, []string{"status"}},
		{"read only", true, agents.Permissions{Read: true}, "", true, []string{"notes index", "notes inspect", "notes list", "notes read", "status"}},
		{"write", true, agents.Permissions{Read: true, Write: true}, "", true, []string{"notes index", "notes inspect", "notes list", "notes read", "notes save", "status"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := site{copies: true, stageSaves: tc.bridge}
			k := agents.Key{ID: "test-connection", Permissions: tc.grant}
			k.Workspace = true
			c := agents.Copy{SteamID: tc.link}
			files, err := s.workspaceFiles(t.Context(), k, &c, false)
			if err != nil {
				t.Fatal(err)
			}
			req := sandbox.Request{Files: files}
			var staged stagedCommand
			if err := staged.bind(&req, &sourceTools{site: &s, c: &c, k: k}, func(context.Context) bool { return true }); err != nil {
				t.Fatal(err)
			}
			var manifest struct {
				Commands []struct{ Name string }
				Groups   []struct{ Name, Description string }
			}
			if err := json.Unmarshal(files[".sb/commands.json"], &manifest); err != nil {
				t.Fatal(err)
			}
			groups := map[string]string{}
			for _, g := range manifest.Groups {
				groups[g.Name] = g.Description
			}
			for _, name := range tc.want {
				if prefix, _, ok := strings.Cut(name, " "); ok && groups[prefix] == "" {
					t.Fatalf("missing help for %s", prefix)
				}
			}
			if len(tc.want) == 1 && len(groups) != 0 {
				t.Fatal("scratch exposed a group")
			}
			var names []string
			for _, tool := range manifest.Commands {
				names = append(names, tool.Name)
			}
			slices.Sort(names)
			if !slices.Equal(names, tc.want) || (req.OnCall != nil) != tc.host {
				t.Fatalf("commands=%v host=%t", names, req.OnCall != nil)
			}
			guide := string(files["AGENTS.md"])
			if strings.Contains(guide, "Stage once") != slices.Contains(names, "notes save") || (files["notes/AGENTS.md"] != nil) != k.Read {
				t.Fatal("guide does not match active tools")
			}
			if k.SteamID == "" {
				grants := s.grants(t.Context(), k)
				if !slices.Equal(grants["commands"].([]string), names) || grants["host_calls"] != tc.host || grants["sb_save"] != slices.Contains(names, "notes save") {
					t.Fatal(grants)
				}
			}
		})
	}
}
