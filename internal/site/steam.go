package site

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/core607/poketto-go/internal/account"
	"github.com/core607/poketto-go/internal/community"
	"github.com/core607/poketto-go/internal/steam"
	"github.com/jackc/pgx/v5"
)

type steamGameRow struct {
	steam.Game
	Selected bool
	Total    string
	Recent   string
}

type steamPage struct {
	PublicationVersion          int64
	View, Query, Previous, Next string
	Configured                  bool
	Connection                  steam.Connection
	LibraryStatus, RecentStatus string
	LibraryCount                int
	RecentGames, Selected, Rows []steamGameRow
	Draft                       steam.ShowcaseDraft
	Showcase                    steam.Showcase
	Achievements                *steam.Achievements
	AchievementGame             string
	MaxGames                    int
}

func (s *site) registerSteam(mux *http.ServeMux) {
	mux.HandleFunc("GET /steam", s.private(s.steamDashboard))
	mux.HandleFunc("GET /steam/preview", s.private(s.steamPreview))
	mux.HandleFunc("GET /steam/callback", s.private(s.steamCallback))
	mux.HandleFunc("POST /steam/link", s.private(s.steamConnect))
	mux.HandleFunc("POST /steam/demo", s.private(s.steamDemo))
	mux.HandleFunc("POST /steam/refresh", s.private(s.steamRefresh))
	mux.HandleFunc("POST /steam/revoke", s.private(s.steamRevoke))
	mux.HandleFunc("POST /steam/achievements", s.private(s.steamAchievements))
	mux.HandleFunc("POST /steam/showcase", s.private(s.steamDraft))
	mux.HandleFunc("POST /steam/publish", s.private(s.steamPublish))
}

func (s *site) steamDashboard(w http.ResponseWriter, r *http.Request, u account.User, p page) {
	switch r.URL.Query().Get("notice") {
	case "linked":
		p.Notice = "Steam 身份已验证。你可以等待自动同步，或立即刷新快照。"
	case "demo":
		p.Notice = "演示连接已启用。下方展示的是本机虚构数据。"
	case "refreshed":
		p.Notice = "快照已刷新。"
	case "revoked":
		p.Notice = "连接、私密快照和草稿已删除。"
	case "draft":
		p.Notice = "私密草稿已保存。"
	}
	s.renderSteam(w, r, u, p, http.StatusOK, nil)
}

func (s *site) renderSteam(w http.ResponseWriter, r *http.Request, u account.User, p page, code int, achievements *steam.Achievements) {
	view := steamPage{View: "dashboard", Configured: s.steam.Configured(), MaxGames: steam.MaxShowcaseGames}
	connection, draft, _, err := s.steam.Editor(r.Context(), u.ID)
	if err == nil {
		view.Connection = connection
		view.Draft = draft
		view.LibraryStatus = steamStatus(connection.Library)
		view.RecentStatus = steamStatus(connection.Recent)
		view.Achievements = achievements
		populateSteamGames(r, &view)
	} else if !errors.Is(err, steam.ErrNotConnected) {
		internalError(w)
		return
	}
	p.Page, p.Steam = "steam", view
	render(w, code, p)
}

func populateSteamGames(r *http.Request, view *steamPage) {
	const perPage = 24
	query := r.URL.Query()
	view.Query = strings.TrimSpace(query.Get("q"))
	if len(view.Query) > 240 {
		view.Query = ""
	}
	needle := strings.ToLower(view.Query)
	requestedPage, _ := strconv.Atoi(query.Get("page"))

	byID := make(map[uint32]steamGameRow, len(view.Connection.Games))
	for _, game := range view.Connection.Games {
		row := steamGameRow{
			Game: game, Total: steamMinutes(game.PlaytimeMinutes),
			Recent: steamMinutes(game.RecentMinutes),
		}
		if game.InLibrary {
			view.LibraryCount++
		}
		if game.RecentlyPlayed && len(view.RecentGames) < 6 {
			view.RecentGames = append(view.RecentGames, row)
		}
		if view.Achievements != nil && game.AppID == view.Achievements.AppID {
			view.AchievementGame = game.Name
		}
		byID[game.AppID] = row
	}
	for _, id := range view.Draft.AppIDs {
		if row, found := byID[id]; found {
			row.Selected = true
			view.Selected = append(view.Selected, row)
			byID[id] = row
		}
	}
	var matches []steamGameRow
	for _, game := range view.Connection.Games {
		if strings.Contains(strings.ToLower(game.Name), needle) {
			matches = append(matches, byID[game.AppID])
		}
	}
	requestedPage = min(max(requestedPage, 1), max(1, (len(matches)+perPage-1)/perPage))
	start := (requestedPage - 1) * perPage
	view.Rows = matches[start:min(len(matches), start+perPage)]
	if requestedPage > 1 {
		view.Previous = steamListURL(view.Query, requestedPage-1)
	}
	if start+perPage < len(matches) {
		view.Next = steamListURL(view.Query, requestedPage+1)
	}
}

