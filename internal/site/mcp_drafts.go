package site

import (
	"context"
	"encoding/json/v2"
	"errors"

	"github.com/core607/poketto-go/internal/agents"
	"github.com/core607/sandcrab/sdk/go/sb"
)

type draftSelection struct {
	Kind string `json:"kind" jsonschema:"profile or showcase"`
	File string `json:"file" jsonschema:"Relative JSON file in this working copy"`
}

func (d draftSelection) allowed(k agents.Key) bool {
	return d.Kind == "profile" && k.Profile || d.Kind == "showcase" && k.Draft && k.SteamID != ""
}

func (p *stagedCommand) draftTool(d draftSelection) sb.Tool {
	type input struct {
		File sb.File `json:"file"`
	}
	return sb.Host(sb.Command{Name: "draft " + d.Kind, Description: "Stage a private draft for owner review. Never publishes.", Args: []sb.Arg{
		{Name: "file", Kind: "file", Positional: true, Required: true, Description: "JSON up to 32 KiB. See AGENTS.md for fields."},
	}}, func(_ context.Context, in input) ([]byte, error) {
		if len(in.File.Bytes) == 0 || len(in.File.Bytes) > 32<<10 {
			return nil, errors.New("select a JSON draft up to 32 KiB")
		}
		d.File = in.File.Path
		p.draft, p.data = d, in.File.Bytes
		return []byte(stagedReply), nil
	})
}

func draftGuide(k agents.Key) string {
	var guide string
	if k.Profile {
		guide += `For a profile draft use repo_exec draft={"kind":"profile","file":"profile.json"}.
Supply display_name, bio, world_intro, theme (sea, print, tools, night, fern or peach), and order (recent, games or writing).
`
	}
	if k.SteamID != "" {
		guide += `Request steam=true on a new copy for connections/steam/library.json. Use achievements=APP_ID alongside steam for achievements.json.
`
	}
	if k.Draft && k.SteamID != "" {
		guide += `For a showcase draft use repo_exec draft={"kind":"showcase","file":"showcase.json"}.
Supply title, description, 1-12 app_ids from your library, and optional reviews (app_id, review). To replace an existing draft pass draft_revision from the library. Include show_playtime only when asked.
`
	}
	return guide
}

// File input bypasses MCP schema validation. All five strings must be present,
// including those the caller intentionally clears with an empty string.
func decodeProfileDraft(data []byte) (profileInput, bool) {
	var fields map[string]*string
	var profile profileInput
	required := map[string]*string{
		"display_name": &profile.Name, "bio": &profile.Bio, "world_intro": &profile.Intro,
		"theme": &profile.Theme, "order": &profile.Order,
	}
	if json.Unmarshal(data, &fields) != nil || len(fields) != len(required) {
		return profileInput{}, false
	}
	for key, dst := range required {
		if fields[key] == nil {
			return profileInput{}, false
		}
		*dst = *fields[key]
	}
	return profile, true
}

func (s *site) preparePresentation(ctx context.Context, k agents.Key, d draftSelection, data []byte) (responseMap, error) {
	if !d.allowed(k) || !k.Execute || !k.Retain || !s.executionCurrent(ctx, k, d.Kind == "showcase") {
		return nil, agents.ErrDenied
	}
	invalid := errors.New("check draft JSON and AGENTS.md, maximum 32 KiB")
	if len(data) > 32<<10 || len(data) == 0 {
		return nil, invalid
	}
	if d.Kind == "profile" {
		profile, ok := decodeProfileDraft(data)
		if !ok {
			return nil, invalid
		}
		_, out, err := s.agentProfile(ctx, nil, profile)
		return out, err
	}
	var selection showcaseInput
	if json.Unmarshal(data, &selection, json.RejectUnknownMembers(true)) != nil || selection.Action != "" || selection.AppID != 0 || selection.Offset != 0 {
		return nil, invalid
	}
	selection.Action = "prepare"
	_, out, err := s.agentShowcase(ctx, nil, selection)
	return out, err
}
