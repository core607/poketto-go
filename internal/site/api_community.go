package site

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/core607/poketto-go/internal/account"
	"github.com/core607/poketto-go/internal/community"
	"github.com/core607/poketto-go/internal/media"
)

func (s *site) registerCommunityAPI(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/feed", s.apiPublic(s.apiFeed))
	mux.HandleFunc("GET /api/search", s.apiPublic(s.apiSearch))
	mux.HandleFunc("GET /api/authors", s.apiPublic(s.apiAuthors))
	mux.HandleFunc("GET /api/games/{appId}", s.apiPublic(s.apiGame))
	mux.HandleFunc("GET /api/posts/{id}", s.apiPublic(s.apiPost))
	mux.HandleFunc("GET /api/posts/{id}/image/{index}", s.optional(s.communityImage))
	mux.HandleFunc("GET /api/users/{username}", s.apiPublic(s.apiUserProfile))
	mux.HandleFunc("GET /api/world/{username}", s.apiPublic(s.apiUserProfile))
	mux.HandleFunc("GET /api/profile", s.apiPrivate(s.apiProfileEditor))
	mux.HandleFunc("GET /api/inbox", s.apiPrivate(s.apiInbox))
	mux.HandleFunc("POST /api/users/{username}/follow", s.apiPrivate(s.apiFollow))
	mux.HandleFunc("POST /api/profile", s.apiPrivate(s.apiUpdateProfile))
	mux.HandleFunc("POST /api/profile/share", s.apiPrivate(s.apiShareProfile))
	mux.HandleFunc("POST /api/inbox/read", s.apiPrivate(s.apiReadInbox))
	mux.HandleFunc("POST /api/posts/{id}/comments/{commentId}/delete", s.apiPrivate(s.apiDeleteComment))
	mux.HandleFunc("POST /api/posts/{id}/comments", s.apiPrivate(s.apiComment))
	mux.HandleFunc("POST /api/posts/{id}/unpublish", s.apiPrivate(s.apiWithdraw))
	mux.HandleFunc("POST /api/posts/{id}/remix", s.apiPrivate(s.apiRemix))
	for _, action := range []string{"save", "like", "repost"} {
		mux.HandleFunc("POST /api/posts/{id}/"+action, s.apiPrivate(s.apiToggle(action)))
	}
}

func apiCommunityError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, community.ErrInvalid), errors.Is(err, media.ErrInvalid):
		apiError(w, 422, "内容有误，请检查后再试。")
	case errors.Is(err, community.ErrConflict):
		apiError(w, 409, "内容已经更新，请刷新并重新确认。")
	case errors.Is(err, community.ErrForbidden):
		apiError(w, 403, "当前不允许此操作。")
	case errors.Is(err, community.ErrNotFound), errors.Is(err, media.ErrNotFound):
		apiError(w, 404, "内容不存在或已撤回。")
	default:
		apiError(w, 503, "社区暂时不可用，请稍后再试。")
	}
}

func communityResult(w http.ResponseWriter, err error) {
	if err != nil {
		apiCommunityError(w, err)
		return
	}
	writeJSON(w, 200, responseMap{"ok": true})
}

func (s *site) apiFeed(w http.ResponseWriter, r *http.Request, u account.User) {
	q := r.URL.Query()
	mode := q.Get("mode")
	if mode == "" {
		mode = community.FeedDiscover
	}
	if (mode == community.FeedSaved || mode == community.FeedFollowing) && u.ID == "" {
		apiError(w, 401, "请先登录。")
		return
	}
	posts, err := s.community.FilteredFeed(r.Context(), u.ID, mode, q.Get("kind"), communityPageNumber(r))
	if err != nil {
		apiCommunityError(w, err)
		return
	}
	authors, works, err := s.community.TopicCounts(r.Context())
	if err != nil {
		apiCommunityError(w, err)
		return
	}
	page := publicPosts(posts, u.ID)
	writeJSON(w, 200, responseMap{"items": page.Items, "more": page.More, "topicAuthors": authors, "topicWorks": works})
}

func (s *site) apiSearch(w http.ResponseWriter, r *http.Request, u account.User) {
	q, number := r.URL.Query().Get("q"), communityPageNumber(r)
	posts, err := s.community.SearchPosts(r.Context(), u.ID, q, number)
	if err != nil {
		apiCommunityError(w, err)
		return
	}
	authors, err := s.community.Authors(r.Context(), u.ID, q, number, false)
	if err != nil {
		apiCommunityError(w, err)
		return
	}
	games, err := s.community.Games(r.Context(), q, number)
	if err != nil {
		apiCommunityError(w, err)
		return
	}
	results := community.Page[publicGameJSON]{Items: make([]publicGameJSON, len(games.Items)), More: games.More}
	for i, g := range games.Items {
		results.Items[i] = publicGame(g)
	}
	writeJSON(w, 200, responseMap{"posts": publicPosts(posts, u.ID), "authors": publicAuthors(authors, u.ID), "games": results})
}

func (s *site) apiAuthors(w http.ResponseWriter, r *http.Request, u account.User) {
	q := r.URL.Query()
	following := q.Get("following") == "1"
	if following && u.ID == "" {
		apiError(w, 401, "请先登录。")
		return
	}
	authors, err := s.community.Authors(r.Context(), u.ID, q.Get("q"), communityPageNumber(r), following)
	if err != nil {
		apiCommunityError(w, err)
		return
	}
	writeJSON(w, 200, publicAuthors(authors, u.ID))
}

