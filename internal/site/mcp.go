package site

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/core607/poketto-go/internal/agents"
	"github.com/core607/poketto-go/internal/community"
	"github.com/core607/poketto-go/internal/notes"
	"github.com/core607/poketto-go/internal/steam"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type responseMap = map[string]any
type noArgs struct{}

var errSaveUnconfirmed = errors.New("private save uncertain; inspect history before retrying")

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
		"profile_draft": k.Profile, "read_notes": k.Read, "read_images": k.Media && k.Read, "write_notes": k.Write, "execute": k.Execute && s.runner != nil, "retain": k.Execute && k.Retain && s.copies, "sb_save": k.Execute && k.Retain && k.Write && s.stageSaves, "sb": k.Execute && s.runner != nil && len(s.toolbox) > 0,
		"steam": err == nil, "prepare_showcase": err == nil && k.Draft,
		"settings": "/agents", "link_steam": "/steam", "expires": k.Expires.UTC(),
	}, nil
}

type noteInput struct {
	Action     string  `json:"action" jsonschema:"list, read, image or save"`
	ID         string  `json:"id,omitempty" jsonschema:"Existing note ID. Omit for new notes."`
	Revision   string  `json:"revision,omitempty" jsonschema:"Exact current revision required when editing a note."`
	Title      string  `json:"title,omitempty"`
	Body       *string `json:"body,omitempty" jsonschema:"Full Markdown text. Required on save."`
	Message    string  `json:"message,omitempty" jsonschema:"Optional one-line reason for saving."`
	Query      string  `json:"q,omitempty" jsonschema:"Title substring for list"`
	ImageIndex *int    `json:"image_index,omitempty" jsonschema:"For image, supply current revision and zero-based attachment index (up to 1 MiB)"`
	Offset     int     `json:"offset,omitempty"`
}

func window(n, offset int) (int, error) {
	if offset < 0 || offset > n {
		return 0, errors.New("invalid offset")
	}
	return min(n, offset+50), nil
}

func noteMetadata(n notes.Note) responseMap {
	format := n.Format
	if format == "" {
		format = "note"
	}
	return responseMap{"id": n.ID, "title": n.Title, "revision": n.Revision, "updated": n.UpdatedAt,
		"images": len(n.Attachments), "format": format, "description": n.Description}
}

func (s *site) noteIndex(ctx context.Context, k agents.Key, q string, offset int) (responseMap, error) {
	if !k.Read {
		return nil, agents.ErrDenied
	}
	list, err := s.notes.List(ctx, k.Owner)
	if err != nil {
		return nil, errors.New("could not read notebook")
	}
	if q = strings.ToLower(strings.TrimSpace(q)); q != "" {
		list = slices.DeleteFunc(list, func(n notes.Note) bool { return !strings.Contains(strings.ToLower(n.Title), q) })
	}
	end, err := window(len(list), offset)
	if err != nil {
		return nil, err
	}
	items := make([]responseMap, 0, end-offset)
	for _, n := range list[offset:end] {
		items = append(items, noteMetadata(n))
	}
	return responseMap{"notes": items, "total": len(list), "offset": offset, "more": end < len(list)}, nil
}

func (s *site) agentNotes(ctx context.Context, _ *mcp.CallToolRequest, in noteInput) (*mcp.CallToolResult, responseMap, error) {
	k := s.agentKey(ctx)
	if !k.Read {
		return nil, nil, agents.ErrDenied
	}
	switch in.Action {
	case "list":
		out, err := s.noteIndex(ctx, k, in.Query, in.Offset)
		return nil, out, err
	case "image":
		image, err := s.selectedImage(ctx, k, imageSelection{ID: in.ID, Revision: in.Revision, Index: in.ImageIndex})
		if err != nil {
			return nil, nil, err
		}
		return imageResult(responseMap{"id": in.ID, "revision": in.Revision, "image_index": *in.ImageIndex, "bytes": len(image.Data), "mime_type": image.MIMEType}, image)
	case "read":
		n, err := s.notes.Get(ctx, k.Owner, in.ID, in.Revision)
		if err != nil {
			return nil, nil, errors.New("note or version unavailable")
		}
		out := noteMetadata(n)
		out["body"], out["credit"] = n.Body, n.Credit
		return nil, out, nil
	case "save":
		if in.Body == nil {
			return nil, nil, errors.New("a full body is required")
		}
		out, err := s.saveForAgent(ctx, k, in, nil, false)
		return nil, out, err
	default:
		return nil, nil, errors.New("expected list, read, image or save")
	}
}

