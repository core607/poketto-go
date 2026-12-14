package site

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/core607/poketto-go/internal/account"
	"github.com/core607/poketto-go/internal/community"
	"github.com/core607/poketto-go/internal/media"
)

type communityPage struct {
	Surface, Feed, Viewer, CommentDraft string
	Profile                             community.Profile
	Posts                               []community.Post
	Post                                community.Post
	Comments                            []community.Comment
	Own, HasDraft, ViewingDraft         bool
	Publication                         community.Post
	SelectedImages                      map[string]bool
	Choices                             []community.CardChoice
	Local, More, Design                 bool
	Previous, Next                      string
}

func (s *site) registerCommunity(mux *http.ServeMux) {

	mux.HandleFunc("GET /discover", s.optional(s.discoverCommunity))
	mux.HandleFunc("GET /saved", s.private(s.savedCommunity))
	mux.HandleFunc("GET /u/{username}", s.optional(s.publicCommunityProfile))
	mux.HandleFunc("GET /world/{username}", s.optional(s.worldCommunityProfile))
	mux.HandleFunc("GET /profile", s.private(s.editCommunityProfile))
	mux.HandleFunc("POST /profile", s.private(s.saveCommunityProfile))
	mux.HandleFunc("GET /profile/card", s.private(s.previewCard))
	mux.HandleFunc("POST /profile/card", s.private(s.shareCard))
	mux.HandleFunc("POST /u/{username}/follow", s.private(s.followCommunity))
	mux.HandleFunc("GET /publish/{id}", s.private(s.previewPublication))
	mux.HandleFunc("POST /publish/{id}", s.private(s.publishNote))
	mux.HandleFunc("GET /p/{id}", s.optional(s.communityPost))
	mux.HandleFunc("GET /p/{id}/image/{index}", s.optional(s.communityImage))
	mux.HandleFunc("POST /p/{id}/unpublish", s.private(s.unpublishCommunity))
	mux.HandleFunc("POST /p/{id}/comment", s.private(s.commentCommunity))
	mux.HandleFunc("POST /p/{id}/comments/{comment}/delete", s.private(s.deleteCommunityComment))
	mux.HandleFunc("POST /p/{id}/repost", s.private(s.repostCommunity))
	mux.HandleFunc("POST /p/{id}/bookmark", s.private(s.bookmarkCommunity))
	mux.HandleFunc("POST /p/{id}/remix", s.private(s.remixCommunity))
}

func renderCommunity(w http.ResponseWriter, status int, p page, data communityPage) {
	p.Page, p.Community = "community", data
	p.Nav, p.Title = "discover", "发现"
	switch data.Surface {
	case "profile-editor":
		p.Nav, p.Title = "profile", "编辑主页"
	case "share":
		p.Nav, p.Title = "profile", "分享名片"
	case "profile", "world":
		p.Title = data.Profile.DisplayName
		if data.Own && !p.World {
			p.Nav = "profile"
		}
	case "post":
		p.Title = data.Post.Title
	case "publish":
		p.Nav, p.Title = "", "发布预览"
	case "feed":
		if data.Feed == "saved" {
			p.Nav, p.Title = "saved", "我的收藏"
		}
	}
	render(w, status, p)
}

func communityError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, community.ErrNotFound), errors.Is(err, media.ErrNotFound):
		http.NotFound(w, r)
	case errors.Is(err, community.ErrInvalid), errors.Is(err, media.ErrInvalid):
		http.Error(w, "提交内容有误，请返回页面检查。", http.StatusUnprocessableEntity)
	case errors.Is(err, community.ErrForbidden):
		http.Error(w, "当前作品不允许此操作。", http.StatusForbidden)
	case errors.Is(err, community.ErrConflict):
		http.Error(w, "内容已有更新，请刷新并确认后再试。", http.StatusConflict)
	default:
		internalError(w)
	}
}

func (s *site) discoverCommunity(w http.ResponseWriter, r *http.Request, u account.User, p page) {
	mode := community.FeedDiscover
	if r.URL.Query().Get("feed") == community.FeedFollowing {
		mode = community.FeedFollowing
	}
	s.communityFeed(w, r, u, p, mode)
}

