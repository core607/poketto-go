package site

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/core607/poketto-go/internal/agents"
	"github.com/core607/poketto-go/internal/community"
	"github.com/core607/poketto-go/internal/notes"
	"github.com/core607/poketto-go/internal/sandbox"
	"github.com/core607/poketto-go/internal/steam"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type responseMap = map[string]any
type noArgs struct{}

// Resolve the active grant after the SDK has read and decoded the request.
// The owner may have revoked access while a client streamed its request body.
func (s *site) agentKey(ctx context.Context) agents.Key {
	k, ok := ctx.Value(agentContext{}).(agents.Key)
	if !ok || s.keys.Current(ctx, k) != nil {
		return agents.Key{}
	}
	return k
}

func (s *site) access(ctx context.Context, _ *mcp.CallToolRequest, _ noArgs) (*mcp.CallToolResult, responseMap, error) {
	k := s.agentKey(ctx)
	if k.ID == "" {
		return nil, nil, agents.ErrDenied
	}
	_, err := s.linkedLibrary(ctx, k)
	return nil, responseMap{
		"profile_draft": k.Profile, "read_notes": k.Read, "write_notes": k.Write, "execute": k.Execute && s.runner != nil, "sb": k.Execute && s.runner != nil && len(s.toolbox) > 0,
		"steam": err == nil, "prepare_showcase": err == nil && k.Draft,
		"settings": "/agents", "link_steam": "/steam", "expires": k.Expires.UTC(),
	}, nil
}

type noteInput struct {
	Action   string  `json:"action" jsonschema:"list, read or save"`
	ID       string  `json:"id,omitempty" jsonschema:"Existing note ID. Omit for new notes."`
	Revision string  `json:"revision,omitempty" jsonschema:"Exact current revision required when editing a note."`
	Title    string  `json:"title,omitempty"`
	Body     *string `json:"body,omitempty" jsonschema:"Full Markdown text. Required on save."`
	Message  string  `json:"message,omitempty" jsonschema:"Optional one-line reason for saving."`
	Offset   int     `json:"offset,omitempty"`
}

func window(n, offset int) (int, error) {
	if offset < 0 || offset > n {
		return 0, errors.New("invalid offset")
	}
	return min(n, offset+50), nil
}

func (s *site) agentNotes(ctx context.Context, _ *mcp.CallToolRequest, in noteInput) (*mcp.CallToolResult, responseMap, error) {
	k := s.agentKey(ctx)
	if !k.Read {
		return nil, nil, agents.ErrDenied
	}
	switch in.Action {
	case "list":
		list, err := s.notes.List(ctx, k.Owner)
		if err != nil {
			return nil, nil, errors.New("could not read notebook")
		}
		end, err := window(len(list), in.Offset)
		if err != nil {
			return nil, nil, err
		}
		items := make([]responseMap, 0, end-in.Offset)
		for _, n := range list[in.Offset:end] {
			items = append(items, responseMap{"id": n.ID, "title": n.Title, "revision": n.Revision, "updated": n.UpdatedAt})
		}
		return nil, responseMap{"notes": items, "total": len(list)}, nil
	case "read":
		n, err := s.notes.Get(ctx, k.Owner, in.ID, in.Revision)
		if err != nil {
			return nil, nil, errors.New("note or version unavailable")
		}
		return nil, responseMap{"id": n.ID, "title": n.Title, "revision": n.Revision, "body": n.Body, "credit": n.Credit, "images": len(n.Attachments)}, nil
	case "save":
		if in.Body == nil {
			return nil, nil, errors.New("a full body is required")
		}
		out, err := s.saveForAgent(ctx, k, in)
		return nil, out, err
	default:
		return nil, nil, errors.New("expected list, read or save")
	}
}

func (s *site) saveForAgent(ctx context.Context, k agents.Key, in noteInput) (responseMap, error) {
	if !k.Read || !k.Write || s.keys.Current(ctx, k) != nil {
		return nil, agents.ErrDenied
	}
	n := notes.Note{ID: in.ID, Revision: in.Revision, Title: in.Title, Body: *in.Body}
	if n.ID != "" {
		current, err := s.notes.Get(ctx, k.Owner, n.ID, "")
		if err != nil {
			return nil, errors.New("note unavailable")
		}
		if n.Revision != current.Revision {
			return nil, errors.New("note changed: read it again before saving")
		}
		n.Attachments = current.Attachments
		n.Credit = current.Credit
	}
	saved, err := s.notes.Save(ctx, k.Owner, n, in.Message)
	if errors.Is(err, notes.ErrConflict) {
		return nil, errors.New("note changed: read it again before saving")
	}
	if errors.Is(err, notes.ErrInvalid) {
		return nil, errors.New("check note ID, revision, title, body and message")
	}
	if err != nil {
		return nil, errors.New("save outcome unknown: check the notebook before retrying")
	}
	return responseMap{"id": saved.ID, "revision": saved.Revision, "path": "/notes/" + saved.ID}, nil
}

