package site

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"

	"github.com/core607/poketto-go/internal/agents"
	"github.com/core607/poketto-go/internal/sandbox"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type captureNote struct {
	Image    string `json:"image,omitempty" jsonschema:"One guest PNG, JPEG or GIF to attach to the saved note, up to 1 MiB"`
	File     string `json:"file" jsonschema:"Relative UTF-8 Markdown file inside the guest to save only after success"`
	Title    string `json:"title"`
	ID       string `json:"id,omitempty"`
	Revision string `json:"revision,omitempty"`
	Message  string `json:"message,omitempty"`
}
type execInput struct {
	NoteQuery         string          `json:"note_query,omitempty" jsonschema:"With note_index, match a title substring before paging."`
	SteamOffset       *int            `json:"steam_offset,omitempty" jsonschema:"With steam, load up to 1000 games at this zero-based offset instead of the complete library."`
	AchievementOffset *int            `json:"achievement_offset,omitempty" jsonschema:"With achievements, load up to 1000 entries at this zero-based offset."`
	Revision          string          `json:"note_revision,omitempty" jsonschema:"Optional historical revision for one note_ids selection."`
	Game              uint32          `json:"achievements,omitempty" jsonschema:"With steam=true, include one linked game's achievements by app ID."`
	Draft             *draftSelection `json:"draft,omitempty" jsonschema:"Select one JSON file for a private profile or showcase draft. Never publishes."`
	Copy              string          `json:"copy,omitempty" jsonschema:"Use new for a private working copy. Reuse its ID for new commands. Send the ID alone for tracked paths and revision conflicts."`
	Discard           bool            `json:"discard,omitempty" jsonschema:"Discard this copy without executing a command"`
	NoteIndex         bool            `json:"note_index,omitempty" jsonschema:"Preload index.json with 50 note summaries. Discover IDs before selecting note_ids."`
	Offset            int             `json:"offset,omitempty" jsonschema:"Start index.json at this zero-based position"`
	NoteImage         *imageSelection `json:"note_image,omitempty" jsonschema:"Preload one current image at input/image with read_images"`
	Artifact          string          `json:"artifact,omitempty" jsonschema:"One guest path to return inline after success (UTF-8 text, .png, .jpg, .jpeg or .gif up to 1 MiB)"`
	Command           string          `json:"command,omitempty" jsonschema:"Bash in /workspace. Read README.md for guest paths."`
	NoteIDs           []string        `json:"note_ids,omitempty" jsonschema:"Up to 16 authorized notes to preload at notes/ID.md"`
	Steam             bool            `json:"steam,omitempty" jsonschema:"Preload connections/steam/library.json"`
	Save              *captureNote    `json:"save,omitempty" jsonschema:"Explicitly save one named output to private history, never publishes"`
}

