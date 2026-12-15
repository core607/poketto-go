package site

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/core607/poketto-go/internal/account"
	"github.com/core607/poketto-go/internal/community"
	"github.com/core607/poketto-go/internal/media"
	"github.com/core607/poketto-go/internal/notes"
)

func (s *site) registerNotesAPI(m *http.ServeMux) {
	m.HandleFunc("GET /api/notes", s.apiPrivate(s.noteList))
	m.HandleFunc("GET /api/notes/{id}", s.apiPrivate(s.noteRead))
	m.HandleFunc("GET /api/notes/{id}/history", s.apiPrivate(s.noteHistory))
	m.HandleFunc("POST /api/notes/save", s.apiPrivate(s.noteSave))
	m.HandleFunc("POST /api/notes/{id}/restore", s.apiPrivate(s.noteRestore))
	m.HandleFunc("POST /api/notes/{id}/publish", s.apiPrivate(s.notePublish))
}
func noteFailure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, notes.ErrNotFound):
		apiError(w, 404, "找不到这篇内容。")
	case errors.Is(err, notes.ErrConflict):
		apiError(w, 409, "另一处修改已保存。当前内容没有覆盖它，请对照新版本。")
	case errors.Is(err, notes.ErrInvalid):
		apiError(w, 422, "请检查标题、正文和版本说明。")
	case errors.Is(err, media.ErrInvalid), errors.Is(err, media.ErrTooLarge):
		apiError(w, 422, "可添加 8 张 PNG、JPEG 或 GIF。每张限 8 MiB、2000 万像素。")
	default:
		apiError(w, 503, "暂时无法确认保存结果，请重新打开查看。")
	}
}
func noteInfo(n notes.Note, p community.Post) responseMap {
	kind := n.Format
	if kind == "" {
		kind = "note"
	}
	if p.Version == 0 {
		p.AllowRepost = true
		p.AllowRemix = true
	}
	return responseMap{"id": n.ID, "title": n.Title, "revision": n.Revision, "kind": kind, "updatedAt": n.UpdatedAt, "attachments": append([]string{}, n.Attachments...), "description": n.Description, "publication": publicationState(p)}
}
func (s *site) noteList(w http.ResponseWriter, r *http.Request, u account.User) {
	all, err := s.notes.Search(r.Context(), u.ID, r.URL.Query().Get("q"))
	if err != nil {
		noteFailure(w, err)
		return
	}
	live, err := s.community.NoteStates(r.Context(), u.ID)
	if err != nil {
		apiCommunityError(w, err)
		return
	}
	items := make([]responseMap, 0, len(all))
	for _, n := range all {
		items = append(items, noteInfo(n, live[n.ID]))
	}
	writeJSON(w, 200, responseMap{"items": items})
}
func (s *site) noteRead(w http.ResponseWriter, r *http.Request, u account.User) {
	n, err := s.notes.Get(r.Context(), u.ID, r.PathValue("id"), r.URL.Query().Get("revision"))
	if err != nil {
		noteFailure(w, err)
		return
	}
	p, err := s.community.Publication(r.Context(), u.ID, community.KindNote, n.ID)
	if err != nil && !errors.Is(err, community.ErrNotFound) {
		apiCommunityError(w, err)
		return
	}
	item := noteInfo(n, p)
	item["body"] = n.Body
	item["credit"] = n.Credit
	writeJSON(w, 200, item)
}
func (s *site) noteHistory(w http.ResponseWriter, r *http.Request, u account.User) {
	versions, err := s.notes.History(r.Context(), u.ID, r.PathValue("id"))
	if err != nil {
		noteFailure(w, err)
		return
	}
	items := make([]responseMap, 0, len(versions))
	for _, v := range versions {
		items = append(items, responseMap{"revision": v.Revision, "message": v.Message, "updatedAt": v.UpdatedAt})
	}
	writeJSON(w, 200, responseMap{"items": items})
}
func (s *site) noteRestore(w http.ResponseWriter, r *http.Request, u account.User) {
	var in struct{ Revision, Expected string }
	if !readJSON(w, r, &in) {
		return
	}
	n, err := s.notes.Restore(r.Context(), u.ID, r.PathValue("id"), in.Revision, in.Expected)
	if err != nil {
		noteFailure(w, err)
		return
	}
	writeJSON(w, 200, responseMap{"id": n.ID, "revision": n.Revision})
}
func (s *site) noteSave(w http.ResponseWriter, r *http.Request, u account.User) {
	select {
	case s.uploads <- struct{}{}:
		defer func() { <-s.uploads }()
	default:
		apiError(w, 429, "正在保存其他图片，请稍后重试。")
		return
	}
	if err := r.ParseMultipartForm(2 << 20); err != nil {
		apiError(w, 400, "无法读取表单，请检查附件大小。")
		return
	}
	defer r.MultipartForm.RemoveAll()
	f := r.PostForm
	n := notes.Note{ID: f.Get("id"), Revision: f.Get("revision"), Title: f.Get("title"), Body: strings.ReplaceAll(f.Get("body"), "\r\n", "\n"), Description: f.Get("description"), Format: f.Get("kind")}
	if n.ID != "" {
		prev, err := s.notes.Get(r.Context(), u.ID, n.ID, "")
		if err != nil {
			noteFailure(w, err)
			return
		}
		if prev.Revision != n.Revision {
			noteFailure(w, notes.ErrConflict)
			return
		}
		n.Credit = prev.Credit
		for _, digest := range prev.Attachments {
			if !slices.Contains(f["remove"], digest) {
				n.Attachments = append(n.Attachments, digest)
			}
		}
	}
	if err := notes.ValidateDraft(n, f.Get("message")); err != nil {
		noteFailure(w, err)
		return
	}
	var err error
	n.Attachments, err = s.upload(u.ID, n.Attachments, r.MultipartForm.File["images"])
	if err != nil {
		noteFailure(w, err)
		return
	}
	if n.Format == "album" && len(n.Attachments) == 0 {
		apiError(w, 422, "请给相册添加照片。")
		return
	}
	saved, err := s.notes.Save(r.Context(), u.ID, n, f.Get("message"))
	if err != nil {
		noteFailure(w, err)
		return
	}
	writeJSON(w, 200, responseMap{"id": saved.ID, "revision": saved.Revision})
}
func (s *site) notePublish(w http.ResponseWriter, r *http.Request, u account.User) {
	var in struct {
		Revision                                string
		Version                                 int64
		Attachments                             []string
		Confirm, AllowRepost, AllowRemix, Topic bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !in.Confirm {
		apiError(w, 422, "请预览并确认本次发布。")
		return
	}
	n, err := s.notes.Get(r.Context(), u.ID, r.PathValue("id"), "")
	if err != nil {
		noteFailure(w, err)
		return
	}
	if n.Revision != in.Revision {
		noteFailure(w, notes.ErrConflict)
		return
	}
	if len(in.Attachments) > len(n.Attachments) {
		apiCommunityError(w, community.ErrInvalid)
		return
	}
	for _, a := range in.Attachments {
		if !slices.Contains(n.Attachments, a) {
			apiCommunityError(w, community.ErrInvalid)
			return
		}
		file, _, err := s.media.Open(u.ID, a)
		if err != nil {
			apiCommunityError(w, err)
			return
		}
		file.Close()
	}
	post, err := s.community.PublishNote(r.Context(), u.ID, community.NoteSnapshot{ID: n.ID, Title: n.Title, Body: n.Body + n.Credit, Credit: n.Credit, Attachments: in.Attachments, Revision: n.Revision}, community.PublishOptions{Format: n.Format, Description: n.Description, AllowRepost: in.AllowRepost, AllowRemix: in.AllowRemix, Topic: in.Topic}, in.Version)
	if err != nil {
		apiCommunityError(w, err)
		return
	}
	writeJSON(w, 200, responseMap{"id": post.ID, "version": post.Version})
}