type gameInfo struct {
	ID             uint32 `json:"app_id"`
	Name           string `json:"name"`
	Playtime       *int   `json:"playtime_minutes"`
	Recent         *int   `json:"recent_minutes"`
	Owned          bool   `json:"in_library"`
	RecentlyPlayed bool   `json:"recently_played"`
}
type library struct {
	Demo     bool         `json:"demo"`
	Updated  time.Time    `json:"updated"`
	Coverage steam.Status `json:"library_status"`
	Recent   steam.Status `json:"recent_status"`
	Games    []gameInfo   `json:"games"`
	Total    int          `json:"total"`
}

func (s *site) linkedLibrary(ctx context.Context, k agents.Key) (library, error) {
	if k.SteamID == "" {
		return library{}, agents.ErrDenied
	}
	c, err := s.steam.Connection(ctx, k.Owner)
	if err != nil || c.ID != k.SteamID {
		return library{}, agents.ErrDenied
	}
	lib := library{c.Demo, c.UpdatedAt, c.Library, c.Recent, make([]gameInfo, 0, len(c.Games)), len(c.Games)}
	for _, g := range c.Games {
		lib.Games = append(lib.Games, gameInfo{g.AppID, g.Name, g.PlaytimeMinutes, g.RecentMinutes, g.InLibrary, g.RecentlyPlayed})
	}
	return lib, nil
}

type showcaseInput struct {
	AppID    uint32   `json:"app_id,omitempty" jsonschema:"One linked game for achievements"`
	Action   string   `json:"action" jsonschema:"library, achievements or prepare"`
	Offset   int      `json:"offset,omitempty" jsonschema:"Zero-based position in the library, 50 per page"`
	AppIDs   []uint32 `json:"app_ids,omitempty" jsonschema:"Ordered game IDs chosen from the linked library for prepare"`
	Playtime bool     `json:"show_playtime,omitempty" jsonschema:"Include playtime in the proposed showcase only on request"`
}

func (s *site) agentShowcase(ctx context.Context, _ *mcp.CallToolRequest, in showcaseInput) (*mcp.CallToolResult, responseMap, error) {
	k := s.agentKey(ctx)
	lib, err := s.linkedLibrary(ctx, k)
	if err != nil {
		return nil, nil, err
	}
	switch in.Action {
	case "library":
		end, err := window(lib.Total, in.Offset)
		if err != nil {
			return nil, nil, err
		}
		lib.Games = lib.Games[in.Offset:end]
		return nil, responseMap{"library": lib, "hint": "Null playtime is unknown. Membership does not establish purchase."}, nil
	case "achievements":
		report, err := s.steam.Achievements(ctx, k.Owner, k.SteamID, in.AppID)
		if err != nil {
			return nil, nil, errors.New("achievement request unavailable: check the game, permissions or provider limit")
		}
		if s.keys.Current(ctx, k) != nil {
			return nil, nil, agents.ErrDenied
		}
		end, err := window(len(report.Items), in.Offset)
		if err != nil {
			return nil, nil, err
		}
		return nil, responseMap{"demo": lib.Demo, "status": report.Status, "app_id": report.AppID, "items": report.Items[in.Offset:end], "total": len(report.Items)}, nil
	case "prepare":
		if !k.Draft || s.keys.Current(ctx, k) != nil {
			return nil, nil, agents.ErrDenied
		}
		if len(in.AppIDs) == 0 {
			return nil, nil, errors.New("select at least one game")
		}
		d, err := s.steam.SaveDraft(ctx, k.Owner, steam.ShowcaseDraft{ConnectionID: k.SteamID, AppIDs: in.AppIDs, ShowPlaytime: in.Playtime})
		if err != nil {
			return nil, nil, errors.New("check the connection and selected games")
		}
		return nil, responseMap{"app_ids": d.AppIDs, "published": false, "review": "/steam/preview", "demo": lib.Demo}, nil
	default:
		return nil, nil, errors.New("expected library, achievements or prepare")
	}
}

type captureNote struct {
	File     string `json:"file" jsonschema:"Relative UTF-8 Markdown file inside the guest to save only after success"`
	Title    string `json:"title"`
	ID       string `json:"id,omitempty"`
	Revision string `json:"revision,omitempty"`
	Message  string `json:"message,omitempty"`
}
type execInput struct {
	Command string       `json:"command" jsonschema:"Bash in /workspace. Read README.md for guest paths."`
	NoteIDs []string     `json:"note_ids,omitempty" jsonschema:"Up to 16 authorized notes to preload at notes/ID.md"`
	Steam   bool         `json:"steam,omitempty" jsonschema:"Preload connections/steam/library.json"`
	Save    *captureNote `json:"save,omitempty" jsonschema:"Explicitly save one named output to private history, otherwise discard all changes"`
}

