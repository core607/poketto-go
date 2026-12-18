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
	m.HandleFunc("POST /api/agents/alias", s.apiPrivate(s.setAgentAlias))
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
		items = append(items, responseMap{
			"id": k.ID, "oauth": k.OAuth, "revision": k.Revision, "name": k.Name, "expires": k.Expires, "alias": k.Alias,
			"read": k.Read, "media": k.Media, "write": k.Write, "profile": k.Profile,
			"steam": linked, "draft": linked && k.Draft, "stale": k.SteamID != "" && !linked,
			"needsReview": s.copies && !k.Workspace,
		})
	}
	writeJSON(w, 200, responseMap{"keys": items, "origin": s.origin(r), "link": link.ID, "demo": link.Demo, "workspace": s.copies, "sbSave": s.stageSaves})
}

const invalidAlias = "备注最多 48 个字，请去掉换行或控制字符。"

func (s *site) setAgentAlias(w http.ResponseWriter, r *http.Request, u account.User) {
	var in struct {
		ID, Previous string
		Alias        *string
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Alias == nil {
		apiError(w, 400, "请提交备注内容，留空可清除备注。")
		return
	}
	err := s.keys.SetAlias(r.Context(), u.ID, in.ID, in.Previous, *in.Alias)
	switch {
	case errors.Is(err, agents.ErrConflict):
		apiError(w, 409, "备注已更改，请查看最新备注后再试。")
	case errors.Is(err, agents.ErrInvalid):
		apiError(w, 422, invalidAlias)
	case errors.Is(err, agents.ErrDenied):
		apiError(w, 404, "找不到这条连接，可能已撤销或过期。")
	case err != nil:
		apiError(w, 503, "保存结果未确认，请刷新连接列表。")
	default:
		writeJSON(w, 200, responseMap{"ok": true})
	}
}

func (s *site) changeAgent(w http.ResponseWriter, r *http.Request, u account.User) {
	var in struct {
		Revision                                  int64
		ID, Name, Link, WorkspacePolicy           string
		Read, Media, Write, Profile, Steam, Draft bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	action := r.PathValue("action")
	if s.staleWorkspacePolicy(action, in.WorkspacePolicy) {
		apiError(w, http.StatusConflict, workspaceConflict)
		return
	}
	grant := agents.Permissions{
		Read: in.Read, Media: in.Media, Write: in.Write,
		Profile: in.Profile, Draft: in.Draft, Workspace: s.copies,
	}
	if action != "revoke" && in.Steam {
		link, err := s.steam.Connection(r.Context(), u.ID)
		if err != nil || link.ID != in.Link {
			apiError(w, 409, "游戏库连接已更改，请刷新后重新授权。")
			return
		}
		grant.SteamID = link.ID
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
