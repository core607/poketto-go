package site

import (
	"context"
	"encoding/json"
	"errors"
	"math"

	"github.com/core607/poketto-go/internal/agents"
	"github.com/core607/poketto-go/internal/sandbox"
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
	s, k := p.site, p.k
	if !k.Execute || !k.Retain || p.c == nil {
		return nil
	}
	var tools []sb.Tool
	offset := sb.Arg{Name: "offset", Kind: "int", Default: 0, Description: "Zero-based page start"}
	if k.Read {
		id := sb.Arg{Name: "id", Kind: "str", Required: true, Positional: true}
		type search struct {
			Query  string `json:"query"`
			Offset int    `json:"offset"`
		}
		type read struct {
			ID       string `json:"id"`
			Revision string `json:"revision"`
		}
		tools = append(tools,
			sb.Host(sb.Command{Name: "index", Description: "Write up to 50 matching note summaries to index.json", Args: []sb.Arg{{Name: "query", Kind: "str"}, offset}}, func(ctx context.Context, a search) ([]byte, error) {
				index, err := s.noteIndex(ctx, k, a.Query, a.Offset)
				if err != nil {
					return nil, err
				}
				return p.sendJSON(ctx, "index.json", index)
			}),
			sb.Host(sb.Command{Name: "read", Description: "Write one note to input/note.md and return its metadata", Args: []sb.Arg{id, {Name: "revision", Kind: "str"}}}, func(ctx context.Context, a read) ([]byte, error) {
				n, err := s.notes.Get(ctx, k.Owner, a.ID, a.Revision)
				if err != nil {
					return nil, errors.New("note or version unavailable")
				}
				meta := noteMetadata(n)
				meta["credit"] = n.Credit
				return p.send(ctx, "input/note.md", []byte(n.Body), meta)
			}),
			sb.Host(sb.Command{Name: "inspect", Description: "Write tracked paths and conflicts to input/status.json"}, func(ctx context.Context, _ struct{}) ([]byte, error) {
				status, err := s.inspectCopy(ctx, k, *p.c)
				if err != nil {
					return nil, err
				}
				delete(status, "copy")
				return p.sendJSON(ctx, "input/status.json", status)
			}))
		if k.Media {
			type image struct {
				ID       string `json:"id"`
				Revision string `json:"revision"`
				Index    int    `json:"index"`
			}
			args := []sb.Arg{id, {Name: "revision", Kind: "str", Required: true},
				{Name: "index", Kind: "int", Required: true, Description: "Zero-based attachment index"}}
			tools = append(tools, sb.Host(sb.Command{Name: "image", Description: "Write a current attachment to input/image", Args: args}, func(ctx context.Context, a image) ([]byte, error) {
				im, err := s.selectedImage(ctx, k, imageSelection{ID: a.ID, Revision: a.Revision, Index: &a.Index})
				if err != nil {
					return nil, err
				}
				return p.send(ctx, "input/image", im.Data, responseMap{"mime_type": im.MIMEType})
			}))
		}
	}
	if p.c.SteamID != "" && p.c.SteamID == k.SteamID {
		type page struct {
			Offset int `json:"offset"`
		}
		type achievements struct {
			ID     int64 `json:"app_id"`
			Offset int   `json:"offset"`
		}
		appID := sb.Arg{Name: "app_id", Kind: "int", Required: true, Positional: true}
		tools = append(tools,
			sb.Host(sb.Command{Name: "library", Description: "Write up to 1000 games to connections/steam/library.json", Args: []sb.Arg{offset}}, func(ctx context.Context, a page) ([]byte, error) {
				data, err := s.libraryBytes(ctx, k, &a.Offset)
				if err != nil {
					return nil, err
				}
				return p.send(ctx, "connections/steam/library.json", data, responseMap{})
			}),
			sb.Host(sb.Command{Name: "achievements", Description: "Write up to 1000 achievements to connections/steam/achievements.json", Args: []sb.Arg{appID, offset}}, func(ctx context.Context, a achievements) ([]byte, error) {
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
			}))
	}
	return tools
}

func (p *sourceTools) sendJSON(ctx context.Context, file string, data responseMap) ([]byte, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	return p.send(ctx, file, raw, responseMap{})
}
