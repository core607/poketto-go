package site

import (
	"bytes"
	"context"
	"errors"
	"path"
	"slices"
	"strings"

	"github.com/core607/poketto-go/internal/agents"
	"github.com/core607/poketto-go/internal/guestcmd"
	"github.com/core607/poketto-go/internal/notes"
	"github.com/core607/poketto-go/internal/sandbox"
	"github.com/core607/sandcrab/sdk/go/sb"
)

const saveGuide = `Use sb save --help for a private batch of Markdown files. Each new path creates a note.
For loaded or previously saved paths use the original path to edit the same note.
Select exactly one batch per command. Use either sb save or repo_exec save, never both.
A staged reply only confirms file selection. Check the final MCP saved receipt for commit IDs.
On conflict send only the copy ID to repo_exec. Read the latest note with note_ids and no copy.
Merge it into your draft, then use repo_exec save with file, title, id and that latest revision on this copy.
`

type saveSelection struct {
	Files   []sb.File `json:"files"`
	Title   string    `json:"title"`
	Message string    `json:"message"`
	Image   sb.File   `json:"image"`
}

type stagedCommand struct {
	save     saveSelection
	draft    draftSelection
	data     []byte
	rejected bool
}

const stagedReply = "{\"staged\":true,\"committed\":false}\n"

func (p *stagedCommand) saveTool() sb.Tool {
	return sb.Host(sb.Command{Name: "save", Description: "Stage Markdown for a single private commit after a successful command", Args: []sb.Arg{
		{Name: "files", Kind: "file", Positional: true, Required: true, Multiple: true, Description: "One to sixteen Markdown files, 1 MiB each and 4 MiB total"},
		{Name: "title", Kind: "str", Description: "Title for a single note. Defaults to existing title or filename"},
		{Name: "message", Kind: "str", Description: "One-line reason for the commit"},
		{Name: "image", Kind: "file", Description: "Optional PNG, JPEG or GIF attachment for a single note"},
	}}, func(_ context.Context, in saveSelection) ([]byte, error) {
		if err := in.validate(); err != nil {
			return nil, err
		}
		p.save = in
		return []byte(stagedReply), nil
	})
}

func (p *stagedCommand) bind(req *sandbox.Request, k agents.Key, current func(context.Context) bool) error {
	var tools []sb.Tool
	var guide string
	if k.Read && k.Write {
		tools = append(tools, p.saveTool())
		guide += saveGuide
	}
	for _, kind := range []string{"profile", "showcase"} {
		d := draftSelection{Kind: kind}
		if d.allowed(k) {
			tools = append(tools, p.draftTool(d))
			guide += "Use sb draft " + kind + " FILE to stage a private JSON draft for review.\n"
		}
	}
	if len(tools) == 0 {
		return nil
	}
	r, err := guestcmd.Registry(tools...)
	if err != nil {
		return err
	}
	if req.Files != nil {
		req.Files[".sb/commands.json"] = r.Manifest()
		req.Files["AGENTS.md"] = append(req.Files["AGENTS.md"], guide+"Stage only once per command. Check the final MCP receipt after the command succeeds.\n"...)
	}
	// The dispatcher delivers calls in sequence. Any rejection invalidates
	// the whole command, even if the guest ignores a failed call.
	req.OnCall = func(ctx context.Context, body []byte, read sb.ReadFile) ([]byte, error) {
		if p.rejected || p.draft.Kind != "" || len(p.save.Files) != 0 || !current(ctx) {
			p.rejected = true
			return nil, agents.ErrDenied
		}
		reply, err := r.Dispatch(ctx, body, read)
		p.rejected = err != nil
		return reply, err
	}
	return nil
}

func (s *site) finishStaged(ctx context.Context, k agents.Key, c *agents.Copy, p stagedCommand, result sandbox.Result, out responseMap) error {
	if p.rejected {
		return agents.ErrDenied
	}
	if p.draft.Kind == "" && len(p.save.Files) == 0 {
		return nil
	}
	if result.State != "succeeded" || result.ExitCode == nil || *result.ExitCode != 0 || result.Truncated {
		return errors.New("command failed after staging; no drafts saved")
	}
	var err error
	if p.draft.Kind != "" {
		out["draft"], err = s.preparePresentation(ctx, k, p.draft, p.data)
	} else {
		out["saved"], err = s.commitSelection(ctx, k, c, p.save)
	}
	return err
}

