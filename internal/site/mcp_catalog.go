package site

import (
	"context"
	"errors"
	"slices"

	"github.com/core607/poketto-go/internal/agents"
	"github.com/core607/poketto-go/internal/guestcmd"
	"github.com/core607/poketto-go/internal/sandbox"
	notehost "github.com/core607/poketto-go/internal/tools/notes/host"
	profilehost "github.com/core607/poketto-go/internal/tools/profile/host"
	steamhost "github.com/core607/poketto-go/internal/tools/steam/host"
	"github.com/core607/sandcrab/sdk/go/sb"
)

type workspaceCatalog struct {
	tools  []sb.Tool
	groups []sb.Group
	guide  string
}

// catalog is used by permission discovery, the shell manifest and host
// dispatch. Constructing it reads no private data and allocates no volume.
func (p *stagedCommand) catalog(src *sourceTools) workspaceCatalog {
	k := src.k
	if !k.Workspace || src.c == nil {
		return workspaceCatalog{}
	}
	if src.c.SteamID != k.SteamID {
		k.SteamID = ""
	}
	var c workspaceCatalog
	c.tools, c.groups = guestcmd.Tools(k.Read, k.SteamID != "")
	if !src.site.stageSaves {
		return c
	}
	c.tools = append(c.tools, src.tools()...)
	c.guide = draftGuide(k)
	before := len(c.tools)
	if k.Read && k.Write {
		c.tools = append(c.tools, notehost.Save(p.stageNotes))
		c.guide += saveGuide
	}
	if d := (draftSelection{Kind: "profile"}); d.allowed(k) {
		c.groups = append(c.groups, profilehost.Group())
		c.tools = append(c.tools, profilehost.Draft(p.stageDraft(d)))
	}
	if d := (draftSelection{Kind: "showcase"}); d.allowed(k) {
		c.tools = append(c.tools, steamhost.Draft(p.stageDraft(d)))
	}
	if len(c.tools) > before {
		c.guide += "Stage once, last. Only the final MCP receipt confirms a private save or draft.\n"
	}
	return c
}

func (p *stagedCommand) bind(req *sandbox.Request, src *sourceTools, current func(context.Context) bool) error {
	catalog := p.catalog(src)
	r, err := sb.NewWithGroups(catalog.groups, catalog.tools...)
	if err != nil {
		return err
	}
	if req.Files != nil {
		req.Files[".sb/commands.json"] = r.Manifest()
		req.Files["AGENTS.md"] = append(req.Files["AGENTS.md"], catalog.guide...)
	}
	if !slices.ContainsFunc(catalog.tools, func(t sb.Tool) bool { return t.Host }) {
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
