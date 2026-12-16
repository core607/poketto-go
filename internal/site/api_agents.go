package site

import (
	"errors"
	"net/http"

	"github.com/core607/poketto-go/internal/account"
	"github.com/core607/poketto-go/internal/agents"
	"github.com/core607/poketto-go/internal/steam"
)

func (s *site) registerAgentsAPI(m *http.ServeMux) {
	m.HandleFunc("GET /api/agents", s.apiPrivate(s.agentSettings))
	m.HandleFunc("POST /api/agents/{action}", s.apiPrivate(s.changeAgent))
}

func (s *site) agentSettings(w http.ResponseWriter, r *http.Request, u account.User) {
	link, err := s.steam.Connection(r.Context(), u.ID)
	if err != nil && !errors.Is(err, steam.ErrNotConnected) {
		apiSteamError(w, err)
		return
	}
	keys, err := s.keys.List(r.Context(), u.ID)
	if err != nil {
		apiError(w, 503, "暂时无法读取 AI 权限。")
		return
	}
	items := make([]responseMap, 0, len(keys))
	for _, k := range keys {
		linked := k.SteamID != "" && k.SteamID == link.ID
		items = append(items, responseMap{"id": k.ID, "revision": k.Revision, "name": k.Name, "expires": k.Expires, "read": k.Read, "media": k.Media, "write": k.Write, "profile": k.Profile, "execute": k.Execute, "retain": k.Retain, "steam": linked, "draft": linked && k.Draft, "stale": k.SteamID != "" && !linked})
	}
	writeJSON(w, 200, responseMap{"keys": items, "origin": s.origin(r), "link": link.ID, "demo": link.Demo, "execution": s.runner != nil, "copies": s.copies})
}
func (s *site) changeAgent(w http.ResponseWriter, r *http.Request, u account.User) {
	var in struct {
		Revision                                                   int64
		ID, Name, Link                                             string
		Read, Media, Write, Execute, Retain, Profile, Steam, Draft bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	action := r.PathValue("action")
	grant := agents.Permissions{Read: in.Read, Media: in.Media, Write: in.Write, Execute: in.Execute, Retain: in.Retain, Profile: in.Profile, Draft: in.Draft}
	if action != "revoke" {
		if in.Steam {
			link, err := s.steam.Connection(r.Context(), u.ID)
			if err != nil || link.ID != in.Link {
				apiError(w, 409, "游戏库连接已更改，请刷新后重新授权。")
				return
			}
			grant.SteamID = link.ID
		}
		if in.Retain && (!s.copies || !in.Execute) {
			apiError(w, 409, "请先启用隔离执行和临时文件留存。")
			return
		}
		if in.Execute && s.runner == nil {
			apiError(w, 409, "当前服务未启用隔离执行。")
			return
		}
	}
	var err error
	result := responseMap{"ok": true}
	switch action {
	case "issue":
		result["secret"], err = s.keys.Issue(r.Context(), u.ID, in.Name, grant)
	case "update":
		err = s.keys.Update(r.Context(), u.ID, in.ID, in.Revision, grant)
	case "revoke":
		err = s.keys.Revoke(r.Context(), u.ID, in.ID)
	default:
		apiError(w, 404, "不支持的操作。")
		return
	}
	switch {
	case errors.Is(err, agents.ErrConflict):
		apiError(w, http.StatusConflict, agentConflict)
	case errors.Is(err, agents.ErrInvalid):
		apiError(w, 422, "请填写名称并明确选择权限。编辑和图片权限需要读取笔记，起草展柜需要读取对应游戏库。")
	case errors.Is(err, agents.ErrDenied):
		apiError(w, 404, "找不到这把钥匙，可能已撤销。")
	case err != nil:
		apiError(w, 503, "修改未确认，请刷新权限列表。")
	default:
		writeJSON(w, 200, result)
	}
}