func (s *site) savedCommunity(w http.ResponseWriter, r *http.Request, u account.User, p page) {
	s.communityFeed(w, r, u, p, community.FeedSaved)
}

func (s *site) communityFeed(w http.ResponseWriter, r *http.Request, u account.User, p page, mode string) {
	number := communityPageNumber(r)
	posts, err := s.community.FeedPage(r.Context(), u.ID, mode, number)
	if err != nil {
		communityError(w, r, err)
		return
	}
	if r.URL.Query().Get("result") == "unpublished" {
		p.Notice = "作品已撤回。原有私人笔记及版本仍保留。"
	}
	params := make(url.Values)
	if mode == community.FeedFollowing {
		params.Set("feed", mode)
	}
	previous, next := communityPaging(r.URL.Path, "", params, number, posts.More)
	renderCommunity(w, http.StatusOK, p, communityPage{
		Surface: "feed", Feed: mode, Viewer: u.ID, Posts: posts.Items, Previous: previous, Next: next,
	})
}

func (s *site) publicCommunityProfile(w http.ResponseWriter, r *http.Request, u account.User, p page) {
	s.showCommunityProfile(w, r, u, p, false)
}

func (s *site) worldCommunityProfile(w http.ResponseWriter, r *http.Request, u account.User, p page) {
	s.showCommunityProfile(w, r, u, p, true)
}

func (s *site) showCommunityProfile(w http.ResponseWriter, r *http.Request, u account.User, p page, world bool) {
	profile, err := s.community.Profile(r.Context(), u.ID, r.PathValue("username"))
	if err != nil {
		communityError(w, r, err)
		return
	}
	surface, order := "profile", "recent"
	if world {
		if !profile.WorldEnabled {
			if u.ID != "" && u.ID == profile.ID {
				http.Redirect(w, r, "/profile/card", http.StatusSeeOther)
				return
			}
			http.NotFound(w, r)
			return
		}
		surface, order = "world", cardOrder(profile)
	}
	number := communityPageNumber(r)
	posts, err := s.community.ProfilePosts(r.Context(), u.ID, profile.ID, order, world, number)
	if err != nil {
		communityError(w, r, err)
		return
	}
	p.World = world
	if !world && profile.ID == u.ID {
		switch r.URL.Query().Get("result") {
		case "saved":
			p.Notice = "主页已更新。"
		case "stopped":
			if !profile.WorldEnabled {
				p.Notice = "已停止分享名片，社区主页和已发布的作品仍然可见。"
			}
		}
	}
	previous, next := communityPaging(r.URL.Path, "", make(url.Values), number, posts.More)
	renderCommunity(w, http.StatusOK, p, communityPage{
		Surface: surface, Viewer: u.ID, Profile: profile, Posts: posts.Items, Own: profile.ID == u.ID,
		Previous: previous, Next: next,
	})
}

func cardOrder(p community.Profile) string {
	if p.Manual {
		return "selected"
	}
	return p.WorldOrder
}

// The preview always uses the signed-in owner's public selections. It never
// reads a pending agent draft, even when no shared profile exists yet.
func (s *site) previewCard(w http.ResponseWriter, r *http.Request, u account.User, p page) {
	ctx := r.Context()
	profile, err := s.community.Profile(ctx, u.ID, u.Username)
	if err != nil {
		communityError(w, r, err)
		return
	}
	posts, err := s.community.ProfilePosts(ctx, "", u.ID, cardOrder(profile), true, 1)
	if err != nil {
		communityError(w, r, err)
		return
	}
	_, err = s.community.ProfileDraft(ctx, u.ID)
	if err != nil && !errors.Is(err, community.ErrNotFound) {
		communityError(w, r, err)
		return
	}
	renderCommunity(w, http.StatusOK, p, communityPage{
		Surface: "share", Own: true, Profile: profile, HasDraft: err == nil, Local: s.publicHost == "",
		Posts: posts.Items, More: posts.More,
	})
}

