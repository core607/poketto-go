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
On conflict run sb inspect, then sb read ID for the latest text and revision. Merge input/note.md into
your draft and use sb save FILE --id ID --revision LATEST. Never overwrite an unseen edit.
`

type saveSelection struct {
	ID       string    `json:"id"`
	Revision string    `json:"revision"`
	Files    []sb.File `json:"files"`
	Title    string    `json:"title"`
	Message  string    `json:"message"`
	Image    sb.File   `json:"image"`
}

type stagedCommand struct {
	save     saveSelection
	draft    draftSelection
	data     []byte
	rejected error
}

const stagedReply = "{\"staged\":true,\"committed\":false}\n"

func (p *stagedCommand) saveTool() sb.Tool {
	return sb.Host(sb.Command{Name: "save", Description: "Stage Markdown for a single private commit after a successful command", Args: []sb.Arg{
		{Name: "files", Kind: "file", Positional: true, Required: true, Multiple: true, Description: "One to sixteen Markdown files, 1 MiB each and 4 MiB total"},
		{Name: "id", Kind: "str", Description: "With --revision, edit an existing note by ID after merging"},
		{Name: "revision", Kind: "str", Description: "Latest revision read for --id"},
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

// catalog is used by permission discovery, the shell manifest and host
// dispatch. Constructing it reads no private data and allocates no volume.
func (p *stagedCommand) catalog(src *sourceTools) ([]sb.Tool, string) {
	k := src.k
	if !k.Workspace || src.c == nil {
		return nil, ""
	}
	if src.c.SteamID != k.SteamID {
		k.SteamID = ""
	}
	tools := guestcmd.Tools(k.Read, k.SteamID != "")
	if !src.site.stageSaves {
		return tools, ""
	}
	tools = append(tools, src.tools()...)
	guide := draftGuide(k)
	if k.Read && k.Write {
		tools = append(tools, p.saveTool())
		guide += saveGuide
	}
	for _, kind := range []string{"profile", "showcase"} {
		d := draftSelection{Kind: kind}
		if d.allowed(k) {
			tools = append(tools, p.draftTool(d))
		}
	}
	if k.Read && k.Write || k.Profile || k.Draft && k.SteamID != "" {
		guide += "Stage once, last. Only the final MCP receipt confirms a private save or draft.\n"
	}
	return tools, guide
}

func (p *stagedCommand) bind(req *sandbox.Request, src *sourceTools, current func(context.Context) bool) error {
	tools, guide := p.catalog(src)
	r, err := sb.New(tools...)
	if err != nil {
		return err
	}
	if req.Files != nil {
		req.Files[".sb/commands.json"] = r.Manifest()
		req.Files["AGENTS.md"] = append(req.Files["AGENTS.md"], guide...)
	}
	if !slices.ContainsFunc(tools, func(t sb.Tool) bool { return t.Host }) {
		return nil
	}
	// The dispatcher delivers calls in sequence. Any rejection invalidates
	// the whole command, even if the guest ignores a failed call.
	req.OnCall = func(ctx context.Context, body []byte, read sb.ReadFile, deliver sandbox.DeliverFile) ([]byte, error) {
		switch {
		case !current(ctx):
			p.rejected = agents.ErrDenied
		case p.rejected != nil: // Preserve the first failure.
		case p.draft.Kind != "" || len(p.save.Files) != 0:
			p.rejected = errors.New("host call after staging; stage once, last. Nothing saved")
		}
		if p.rejected != nil {
			return nil, p.rejected
		}
		src.deliver = func(ctx context.Context, name string, b []byte) error {
			if !current(ctx) {
				return agents.ErrDenied
			}
			return deliver(ctx, name, b)
		}
		reply, err := r.Dispatch(ctx, body, read)
		if !current(ctx) {
			err = agents.ErrDenied
		}
		if err != nil {
			// Never expose SDK parse errors, storage details or guest paths.
			p.rejected = errors.New("host call failed; check sb --help, arguments and input files. Nothing saved")
			if errors.Is(err, agents.ErrDenied) {
				p.rejected = agents.ErrDenied
			}
			return nil, p.rejected
		}
		return reply, nil
	}
	return nil
}

func (s *site) finishStaged(ctx context.Context, k agents.Key, c *agents.Copy, p stagedCommand, result sandbox.Result, out responseMap) error {
	if p.rejected != nil {
		return p.rejected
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
	if (p.ID == "") != (p.Revision == "") || p.ID != "" && len(p.Files) != 1 {
		return errors.New("use --id and --revision together for a single file")
	}
	if len(p.Files) == 0 || len(p.Files) > 16 || len(p.Files) > 1 && (p.Title != "" || p.Image.Path != "") {
		return errors.New("title and image apply only to a single file")
	}
	names := map[string]bool{}
	total := len(p.Image.Bytes)
	for _, f := range p.Files {
		if f.Path == "README.md" || strings.HasPrefix(f.Path, "input/") || strings.HasPrefix(f.Path, ".sb/") || names[f.Path] || !strings.EqualFold(path.Ext(f.Path), ".md") || strings.EqualFold(path.Base(f.Path), "AGENTS.md") || strings.HasPrefix(f.Path, "connections/") || len(f.Bytes) > maxTransfer {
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
		if !k.Workspace || !k.Read || !k.Write || !s.executionCurrent(ctx, k, c.SteamID != "") {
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
		if !exists {
			count++
			if count > 256 {
				return nil, errors.New("workspace path limit reached")
			}
		}
		if p.ID != "" {
			if exists && base.ID != p.ID {
				return nil, errors.New("tracked path belongs to another note")
			}
			base.ID, base.Revision = p.ID, p.Revision
		}
		if strings.HasPrefix(f.Path, "notes/") && f.Path != "notes/"+base.ID+".md" {
			return nil, errors.New("use a new path outside notes/ or provide the matching --id and --revision")
		}
		if base.ID != "" {
			current, err := s.notes.Get(ctx, k.Owner, base.ID, "")
			if err != nil || current.Revision != base.Revision {
				return nil, errors.New("private note changed; run sb inspect and sb read ID before merging")
			}
			n = current
		} else {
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
		return nil, errors.New("private note changed; no drafts saved. Run sb inspect")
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