func steamListURL(query string, page int) string {
	values := url.Values{"page": {strconv.Itoa(page)}}
	if query != "" {
		values.Set("q", query)
	}
	return "/steam?" + values.Encode() + "#steam-library"
}

func steamStatus(status steam.Status) string {
	switch status {
	case steam.StatusAvailable:
		return "可读取"
	case steam.StatusUnavailable:
		return "未公开或不可访问"
	default:
		return "尚无数据"
	}
}

func steamMinutes(minutes *int) string {
	if minutes == nil {
		return "未知"
	}
	if *minutes >= 60 {
		return fmt.Sprintf("%.1f 小时", float64(*minutes)/60)
	}
	return fmt.Sprintf("%d 分钟", *minutes)
}

func (s *site) steamConnect(w http.ResponseWriter, r *http.Request, u account.User, p page) {
	target, err := s.steam.StartLink(r.Context(), u.ID, s.origin(r))
	if err != nil {
		s.steamFailure(w, r, u, p, err)
		return
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (s *site) steamCallback(w http.ResponseWriter, r *http.Request, u account.User, p page) {
	if len(r.URL.RawQuery) > 16<<10 {
		http.Error(w, "Steam 验证参数无效。", http.StatusBadRequest)
		return
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		http.Error(w, "Steam 验证参数无效。", http.StatusBadRequest)
		return
	}
	if err := s.steam.FinishLink(r.Context(), u.ID, s.origin(r), query); err != nil {
		s.steamFailure(w, r, u, p, err)
		return
	}
	http.Redirect(w, r, "/steam?notice=linked", http.StatusSeeOther)
}

func (s *site) steamDemo(w http.ResponseWriter, r *http.Request, u account.User, p page) {
	if _, err := s.steam.ConnectDemo(r.Context(), u.ID); err != nil {
		s.steamFailure(w, r, u, p, err)
		return
	}
	http.Redirect(w, r, "/steam?notice=demo", http.StatusSeeOther)
}

// SyncSteam follows the server lifetime, independent of browser and MCP clients.
func (s *Server) SyncSteam(ctx context.Context) {
	s.site.steam.SyncLibraries(ctx)
}

func (s *site) steamRefresh(w http.ResponseWriter, r *http.Request, u account.User, p page) {
	if _, err := s.steam.Refresh(r.Context(), u.ID); err != nil {
		s.steamFailure(w, r, u, p, err)
		return
	}
	http.Redirect(w, r, "/steam?notice=refreshed", http.StatusSeeOther)
}

func (s *site) steamRevoke(w http.ResponseWriter, r *http.Request, u account.User, p page) {
	if err := s.steam.RevokeExpected(r.Context(), u.ID, r.PostForm.Get("connection")); err != nil {
		s.steamFailure(w, r, u, p, err)
		return
	}
	http.Redirect(w, r, "/steam?notice=revoked", http.StatusSeeOther)
}

func (s *site) steamAchievements(w http.ResponseWriter, r *http.Request, u account.User, p page) {
	appID, err := strconv.ParseUint(r.PostForm.Get("app_id"), 10, 32)
	if err != nil {
		s.steamFailure(w, r, u, p, steam.ErrInvalid)
		return
	}
	achievements, err := s.steam.Achievements(r.Context(), u.ID, r.PostForm.Get("connection"), uint32(appID))
	if err != nil {
		s.steamFailure(w, r, u, p, err)
		return
	}
	s.renderSteam(w, r, u, p, http.StatusOK, &achievements)
}

func (s *site) steamDraft(w http.ResponseWriter, r *http.Request, u account.User, p page) {
	draft, err := s.steam.Draft(r.Context(), u.ID)
	if err != nil {
		s.steamFailure(w, r, u, p, err)
		return
	}
	if draft.ConnectionID != r.PostForm.Get("connection") || draft.Revision != r.PostForm.Get("draft_revision") {
		s.steamFailure(w, r, u, p, steam.ErrChanged)
		return
	}
	if r.PostForm.Has("title") {
		draft.Title = r.PostForm.Get("title")
	}
	if r.PostForm.Has("description") {
		draft.Description = r.PostForm.Get("description")
	}
	if r.PostForm.Has("topic") {
		draft.Topic = r.PostForm.Get("topic") == "on"
	}
	draft.ShowPlaytime = r.PostForm.Get("playtime") == "on"
	draft.AppIDs = []uint32{}
	reviews := map[uint32]string{}
	for _, app := range r.PostForm["app_id"] {
		id, err := strconv.ParseUint(app, 10, 32)
		if err != nil {
			s.steamFailure(w, r, u, p, steam.ErrInvalid)
			return
		}
		draft.AppIDs = append(draft.AppIDs, uint32(id))
		review := draft.Reviews[uint32(id)]
		if r.PostForm.Has("review_" + app) {
			review = r.PostForm.Get("review_" + app)
		}
		if review != "" {
			reviews[uint32(id)] = review
		}
	}
	draft.Reviews = reviews
	if _, err := s.steam.SaveDraft(r.Context(), u.ID, draft); err != nil {
		s.steamFailure(w, r, u, p, err)
		return
	}
	http.Redirect(w, r, "/steam?notice=draft", http.StatusSeeOther)
}

func (s *site) steamPreview(w http.ResponseWriter, r *http.Request, u account.User, p page) {
	showcase, err := s.steam.Preview(r.Context(), u.ID)
	if err != nil {
		s.steamFailure(w, r, u, p, err)
		return
	}
	published, err := s.community.Publication(r.Context(), u.ID, community.KindShowcase, "steam")
	if err != nil && !errors.Is(err, community.ErrNotFound) {
		s.steamFailure(w, r, u, p, err)
		return
	}
	view := steamPage{View: "preview", Showcase: showcase, PublicationVersion: published.Version}
	p.Page, p.Steam = "steam", view
	render(w, http.StatusOK, p)
}

func (s *site) steamPublish(w http.ResponseWriter, r *http.Request, u account.User, p page) {
	if r.PostForm.Get("confirm") != "yes" {
		s.steamFailure(w, r, u, p, steam.ErrInvalid)
		return
	}
	var post community.Post
	err := s.steam.CommitPreview(r.Context(), u.ID, r.PostForm.Get("preview_version"), func(tx pgx.Tx, confirmed steam.Showcase) error {
		showcase := publicShowcase(confirmed)
		if raw := r.PostForm.Get("publication_version"); raw != "" {
			expected, e := strconv.ParseInt(raw, 10, 64)
			if e != nil {
				return steam.ErrInvalid
			}
			showcase.ExpectedVersion = expected
		}
		var err error
		post, err = s.community.PublishShowcaseTx(r.Context(), tx, u.ID, showcase, community.PublishOptions{Topic: confirmed.Topic})
		return err
	})
	if err != nil {
		s.steamFailure(w, r, u, p, err)
		return
	}
	http.Redirect(w, r, "/p/"+post.ID, http.StatusSeeOther)
}

func (s *site) steamFailure(w http.ResponseWriter, r *http.Request, u account.User, p page, err error) {
	var status int
	switch {
	case errors.Is(err, steam.ErrNotConnected):
		status, p.Error = http.StatusConflict, "请先连接 Steam 或启用本机演示。"
	case errors.Is(err, steam.ErrAlreadyLinked):
		status, p.Error = http.StatusConflict, "该 Steam 账号或当前连接已绑定。请核对后重新发起连接。"
	case errors.Is(err, steam.ErrChanged), errors.Is(err, community.ErrConflict):
		status, p.Error = http.StatusConflict, "连接、快照或草稿有更新，请重新打开并确认。"
	case errors.Is(err, steam.ErrInvalid):
		status, p.Error = http.StatusUnprocessableEntity, "请选择有效的游戏或完成发布确认。"
	case errors.Is(err, steam.ErrVerification):
		status, p.Error = http.StatusUnprocessableEntity, "无法确认 Steam 身份。请重新发起连接。"
	case errors.Is(err, steam.ErrUnavailable):
		status, p.Error = http.StatusUnprocessableEntity, "当前没有可发布的选中游戏。"
	case errors.Is(err, steam.ErrUnconfigured):
		status, p.Error = http.StatusServiceUnavailable, "主机尚未配置 Steam Web API。你仍然可以使用本机演示。"
	case errors.Is(err, steam.ErrRateLimited):
		status, p.Error = http.StatusTooManyRequests, "请求过于频繁，请稍后重试。"
	case errors.Is(err, steam.ErrProvider):
		status, p.Error = http.StatusBadGateway, "暂时无法从 Steam 读取数据。可以稍后刷新。"
	default:
		internalError(w)
		return
	}
	s.renderSteam(w, r, u, p, status, nil)
}
