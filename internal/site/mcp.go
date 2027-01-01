package site

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/core607/poketto-go/internal/agents"
	"github.com/core607/poketto-go/internal/community"
	"github.com/core607/poketto-go/internal/notes"
	"github.com/core607/poketto-go/internal/steam"
	notehost "github.com/core607/poketto-go/internal/tools/notes/host"
)

type responseMap = map[string]any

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

func (s *site) grants(ctx context.Context, k agents.Key) responseMap {
	workspace := s.copies && k.Workspace

	linked := k.SteamID != "" && s.executionCurrent(ctx, k, true)
	commands := []string{}
	bridge := false
	if workspace {
		c := agents.Copy{}
		if linked {
			c.SteamID = k.SteamID
		}
		catalog := (&stagedCommand{}).catalog(&sourceTools{site: s, k: k, c: &c})
		for _, tool := range catalog.tools {
			commands = append(commands, tool.Name)
			bridge = bridge || tool.Host
		}
		slices.Sort(commands)
	}
	out := responseMap{
		"commands":   commands,
		"connection": k.ID[:10],
		"workspace":  workspace, "sb": workspace, "sb_save": slices.Contains(commands, notehost.SaveName),
		"read_notes": k.Read, "read_images": k.Read && k.Media, "write_notes": k.Write,
		"steam": linked, "prepare_showcase": linked && k.Draft, "profile_draft": k.Profile,
		"host_calls": bridge, "settings": "/agents", "link_steam": "/steam", "expires": k.Expires.UTC(),
	}
	switch {
	case !s.copies:
		out["hint"] = "Workspace unavailable on this server. Only grants and public browsing are available."
	case !k.Workspace:
		out["hint"] = "Ask the owner to review and save this connection at /agents."
	case !bridge:
		out["hint"] = "Offline snapshots only. Source refreshes, attachments, saves and drafts require host calls."
	default:
		out["hint"] = "Run cat AGENTS.md and sb --help. Clients sharing this key see the same files."
	}
	return out
}

const notePageSize = 50

func window(n, offset int) (int, error) {
	if offset < 0 || offset > n {
		return 0, errors.New("invalid offset")
	}
	return min(n, offset+notePageSize), nil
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
	list, err := s.notes.Search(ctx, k.Owner, q)
	if err != nil {
		return nil, errors.New("could not read notebook")
	}
	return notePage(list, offset)
}

func notePage(list []notes.Note, offset int) (responseMap, error) {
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

type gameInfo struct {
	ID             uint32 `json:"app_id"`
	Name           string `json:"name"`
	Playtime       *int   `json:"playtime_minutes"`
	Recent         *int   `json:"recent_minutes"`
	InLibrary      bool   `json:"in_library"`
	RecentlyPlayed bool   `json:"recently_played"`
	TotalStatus    string `json:"total_playtime_status"`
	PurchaseStatus string `json:"purchase_status"`
}

func projectGame(g steam.Game) gameInfo {
	status := "unknown"
	switch {
	case g.PlaytimeMinutes != nil && *g.PlaytimeMinutes == 0:
		status = "zero_recorded"
	case g.PlaytimeMinutes != nil && *g.PlaytimeMinutes > 0:
		status = "played"
	}
	return gameInfo{
		ID: g.AppID, Name: g.Name, InLibrary: g.InLibrary, RecentlyPlayed: g.RecentlyPlayed,
		Playtime: g.PlaytimeMinutes, Recent: g.RecentMinutes, TotalStatus: status, PurchaseStatus: "unknown",
	}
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
		lib.Games = append(lib.Games, projectGame(g))
	}
	return lib, nil
}

type reviewInput struct {
	AppID  uint32 `json:"app_id"`
	Review string `json:"review"`
}

type showcaseInput struct {
	DraftRevision string        `json:"draft_revision,omitempty"`
	Title         string        `json:"title,omitempty"`
	Description   string        `json:"description,omitempty"`
	Reviews       []reviewInput `json:"reviews,omitempty"`
	AppIDs        []uint32      `json:"app_ids,omitempty"`
	Playtime      bool          `json:"show_playtime,omitempty"`
}

func (s *site) prepareShowcase(ctx context.Context, k agents.Key, in showcaseInput) (responseMap, error) {
	lib, err := s.linkedLibrary(ctx, k)
	if err != nil || !k.Draft || s.keys.Current(ctx, k) != nil {
		return nil, agents.ErrDenied
	}
	if len(in.AppIDs) == 0 {
		return nil, errors.New("select at least one game")
	}
	reviews := map[uint32]string{}
	for _, review := range in.Reviews {
		if _, exists := reviews[review.AppID]; exists {
			return nil, errors.New("supply only one review per game")
		}
		reviews[review.AppID] = review.Review
	}
	d, err := s.steam.SaveDraft(ctx, k.Owner, steam.ShowcaseDraft{Revision: in.DraftRevision, ConnectionID: k.SteamID, AppIDs: in.AppIDs, ShowPlaytime: in.Playtime,
		Title: in.Title, Description: in.Description, Reviews: reviews})
	if err != nil {
		return nil, errors.New("check the connection and selected games, refresh library and check draft_revision before replacing a draft")
	}
	return responseMap{"app_ids": d.AppIDs, "show_playtime": d.ShowPlaytime, "title": d.Title, "description": d.Description, "reviews": d.Reviews, "draft_revision": d.Revision, "published": false, "review": "/steam/preview", "demo": lib.Demo}, nil
}

type profileInput struct {
	Name  string `json:"display_name"`
	Bio   string `json:"bio"`
	Intro string `json:"world_intro"`
	Theme string `json:"theme"`
	Order string `json:"order"`
}

func (s *site) prepareProfile(ctx context.Context, k agents.Key, in profileInput) (responseMap, error) {
	err := s.community.SaveProfileDraft(ctx, k.Owner, community.ProfileSettings{
		DisplayName: in.Name, Bio: in.Bio, WorldIntro: in.Intro, WorldTheme: in.Theme, WorldOrder: in.Order})
	if err != nil {
		return nil, errors.New("could not prepare profile: check lengths, theme and order")
	}
	return responseMap{"published": false, "draft": in, "review": "/profile?draft=1"}, nil
}