func (s *site) apiGame(w http.ResponseWriter, r *http.Request, u account.User) {
	id, err := strconv.ParseUint(r.PathValue("appId"), 10, 32)
	if err != nil || id == 0 {
		apiCommunityError(w, community.ErrNotFound)
		return
	}
	game, posts, err := s.community.GamePosts(r.Context(), u.ID, uint32(id), communityPageNumber(r))
	if err != nil {
		apiCommunityError(w, err)
		return
	}
	writeJSON(w, 200, responseMap{"game": publicGame(game), "posts": publicPosts(posts, u.ID)})
}

func (s *site) apiPost(w http.ResponseWriter, r *http.Request, u account.User) {
	post, err := s.community.GetPost(r.Context(), u.ID, r.PathValue("id"))
	if err != nil {
		apiCommunityError(w, err)
		return
	}
	comments, err := s.community.CommentsPage(r.Context(), post.ID, communityPageNumber(r))
	if err != nil {
		apiCommunityError(w, err)
		return
	}
	result := community.Page[commentJSON]{Items: make([]commentJSON, len(comments.Items)), More: comments.More}
	for i, c := range comments.Items {
		author := identityJSON{Username: c.Username, DisplayName: c.DisplayName, Mine: c.AuthorID == u.ID, IsBot: c.IsBot}
		result.Items[i] = commentJSON{c.ID, author, c.Body, c.CreatedAt, author.Mine || post.OwnerID == u.ID}
	}
	writeJSON(w, 200, responseMap{"post": publicPost(post, u.ID), "comments": result})
}

func (s *site) apiToggle(action string) apiFunc {
	return func(w http.ResponseWriter, r *http.Request, u account.User) {
		var in struct {
			Version int64
			Enabled *bool
		}
		if !readJSON(w, r, &in) {
			return
		}
		if in.Enabled == nil || in.Version < 1 {
			apiCommunityError(w, community.ErrInvalid)
			return
		}
		id := r.PathValue("id")
		var err error
		switch action {
		case "like":
			err = s.community.SetLike(r.Context(), u.ID, id, in.Version, *in.Enabled)
		case "save":
			err = s.community.SetBookmark(r.Context(), u.ID, id, *in.Enabled)
		case "repost":
			err = s.community.SetRepost(r.Context(), u.ID, id, in.Version, *in.Enabled)
		}
		communityResult(w, err)
	}
}

func (s *site) apiComment(w http.ResponseWriter, r *http.Request, u account.User) {
	var in struct {
		Version int64
		Body    string
	}
	if readJSON(w, r, &in) {
		communityResult(w, s.community.AddComment(r.Context(), u.ID, r.PathValue("id"), in.Version, in.Body))
	}
}

func (s *site) apiDeleteComment(w http.ResponseWriter, r *http.Request, u account.User) {
	if readJSON(w, r, &struct{}{}) {
		communityResult(w, s.community.DeleteComment(r.Context(), u.ID, r.PathValue("id"), r.PathValue("commentId")))
	}
}

func (s *site) apiWithdraw(w http.ResponseWriter, r *http.Request, u account.User) {
	var in struct{ Version int64 }
	if readJSON(w, r, &in) {
		communityResult(w, s.community.Unpublish(r.Context(), u.ID, r.PathValue("id"), in.Version))
	}
}

func (s *site) apiRemix(w http.ResponseWriter, r *http.Request, u account.User) {
	var in struct{ Version int64 }
	if !readJSON(w, r, &in) {
		return
	}
	copied, err := s.copyPost(r.Context(), u, r.PathValue("id"), in.Version)
	if err != nil {
		apiCommunityError(w, err)
		return
	}
	writeJSON(w, 200, responseMap{"id": copied.ID})
}

func (s *site) apiFollow(w http.ResponseWriter, r *http.Request, u account.User) {
	var in struct{ Enabled *bool }
	if !readJSON(w, r, &in) {
		return
	}
	if in.Enabled == nil {
		apiCommunityError(w, community.ErrInvalid)
		return
	}
	communityResult(w, s.community.SetFollow(r.Context(), u.ID, r.PathValue("username"), *in.Enabled))
}

func (s *site) apiInbox(w http.ResponseWriter, r *http.Request, u account.User) {
	notices, unread, err := s.community.Inbox(r.Context(), u.ID, r.URL.Query().Get("kind"), communityPageNumber(r))
	if err != nil {
		apiCommunityError(w, err)
		return
	}
	items := make([]noticeJSON, len(notices.Items))
	for i, n := range notices.Items {
		actor := identityJSON{Username: n.Username, DisplayName: n.DisplayName, IsBot: n.IsBot}
		items[i] = noticeJSON{n.ID, n.Kind, actor, n.PostID, n.Title, n.Body, n.CreatedAt, n.Read}
	}
	writeJSON(w, 200, responseMap{"items": items, "more": notices.More, "unread": unread})
}

func (s *site) apiReadInbox(w http.ResponseWriter, r *http.Request, u account.User) {
	var in struct{ ID *string }
	if !readJSON(w, r, &in) {
		return
	}
	if in.ID == nil {
		apiCommunityError(w, community.ErrInvalid)
		return
	}
	communityResult(w, s.community.MarkRead(r.Context(), u.ID, *in.ID))
}