func (s *site) saveForAgent(ctx context.Context, k agents.Key, in noteInput, image []byte, usesSteam bool) (responseMap, error) {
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
		n.Format, n.Description = current.Format, current.Description
	}
	if image != nil {
		if !k.Execute {
			return nil, agents.ErrDenied
		}
		if len(image) == 0 || len(image) > maxTransfer || len(n.Attachments) >= notes.MaxAttachments || notes.ValidateDraft(n, in.Message) != nil {
			return nil, errors.New("check the draft, image (up to 1 MiB) and maximum of eight attachments")
		}
		select {
		case s.uploads <- struct{}{}:
			defer func() { <-s.uploads }()
		default:
			return nil, errors.New("image processing busy")
		}
		digest, err := s.media.Put(k.Owner, bytes.NewReader(image))
		if err != nil {
			return nil, errors.New("image unavailable or invalid; use PNG, JPEG or GIF")
		}
		if !slices.Contains(n.Attachments, digest) {
			n.Attachments = append(n.Attachments, digest)
		}
	}
	authorize := func() error {
		if !s.executionCurrent(ctx, k, usesSteam) {
			return agents.ErrDenied
		}
		return nil
	}
	if err := authorize(); err != nil {
		return nil, err
	}
	batch, err := s.notes.SaveBatch(ctx, k.Owner, []notes.Note{n}, in.Message, authorize)
	if errors.Is(err, agents.ErrDenied) {
		return nil, err
	}
	if errors.Is(err, notes.ErrConflict) {
		return nil, errors.New("note changed: read it again before saving")
	}
	if errors.Is(err, notes.ErrInvalid) {
		return nil, errors.New("check note ID, revision, title, body and message")
	}
	if err != nil {
		return nil, errSaveUnconfirmed
	}
	saved := batch[0]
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

type reviewInput struct {
	AppID  uint32 `json:"app_id"`
	Review string `json:"review" jsonschema:"Up to 180 characters"`
}

type showcaseInput struct {
	DraftRevision string        `json:"draft_revision,omitempty" jsonschema:"For prepare, pass the draft_revision from library to replace a previous draft"`
	Title         string        `json:"title,omitempty" jsonschema:"Optional draft title, up to 200 characters"`
	Description   string        `json:"description,omitempty" jsonschema:"Private draft introduction, up to 1000 characters"`
	Reviews       []reviewInput `json:"reviews,omitempty" jsonschema:"Short reviews of selected games for prepare"`
	AppID         uint32        `json:"app_id,omitempty" jsonschema:"One linked game for achievements"`
	Action        string        `json:"action" jsonschema:"library, achievements or prepare"`
	Offset        int           `json:"offset,omitempty" jsonschema:"Zero-based position in the library, 50 per page"`
	AppIDs        []uint32      `json:"app_ids,omitempty" jsonschema:"Ordered game IDs chosen from the linked library for prepare"`
	Playtime      bool          `json:"show_playtime,omitempty" jsonschema:"Include playtime in the proposed showcase only on request"`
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
		data := responseMap{"library": lib, "hint": "Null playtime is unknown. Membership does not establish purchase."}
		if k.Draft {
			d, e := s.steam.Draft(ctx, k.Owner)
			if e != nil || d.ConnectionID != k.SteamID || s.keys.Current(ctx, k) != nil {
				return nil, nil, agents.ErrDenied
			}
			data["draft_revision"] = d.Revision
		}
		return nil, data, nil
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
		reviews := map[uint32]string{}
		for _, review := range in.Reviews {
			if _, exists := reviews[review.AppID]; exists {
				return nil, nil, errors.New("supply only one review per game")
			}
			reviews[review.AppID] = review.Review
		}
		d, err := s.steam.SaveDraft(ctx, k.Owner, steam.ShowcaseDraft{Revision: in.DraftRevision, ConnectionID: k.SteamID, AppIDs: in.AppIDs, ShowPlaytime: in.Playtime,
			Title: in.Title, Description: in.Description, Reviews: reviews})
		if err != nil {
			return nil, nil, errors.New("check the connection and selected games, refresh library and check draft_revision before replacing a draft")
		}
		return nil, responseMap{"app_ids": d.AppIDs, "show_playtime": d.ShowPlaytime, "title": d.Title, "description": d.Description, "reviews": d.Reviews, "draft_revision": d.Revision, "published": false, "review": "/steam/preview", "demo": lib.Demo}, nil
	default:
		return nil, nil, errors.New("expected library, achievements or prepare")
	}
}

type profileInput struct {
	Name  string `json:"display_name" jsonschema:"Proposed display name. If the current name is unknown, ask before replacing it or propose a draft for review."`
	Bio   string `json:"bio"`
	Intro string `json:"world_intro"`
	Theme string `json:"theme" jsonschema:"sea, night, print, tools, fern or peach"`
	Order string `json:"order" jsonschema:"recent, games or writing"`
}

func (s *site) agentProfile(ctx context.Context, _ *mcp.CallToolRequest, in profileInput) (*mcp.CallToolResult, responseMap, error) {
	k := s.agentKey(ctx)
	if !k.Profile {
		return nil, nil, agents.ErrDenied
	}
	err := s.community.SaveProfileDraft(ctx, k.Owner, community.ProfileSettings{
		DisplayName: in.Name, Bio: in.Bio, WorldIntro: in.Intro, WorldTheme: in.Theme, WorldOrder: in.Order})
	if err != nil {
		return nil, nil, errors.New("could not prepare profile: check lengths, theme and order")
	}
	return nil, responseMap{"published": false, "draft": in, "review": "/profile?draft=1"}, nil
}