func (s *site) shareCard(w http.ResponseWriter, r *http.Request, u account.User, p page) {
	revision, err := strconv.ParseInt(r.PostForm.Get("revision"), 10, 64)
	action := r.PostForm.Get("sharing")
	if err != nil || (action != "share" && action != "stop") {
		communityError(w, r, community.ErrInvalid)
		return
	}
	if err := s.community.SetCardSharing(r.Context(), u.ID, revision, action == "share"); err != nil {
		communityError(w, r, err)
		return
	}
	if action == "stop" {
		http.Redirect(w, r, "/u/"+u.Username+"?result=stopped", http.StatusSeeOther)
		return
	}
	if r.Header.Get("Accept") == "application/json" {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"url": p.Origin + "/world/" + u.Username, "revision": strconv.FormatInt(revision+1, 10)})
		return
	}
	http.Redirect(w, r, "/profile/card", http.StatusSeeOther)
}

func (s *site) editCommunityProfile(w http.ResponseWriter, r *http.Request, u account.User, p page) {
	ctx := r.Context()
	profile, err := s.community.Profile(ctx, u.ID, u.Username)
	if err != nil {
		communityError(w, r, err)
		return
	}
	draft, err := s.community.ProfileDraft(ctx, u.ID)
	if err != nil && !errors.Is(err, community.ErrNotFound) {
		communityError(w, r, err)
		return
	}
	data := communityPage{Surface: "profile-editor", Viewer: u.ID, Profile: profile, HasDraft: err == nil}
	data.Design = r.URL.Query().Get("card") == "1"
	data.ViewingDraft = data.HasDraft && r.URL.Query().Get("draft") == "1"
	if data.ViewingDraft {
		data.Profile.ProfileSettings = draft
	}
	data.Choices, err = s.community.CardChoices(ctx, u.ID)
	if err != nil {
		communityError(w, r, err)
		return
	}
	renderCommunity(w, http.StatusOK, p, data)
}

func (s *site) saveCommunityProfile(w http.ResponseWriter, r *http.Request, u account.User, _ page) {
	f := r.PostForm
	expected, err := strconv.ParseInt(f.Get("revision"), 10, 64)
	if err != nil {
		communityError(w, r, community.ErrInvalid)
		return
	}
	settings := community.ProfileSettings{
		DisplayName: f.Get("name"), Bio: f.Get("bio"),
		WorldIntro: f.Get("world_intro"), WorldTheme: f.Get("theme"), WorldOrder: f.Get("order"),
	}
	var picks []string
	switch f.Get("selection") {
	case "selected":
		picks = append([]string{}, f["pick"]...)
	case "all":
	default:
		communityError(w, r, community.ErrInvalid)
		return
	}
	if err := s.community.UpdateProfile(r.Context(), u.ID, settings, expected, picks); err != nil {
		communityError(w, r, err)
		return
	}
	http.Redirect(w, r, "/u/"+u.Username+"?result=saved", http.StatusSeeOther)
}

func (s *site) followCommunity(w http.ResponseWriter, r *http.Request, u account.User, _ page) {
	target := r.PathValue("username")
	enabled, ok := communityToggle(r)
	if !ok {
		communityError(w, r, community.ErrInvalid)
		return
	}
	if err := s.community.SetFollow(r.Context(), u.ID, target, enabled); err != nil {
		communityError(w, r, err)
		return
	}
	http.Redirect(w, r, "/u/"+target, http.StatusSeeOther)
}

func (s *site) communityPost(w http.ResponseWriter, r *http.Request, u account.User, p page) {
	s.renderCommunityPost(w, r, u, p, http.StatusOK, "")
}

func (s *site) renderCommunityPost(w http.ResponseWriter, r *http.Request, u account.User, p page, status int, draft string) {
	post, err := s.community.GetPost(r.Context(), u.ID, r.PathValue("id"))
	if err != nil {
		communityError(w, r, err)
		return
	}
	number := communityPageNumber(r)
	comments, err := s.community.CommentsPage(r.Context(), post.ID, number)
	if err != nil {
		communityError(w, r, err)
		return
	}
	if r.URL.Query().Get("result") == "published" {
		p.Notice = "作品已发布，可以分享这个链接。"
	}
	previous, next := communityPaging("/p/"+post.ID, "discussion", make(url.Values), number, comments.More)
	renderCommunity(w, status, p, communityPage{
		Surface: "post", Viewer: u.ID, Post: post, Comments: comments.Items, Own: post.OwnerID == u.ID, CommentDraft: draft,
		Previous: previous, Next: next,
	})
}