func (p saveSelection) validate() error {
	if len(p.Files) == 0 || len(p.Files) > 16 || len(p.Files) > 1 && (p.Title != "" || p.Image.Path != "") {
		return errors.New("title and image apply only to a single file")
	}
	names := map[string]bool{}
	total := len(p.Image.Bytes)
	for _, f := range p.Files {
		if names[f.Path] || !strings.EqualFold(path.Ext(f.Path), ".md") || strings.EqualFold(path.Base(f.Path), "AGENTS.md") || strings.HasPrefix(f.Path, "connections/") || len(f.Bytes) > maxTransfer {
			return errors.New("select distinct Markdown drafts up to 1 MiB")
		}
		names[f.Path] = true
		total += len(f.Bytes)
	}
	if total > 4<<20 || len(p.Image.Bytes) > maxTransfer || p.Image.Path != "" && len(p.Image.Bytes) == 0 {
		return errors.New("save size limit exceeded")
	}
	return nil
}

func (s *site) commitSelection(ctx context.Context, k agents.Key, c *agents.Copy, p saveSelection) ([]responseMap, error) {
	if err := p.validate(); err != nil {
		return nil, err
	}
	authorize := func() error {
		if !k.Execute || !k.Retain || !k.Read || !k.Write || !s.executionCurrent(ctx, k, c.SteamID != "") {
			return agents.ErrDenied
		}
		return nil
	}
	if err := authorize(); err != nil {
		return nil, err
	}
	drafts := make([]notes.Note, len(p.Files))
	count := len(c.Baseline)
	for i, f := range p.Files {
		var n notes.Note
		base, exists := c.Baseline[f.Path]
		if exists {
			current, err := s.notes.Get(ctx, k.Owner, base.ID, "")
			if err != nil || current.Revision != base.Revision {
				return nil, errors.New("private note changed; send only the copy ID for conflicts, then read the latest note with note_ids and no copy")
			}
			n = current
		} else {
			count++
			if count > 256 {
				return nil, errors.New("working copy path limit reached")
			}
			n.Title = strings.TrimSuffix(path.Base(f.Path), path.Ext(f.Path))
		}
		if p.Title != "" {
			n.Title = p.Title
		}
		n.Body = string(f.Bytes)
		if err := notes.ValidateDraft(n, p.Message); err != nil {
			return nil, errors.New("invalid title, Markdown or message")
		}
		drafts[i] = n
	}
	if p.Image.Path != "" {
		if len(drafts[0].Attachments) >= notes.MaxAttachments {
			return nil, errors.New("note attachment limit reached")
		}
		select {
		case s.uploads <- struct{}{}:
			defer func() { <-s.uploads }()
		default:
			return nil, errors.New("image processing busy")
		}
		id, err := s.media.Put(k.Owner, bytes.NewReader(p.Image.Bytes))
		if err != nil {
			return nil, errors.New("use a valid PNG, JPEG or GIF")
		}
		if !slices.Contains(drafts[0].Attachments, id) {
			drafts[0].Attachments = append(drafts[0].Attachments, id)
		}
	}
	saved, err := s.notes.SaveBatch(ctx, k.Owner, drafts, p.Message, authorize)
	if errors.Is(err, agents.ErrDenied) {
		return nil, err
	}
	if errors.Is(err, notes.ErrConflict) {
		return nil, errors.New("private note changed; no drafts saved. Send only the copy ID for conflicts")
	}
	if err != nil {
		return nil, errSaveUnconfirmed
	}
	out := make([]responseMap, 0, len(saved))
	for i, n := range saved {
		f := p.Files[i]
		c.Baseline[f.Path] = agents.Baseline{ID: n.ID, Revision: n.Revision, SHA256: f.SHA256, Title: n.Title}
		out = append(out, responseMap{"id": n.ID, "revision": n.Revision, "file": f.Path, "path": "/notes/" + n.ID})
	}
	return out, nil
}
