package site

import (
	"context"
	"encoding/json"
	"errors"
	"math"

	"github.com/core607/poketto-go/internal/agents"
	"github.com/core607/poketto-go/internal/sandbox"
	notehost "github.com/core607/poketto-go/internal/tools/notes/host"
	steamhost "github.com/core607/poketto-go/internal/tools/steam/host"
	"github.com/core607/sandcrab/sdk/go/sb"
)

type sourceTools struct {
	site    *site
	k       agents.Key
	c       *agents.Copy
	deliver sandbox.DeliverFile
}

func (s *site) libraryBytes(ctx context.Context, k agents.Key, offset *int) ([]byte, error) {
	lib, err := s.linkedLibrary(ctx, k)
	if err != nil {
		return nil, err
	}
	var revision string
	if k.Draft {
		d, err := s.steam.Draft(ctx, k.Owner)
		if err != nil || d.ConnectionID != k.SteamID {
			return nil, agents.ErrDenied
		}
		revision = d.Revision
	}
	raw, err := encodeLibrary(lib, revision, offset)
	if err != nil && offset == nil {
		return encodeLibrary(lib, revision, new(0))
	}
	return raw, err
}

// A host call returns a small receipt, never the contents of the delivered file.
func (p *sourceTools) send(ctx context.Context, file string, data []byte, meta responseMap) ([]byte, error) {
	if p.deliver == nil || len(data) > sandbox.MaxFileBytes {
		return nil, errors.New("workspace delivery unavailable or too large")
	}
	meta["file"], meta["bytes"] = file, len(data)
	reply, err := json.Marshal(meta)
	if err != nil || len(reply) > 65536 {
		return nil, errors.New("invalid source receipt")
	}
	if err := p.deliver(ctx, file, data); err != nil {
		return nil, err
	}
	return reply, nil
}

func (p *sourceTools) tools() []sb.Tool {
	k := p.k
	if !k.Workspace || p.c == nil {
		return nil
	}
	var tools []sb.Tool
	if k.Read {
		tools = append(tools, notehost.Sources(p, k.Media)...)
	}
	if k.SteamID != "" && k.SteamID == p.c.SteamID {
		tools = append(tools, steamhost.Sources(p)...)
	}
	return tools
}

func (p *sourceTools) Index(ctx context.Context, a notehost.Search) ([]byte, error) {
	s, k := p.site, p.k
	index, err := s.noteIndex(ctx, k, a.Query, a.Offset)
	if err != nil {
		return nil, err
	}
	return p.sendJSON(ctx, "index.json", index)
}

func (p *sourceTools) Read(ctx context.Context, a notehost.Read) ([]byte, error) {
	s, k := p.site, p.k
	n, err := s.notes.Get(ctx, k.Owner, a.ID, a.Revision)
	if err != nil {
		return nil, errors.New("note or version unavailable")
	}
	meta := noteMetadata(n)
	meta["credit"] = n.Credit
	return p.send(ctx, "input/note.md", []byte(n.Body), meta)
}

func (p *sourceTools) Inspect(ctx context.Context, _ struct{}) ([]byte, error) {
	s, k := p.site, p.k
	status, err := s.inspectCopy(ctx, k, *p.c)
	if err != nil {
		return nil, err
	}
	return p.sendJSON(ctx, "input/status.json", status)
}

func (p *sourceTools) Image(ctx context.Context, a notehost.Image) ([]byte, error) {
	s, k := p.site, p.k
	im, err := s.selectedImage(ctx, k, imageSelection{ID: a.ID, Revision: a.Revision, Index: &a.Index})
	if err != nil {
		return nil, err
	}
	return p.send(ctx, "input/image", im.Data, responseMap{"mime_type": im.MIMEType})
}

func (p *sourceTools) Library(ctx context.Context, a steamhost.Page) ([]byte, error) {
	s, k := p.site, p.k
	data, err := s.libraryBytes(ctx, k, &a.Offset)
	if err != nil {
		return nil, err
	}
	return p.send(ctx, "connections/steam/library.json", data, responseMap{})
}

func (p *sourceTools) Achievements(ctx context.Context, a steamhost.Achievements) ([]byte, error) {
	s, k := p.site, p.k
	if a.ID <= 0 || a.ID > math.MaxUint32 || a.Offset < 0 {
		return nil, errors.New("invalid app ID or offset")
	}
	report, err := s.steam.Achievements(ctx, k.Owner, k.SteamID, uint32(a.ID))
	if err != nil {
		return nil, errors.New("selected game's achievements unavailable")
	}
	data, err := encodeAchievements(report, &a.Offset)
	if err != nil {
		return nil, err
	}
	return p.send(ctx, "connections/steam/achievements.json", data, responseMap{})
}

func (p *sourceTools) sendJSON(ctx context.Context, file string, data responseMap) ([]byte, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	return p.send(ctx, file, raw, responseMap{})
}