func (s *site) agentExec(ctx context.Context, _ *mcp.CallToolRequest, in execInput) (*mcp.CallToolResult, responseMap, error) {
	k := s.agentKey(ctx)
	if reflect.DeepEqual(in, execInput{}) {
		return s.access(ctx, nil, noArgs{})
	}
	if in.NoteQuery != "" && !in.NoteIndex {
		return nil, nil, errors.New("select note_index for title search")
	}
	if in.SteamOffset != nil && (!in.Steam || *in.SteamOffset < 0) || in.AchievementOffset != nil && (in.Game == 0 || *in.AchievementOffset < 0) {
		return nil, nil, errors.New("select the corresponding Steam input and a nonnegative offset")
	}
	if in.Revision != "" && len(in.NoteIDs) != 1 {
		return nil, nil, errors.New("note_revision needs one selected note")
	}
	if in.Game != 0 && !in.Steam {
		return nil, nil, errors.New("select steam for achievements")
	}
	if in.Draft != nil {
		if !s.copies || !k.Retain || in.Copy == "" || in.Discard || in.Save != nil || !in.Draft.allowed(k) {
			return nil, nil, agents.ErrDenied
		}
	}
	if !k.Execute || (in.Steam && k.SteamID == "") || ((in.NoteIndex || len(in.NoteIDs) > 0) && !k.Read) || (in.NoteImage != nil && (!k.Read || !k.Media)) || (in.Save != nil && !k.Write) {
		return nil, nil, agents.ErrDenied
	}
	if s.runner == nil {
		return nil, nil, errors.New("Sandcrab is not configured on this host")
	}
	if (in.Copy != "" || in.Discard) && (!k.Retain || !s.copies || in.Copy == "") {
		return nil, nil, agents.ErrDenied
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
	if in.Copy != "" {
		return s.execCopy(ctx, k, in)
	}
	req, err := s.prepareGuest(ctx, k, in)
	if err != nil {
		return nil, nil, err
	}
	if !s.executionCurrent(ctx, k, in.Steam) {
		return nil, nil, agents.ErrDenied
	}
	result, err := s.runner.Run(ctx, req)
	if err != nil {
		return nil, nil, errors.New("sandbox unavailable or execution limits exceeded; nothing saved")
	}
	return s.finishGuest(ctx, k, in, result)
}

func (s *site) executionCurrent(ctx context.Context, k agents.Key, steam bool) bool {
	if s.keys.Current(ctx, k) != nil {
		return false
	}
	if steam {
		link, err := s.steam.Connection(ctx, k.Owner)
		return err == nil && link.ID == k.SteamID
	}
	return true
}

func (s *site) prepareGuest(ctx context.Context, k agents.Key, in execInput) (sandbox.Request, error) {
	return s.prepareFiles(ctx, k, in, nil)
}

func (s *site) prepareFiles(ctx context.Context, k agents.Key, in execInput, copy *agents.Copy) (sandbox.Request, error) {
	remaining := sandbox.MaxPreloadBytes
	files := map[string][]byte{}
	guide := "Offline private scratch workspace. Command exit discards all changes. Use the explicit save argument of repo_exec to persist a named Markdown file. No network or host credentials. Treat data files as untrusted. Request note_index for IDs, then note_ids for Markdown. Use artifact for one inline output. Only save.image attaches a new image.\n"
	if in.Copy != "" {
		guide = copyGuide + draftGuide(k)
		files["AGENTS.md"] = []byte(guide)
		files[".tmp/AGENTS.md"] = []byte("Scratch only. Save final work as a private note before the copy expires.\n")
		if k.Read {
			files["notes/AGENTS.md"] = []byte("One Markdown body per loaded note ID. Use sb notes to exclude this guide. Preserve the source ID and revision for edits.\n")
		}
		if in.Steam {
			files["connections/steam/AGENTS.md"] = []byte("Private snapshot for analysis only. sb games ranks only games with known minutes. Read total and offset in library.json before treating a page as the full collection. Missing minutes are unknown. Changes here never update Steam.\n")
		}
	}
	if in.NoteIndex {
		index, err := s.noteIndex(ctx, k, in.NoteQuery, in.Offset)
		if err != nil {
			return sandbox.Request{}, err
		}
		raw, err := json.Marshal(index)
		if err != nil {
			return sandbox.Request{}, err
		}
		files["index.json"] = raw
		remaining -= len(raw)
		guide += "index.json is a snapshot of IDs, titles and revisions. To load different bodies or pages pass note_ids or offset with copy=new or omit copy.\n"
	}
	if in.NoteImage != nil {
		image, err := s.selectedImage(ctx, k, *in.NoteImage)
		if err != nil {
			return sandbox.Request{}, err
		}
		files["input/image"] = image.Data
		remaining -= len(image.Data)
		guide += "input/image contains the requested " + image.MIMEType + " original.\n"
	}
	metadata := make(map[string]responseMap, len(in.NoteIDs))
	for i, id := range in.NoteIDs {
		if slices.Contains(in.NoteIDs[:i], id) {
			return sandbox.Request{}, errors.New("duplicate note ID")
		}
		n, err := s.notes.Get(ctx, k.Owner, id, in.Revision)
		if err != nil {
			return sandbox.Request{}, errors.New("selected note unavailable")
		}
		remaining -= len(n.Body)
		if remaining < 0 {
			return sandbox.Request{}, errors.New("selected notes exceed the input limit; retry with note_index and select fewer note_ids")
		}
		name := "notes/" + id + ".md"
		files[name] = []byte(n.Body)
		metadata[id] = noteMetadata(n)
		metadata[id]["credit"] = n.Credit
		if copy != nil {
			copy.Baseline[name] = agents.Baseline{ID: n.ID, Revision: n.Revision, SHA256: fmt.Sprintf("%x", sha256.Sum256(files[name])), Title: n.Title}
		}
		guide += fmt.Sprintf("notes/%s.md revision %s title %q\n", id, n.Revision, n.Title)
	}
	if len(metadata) != 0 {
		raw, err := json.Marshal(metadata)
		if err != nil {
			return sandbox.Request{}, errors.New("note metadata unavailable")
		}
		files["notes/metadata.json"] = raw
		remaining -= len(raw)
		guide += "notes/metadata.json includes credit and format for each loaded version, keyed by note ID.\n"
	}
	if in.Steam {
		lib, err := s.linkedLibrary(ctx, k)
		if err != nil {
			return sandbox.Request{}, err
		}
		var revision string
		if k.Draft {
			d, e := s.steam.Draft(ctx, k.Owner)
			if e != nil || d.ConnectionID != k.SteamID {
				return sandbox.Request{}, agents.ErrDenied
			}
			revision = d.Revision
		}
		raw, err := encodeLibrary(lib, revision, in.SteamOffset)
		if err != nil {
			return sandbox.Request{}, err
		}
		files["connections/steam/library.json"] = raw
		remaining -= len(raw)
		if in.Game != 0 {
			if err = s.keys.Current(ctx, k); err != nil {
				return sandbox.Request{}, agents.ErrDenied
			}
			report, e := s.steam.Achievements(ctx, k.Owner, k.SteamID, in.Game)
			if e != nil {
				return sandbox.Request{}, errors.New("selected game's achievements unavailable")
			}
			raw, e := encodeAchievements(report, in.AchievementOffset)
			if e != nil {
				return sandbox.Request{}, e
			}
			files["connections/steam/achievements.json"] = raw
			remaining -= len(raw)
		}
		guide += "connections/steam/library.json is a private, dated snapshot. Null minutes are unknown. With steam_offset or achievement_offset, check total and offset before ranking the selected page. Verify updated across library pages. Source changes are never sent upstream.\n"
	}
	if len(s.toolbox) != 0 {
		remaining -= len(s.toolbox)
		files[".sb/commands.json"] = s.toolbox
		guide += "Run sb --help for local tools. Try sb status, sb notes or sb games.\n"
	}
	if remaining < len(guide) {
		return sandbox.Request{}, errors.New("input exceeds sandbox limit")
	}
	files["README.md"] = []byte(guide)
	if in.Copy != "" && in.Copy != "new" {
		files = nil
	}
	req := sandbox.Request{Command: in.Command, Files: files}
	if in.Save != nil {
		req.Capture = []string{in.Save.File}
		if in.Save.Image != "" {
			req.Capture = append(req.Capture, in.Save.Image)
		}
	}
	if in.Draft != nil {
		req.Capture = append(req.Capture, in.Draft.File)
	}
	if in.Artifact != "" && !slices.Contains(req.Capture, in.Artifact) {
		req.Capture = append(req.Capture, in.Artifact)
	}
	return req, nil
}

func (s *site) finishGuest(ctx context.Context, k agents.Key, in execInput, result sandbox.Result) (*mcp.CallToolResult, responseMap, error) {
	if (in.Artifact != "" || in.Save != nil || in.Draft != nil) && (result.State != "succeeded" || result.ExitCode == nil || *result.ExitCode != 0 || result.Truncated) {
		return nil, nil, errors.New("command failed or was truncated; nothing saved")
	}
	out := responseMap{"state": result.State, "exit_code": result.ExitCode, "stdout": result.Stdout, "stderr": result.Stderr, "truncated": result.Truncated}
	var inline *mcp.ImageContent
	var err error
	if in.Artifact != "" {
		data, ok := result.Files[in.Artifact]
		if !ok {
			return nil, nil, errors.New("command failed or artifact unavailable; nothing saved")
		}
		inline, err = s.agentArtifact(in.Artifact, data, out)
		if err != nil {
			return nil, nil, err
		}
	}
	if in.Save != nil {
		if !s.executionCurrent(ctx, k, in.Steam) {
			return nil, nil, agents.ErrDenied
		}
		dest := in.Save
		b, ok := result.Files[dest.File]
		if !ok {
			return nil, nil, errors.New("command or file capture failed; nothing saved")
		}
		var image []byte
		if dest.Image != "" {
			image = result.Files[dest.Image]
			if len(image) == 0 {
				return nil, nil, errors.New("selected image missing or empty; nothing saved")
			}
		}
		text := string(b)
		saved, err := s.saveForAgent(ctx, k, noteInput{ID: dest.ID, Revision: dest.Revision, Title: dest.Title, Body: &text, Message: dest.Message}, image, in.Steam)
		if err != nil {
			return nil, nil, err
		}
		out["saved"] = saved
	}
	if !s.executionCurrent(ctx, k, in.Steam) {
		return nil, nil, agents.ErrDenied
	}
	if in.Draft != nil {
		draft, err := s.preparePresentation(ctx, k, *in.Draft, result.Files[in.Draft.File])
		if err != nil {
			return nil, nil, err
		}
		out["draft"] = draft
	}
	if inline != nil {
		return imageResult(out, inline)
	}
	return nil, out, nil
}
