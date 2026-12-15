package site

import (
	"errors"
	"net/http"
	"reflect"

	"github.com/core607/poketto-go/internal/account"
	"github.com/core607/poketto-go/internal/community"
	"github.com/core607/poketto-go/internal/steam"
	"github.com/jackc/pgx/v5"
)

func (s *site) registerSteamAPI(m *http.ServeMux) {
	m.HandleFunc("GET /api/steam", s.apiPrivate(s.libraryInfo))
	m.HandleFunc("POST /api/steam/{action}", s.apiPrivate(s.libraryAction))
}
func apiSteamError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, steam.ErrNotConnected):
		apiError(w, 409, "请先连接 Steam 或试用示例游戏库。")
	case errors.Is(err, steam.ErrChanged), errors.Is(err, community.ErrConflict), errors.Is(err, steam.ErrAlreadyLinked):
		apiError(w, 409, "游戏库或草稿已变化，请刷新后再确认。")
	case errors.Is(err, steam.ErrInvalid), errors.Is(err, steam.ErrUnavailable), errors.Is(err, community.ErrInvalid):
		apiError(w, 422, "请检查游戏选择、标题与短评。")
	case errors.Is(err, steam.ErrRateLimited):
		apiError(w, 429, "操作过于频繁，请稍后再试。")
	case errors.Is(err, steam.ErrProvider):
		apiError(w, 502, "读取 Steam 失败。请保留当前记录，稍后再刷新。")
	case errors.Is(err, steam.ErrUnconfigured):
		apiError(w, 503, "当前站点暂未开放 Steam 连接。")
	default:
		apiError(w, 503, "请重新打开游戏库确认操作结果。")
	}
}
func (s *site) libraryInfo(w http.ResponseWriter, r *http.Request, u account.User) {
	ctx := r.Context()
	out := responseMap{"configured": s.steam.Configured(), "connection": nil}
	pub, err := s.community.Publication(ctx, u.ID, community.KindShowcase, "steam")
	if err == nil {
		out["publication"] = publicationState(pub)
	} else if !errors.Is(err, community.ErrNotFound) {
		apiCommunityError(w, err)
		return
	}
	state, draft, preview, err := s.steam.Editor(ctx, u.ID)
	if errors.Is(err, steam.ErrNotConnected) {
		writeJSON(w, 200, out)
		return
	}
	if err != nil {
		apiSteamError(w, err)
		return
	}
	if state.Games == nil {
		state.Games = []steam.Game{}
	}
	out["connection"], out["draft"], out["preview"], out["version"] = state, draft, preview, preview.Version
	if pub.Active {
		out["changed"] = pub.Title != preview.Title || pub.Body != preview.Description || pub.Demo != preview.Demo || pub.Topic != preview.Topic || !reflect.DeepEqual(pub.Games, publicShowcase(preview).Games)
	}
	writeJSON(w, 200, out)
}
func (s *site) libraryAction(w http.ResponseWriter, r *http.Request, u account.User) {
	ctx := r.Context()
	result := responseMap{"ok": true}
	var err error
	switch r.PathValue("action") {
	case "draft":
		var draft steam.ShowcaseDraft
		if !readJSON(w, r, &draft) {
			return
		}
		draft, err = s.steam.SaveDraft(ctx, u.ID, draft)
		result["revision"] = draft.Revision
	case "link":
		result["url"], err = s.steam.StartLink(ctx, u.ID, s.origin(r))
	case "demo":
		_, err = s.steam.ConnectDemo(ctx, u.ID)
	case "refresh":
		_, err = s.steam.Refresh(ctx, u.ID)
	case "publish":
		var in struct {
			Version            string
			PublicationVersion int64
			Confirm            bool
		}
		if !readJSON(w, r, &in) {
			return
		}
		if !in.Confirm {
			apiError(w, 422, "请确认要公开这份展柜。")
			return
		}
		err = s.steam.CommitPreview(ctx, u.ID, in.Version, func(tx pgx.Tx, confirmed steam.Showcase) error {
			p := publicShowcase(confirmed)
			p.ExpectedVersion = in.PublicationVersion
			post, publishErr := s.community.PublishShowcaseTx(ctx, tx, u.ID, p, community.PublishOptions{Topic: confirmed.Topic})
			if publishErr == nil {
				result["id"] = post.ID
			}
			return publishErr
		})
	case "revoke", "achievements":
		var in struct {
			Connection string
			AppID      uint32
		}
		if !readJSON(w, r, &in) {
			return
		}
		if r.PathValue("action") == "revoke" {
			err = s.steam.RevokeExpected(ctx, u.ID, in.Connection)
		} else {
			a, readErr := s.steam.Achievements(ctx, u.ID, in.Connection, in.AppID)
			if readErr != nil {
				apiSteamError(w, readErr)
				return
			}
			if a.Items == nil {
				a.Items = []steam.Achievement{}
			}
			writeJSON(w, 200, a)
			return
		}
	case "picker":
		var in struct{ Confirm bool }
		if !readJSON(w, r, &in) {
			return
		}
		if !in.Confirm {
			apiError(w, 403, "请确认本次使用自己的游戏。")
			return
		}
		c, readErr := s.steam.Connection(ctx, u.ID)
		if readErr != nil {
			apiSteamError(w, readErr)
			return
		}
		games := make([]responseMap, 0, len(c.Games))
		for _, g := range c.Games {
			if g.InLibrary {
				games = append(games, responseMap{"appId": g.AppID, "name": g.Name})
			}
		}
		result["games"] = games
	default:
		apiError(w, 404, "没有此操作。")
		return
	}
	if err != nil {
		apiSteamError(w, err)
		return
	}
	writeJSON(w, 200, result)
}

func publicShowcase(confirmed steam.Showcase) community.Showcase {
	p := community.Showcase{ID: "steam", Title: confirmed.Title, Demo: confirmed.Demo, Description: confirmed.Description}
	for _, g := range confirmed.Games {
		p.Games = append(p.Games, community.Game{AppID: g.AppID, Name: g.Name, PlaytimeMinutes: g.PlaytimeMinutes, Review: g.Review})
	}
	return p
}