func (s *site) communityImage(w http.ResponseWriter, r *http.Request, _ account.User, _ page) {
	index, err := strconv.Atoi(r.PathValue("index"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	version, err := strconv.ParseInt(r.URL.Query().Get("v"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	owner, digest, err := s.community.PublicAttachment(r.Context(), r.PathValue("id"), version, index)
	if err != nil {
		communityError(w, r, err)
		return
	}
	f, kind, err := s.media.Open(owner, digest)
	if err != nil {
		communityError(w, r, err)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	http.ServeContent(w, r, "image", time.Time{}, f)
}

func communityToggle(r *http.Request) (bool, bool) {
	value := r.PostForm.Get("enabled")
	return value == "1", value == "1" || value == "0"
}

func publicVersion(r *http.Request) int64 {
	version, _ := strconv.ParseInt(r.PostForm.Get("version"), 10, 64)
	return version
}

func (s *site) commentCommunity(w http.ResponseWriter, r *http.Request, u account.User, p page) {
	id, body := r.PathValue("id"), r.PostForm.Get("body")
	err := s.community.AddComment(r.Context(), u.ID, id, publicVersion(r), body)
	if errors.Is(err, community.ErrInvalid) || errors.Is(err, community.ErrConflict) {
		p.Error = "请填写评论（最多 1000 字），并确认当前作品版本。"
		status := http.StatusUnprocessableEntity
		if errors.Is(err, community.ErrConflict) {
			status = http.StatusConflict
		}
		s.renderCommunityPost(w, r, u, p, status, body)
		return
	}
	if err != nil {
		communityError(w, r, err)
		return
	}
	http.Redirect(w, r, "/p/"+id+"#discussion", http.StatusSeeOther)
}

func (s *site) deleteCommunityComment(w http.ResponseWriter, r *http.Request, u account.User, _ page) {
	id := r.PathValue("id")
	if err := s.community.DeleteComment(r.Context(), u.ID, id, r.PathValue("comment")); err != nil {
		communityError(w, r, err)
		return
	}
	http.Redirect(w, r, "/p/"+id+"#discussion", http.StatusSeeOther)
}

func (s *site) repostCommunity(w http.ResponseWriter, r *http.Request, u account.User, _ page) {
	id := r.PathValue("id")
	enabled, ok := communityToggle(r)
	if !ok {
		communityError(w, r, community.ErrInvalid)
		return
	}
	if err := s.community.SetRepost(r.Context(), u.ID, id, publicVersion(r), enabled); err != nil {
		communityError(w, r, err)
		return
	}
	http.Redirect(w, r, "/p/"+id, http.StatusSeeOther)
}

func (s *site) bookmarkCommunity(w http.ResponseWriter, r *http.Request, u account.User, _ page) {
	id := r.PathValue("id")
	enabled, ok := communityToggle(r)
	if !ok {
		communityError(w, r, community.ErrInvalid)
		return
	}
	if err := s.community.SetBookmark(r.Context(), u.ID, id, enabled); err != nil {
		communityError(w, r, err)
		return
	}
	path := "/p/" + id
	if r.PostForm.Get("from") == "saved" {
		path = "/saved"
	}
	http.Redirect(w, r, path, http.StatusSeeOther)
}

func communityPageNumber(r *http.Request) int {
	number, err := strconv.Atoi(r.URL.Query().Get("page"))
	if err != nil || number < 1 || number > 1_000_000 {
		return 1
	}
	return number
}

func communityPaging(path, fragment string, params url.Values, number int, more bool) (previous, next string) {
	link := func(page int) string {
		params.Set("page", strconv.Itoa(page))
		return (&url.URL{Path: path, RawQuery: params.Encode(), Fragment: fragment}).String()
	}
	if number > 1 {
		previous = link(number - 1)
	}
	if number < 1_000_000 && more {
		next = link(number + 1)
	}
	return
}