func (s *site) agentExec(ctx context.Context, _ *mcp.CallToolRequest, in execInput) (*mcp.CallToolResult, responseMap, error) {
	k := s.agentKey(ctx)
	if !k.Execute || (in.Steam && k.SteamID == "") || (len(in.NoteIDs) > 0 && !k.Read) || (in.Save != nil && !k.Write) {
		return nil, nil, agents.ErrDenied
	}
	if s.runner == nil {
		return nil, nil, errors.New("Sandcrab is not configured on this host")
	}
	if len(in.NoteIDs) > 16 {
		return nil, nil, errors.New("select at most 16 notes")
	}
	select {
	case s.executions <- struct{}{}:
		defer func() { <-s.executions }()
	default:
		return nil, nil, sandbox.ErrBusy
	}
	remaining := sandbox.MaxPreloadBytes - len(s.toolbox) - len(workspaceTools)
	files := map[string][]byte{}
	guide := "Offline private scratch workspace. Command exit discards all changes. Use the explicit save argument of repo_exec to persist a named Markdown file. No network or host credentials.\n"
	for i, id := range in.NoteIDs {
		if slices.Contains(in.NoteIDs[:i], id) {
			return nil, nil, errors.New("duplicate note ID")
		}
		n, err := s.notes.Get(ctx, k.Owner, id, "")
		if err != nil {
			return nil, nil, errors.New("selected note unavailable")
		}
		remaining -= len(n.Body)
		if remaining < 0 {
			return nil, nil, errors.New("selected notes exceed sandbox limit")
		}
		files["notes/"+id+".md"] = []byte(n.Body)
		guide += fmt.Sprintf("notes/%s.md revision %s title %q\n", id, n.Revision, n.Title)
	}
	if in.Steam {
		lib, err := s.linkedLibrary(ctx, k)
		if err != nil {
			return nil, nil, err
		}
		files["connections/steam/library.json"], err = json.Marshal(lib)
		if err != nil {
			return nil, nil, errors.New("library unavailable")
		}
		remaining -= len(files["connections/steam/library.json"])
		guide += "connections/steam/library.json is a private, dated snapshot. Null minutes are unknown. Source changes are never sent upstream.\n"
	}
	if len(s.toolbox) != 0 {
		files["toolbox/sb.py"] = s.toolbox
		files["toolbox/tools/workspace.py"] = workspaceTools
		guide += "Run sb --help for local tools. Try sb notes or sb games.\n"
		in.Command = "sb() { SANDCRAB_TOOLBOX_GUEST=1 python3 /workspace/toolbox/sb.py \"$@\"; }\n" + in.Command
	}
	if remaining < len(guide) {
		return nil, nil, errors.New("input exceeds sandbox limit")
	}
	files["README.md"] = []byte(guide)
	req := sandbox.Request{Command: in.Command, Files: files}
	if in.Save != nil {
		req.Capture = []string{in.Save.File}
	}
	if s.keys.Current(ctx, k) != nil {
		return nil, nil, agents.ErrDenied
	}
	if in.Steam {
		if _, err := s.linkedLibrary(ctx, k); err != nil {
			return nil, nil, agents.ErrDenied
		}
	}
	result, err := s.runner.Run(ctx, req)
	if err != nil {
		return nil, nil, errors.New("sandbox unavailable or execution limits exceeded; nothing saved")
	}
	if s.keys.Current(ctx, k) != nil {
		return nil, nil, agents.ErrDenied
	}
	if in.Steam {
		if _, err := s.linkedLibrary(ctx, k); err != nil {
			return nil, nil, agents.ErrDenied
		}
	}
	out := responseMap{"state": result.State, "exit_code": result.ExitCode, "stdout": result.Stdout, "stderr": result.Stderr, "truncated": result.Truncated}
	if in.Save != nil {
		dest := in.Save
		b, ok := result.Files[dest.File]
		if !ok || result.ExitCode == nil || *result.ExitCode != 0 {
			return nil, nil, errors.New("command or file capture failed; nothing saved")
		}
		text := string(b)
		saved, err := s.saveForAgent(ctx, k, noteInput{ID: dest.ID, Revision: dest.Revision, Title: dest.Title, Body: &text, Message: dest.Message})
		if err != nil {
			return nil, nil, err
		}
		out["saved"] = saved
	}
	return nil, out, nil
}

type profileInput struct {
	Name  string `json:"display_name"`
	Bio   string `json:"bio"`
	Intro string `json:"world_intro"`
	Theme string `json:"theme" jsonschema:"fern, peach or night"`
	Order string `json:"order" jsonschema:"recent, games or writing"`
}

func (s *site) agentProfile(ctx context.Context, _ *mcp.CallToolRequest, in profileInput) (*mcp.CallToolResult, responseMap, error) {
	k := s.agentKey(ctx)
	if !k.Profile {
		return nil, nil, agents.ErrDenied
	}
	err := s.community.SaveProfileDraft(ctx, k.Owner, community.ProfileSettings{
		DisplayName: in.Name, Bio: in.Bio, WorldEnabled: true, WorldIntro: in.Intro, WorldTheme: in.Theme, WorldOrder: in.Order})
	if err != nil {
		return nil, nil, errors.New("could not prepare profile: check lengths, theme and order")
	}
	return nil, responseMap{"published": false, "review": "/profile?draft=1"}, nil
}
