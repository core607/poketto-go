package site

import (
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/core607/poketto-go/internal/account"
	"github.com/core607/poketto-go/internal/media"
	"github.com/core607/poketto-go/internal/notes"
)

func (s *site) index(w http.ResponseWriter, r *http.Request, u account.User, p page) {
	list, err := s.notes.List(r.Context(), u.ID)
	if err != nil {
		internalError(w)
		return
	}
	p.Page, p.Notes = "home", list
	render(w, http.StatusOK, p)
}

func (s *site) edit(w http.ResponseWriter, r *http.Request, u account.User, p page) {
	p.Page = "edit"
	if id := r.PathValue("id"); id != "" {
		n, err := s.notes.Get(r.Context(), u.ID, id, "")
		if err != nil {
			noteError(w, r, err)
			return
		}
		p.Note = n
		switch r.URL.Query().Get("result") {
		case "saved":
			p.Notice = "笔记已保存。"
		case "restored":
			p.Notice = "已恢复为新版本，原有记录都保留着。"
		}
	}
	render(w, http.StatusOK, p)
}

func (s *site) history(w http.ResponseWriter, r *http.Request, u account.User, p page) {
	id := r.PathValue("id")
	versions, err := s.notes.History(r.Context(), u.ID, id)
	if err != nil {
		noteError(w, r, err)
		return
	}
	p.Page, p.Versions, p.Expected = "history", versions, versions[0].Revision
	revision := r.URL.Query().Get("revision")
	if revision == "" {
		revision = p.Expected
	}
	n, err := s.notes.Get(r.Context(), u.ID, id, revision)
	if err != nil {
		noteError(w, r, err)
		return
	}
	p.Note = n
	render(w, http.StatusOK, p)
}

func (s *site) restore(w http.ResponseWriter, r *http.Request, u account.User, _ page) {
	f := r.PostForm
	n, err := s.notes.Restore(r.Context(), u.ID, f.Get("id"), f.Get("revision"), f.Get("expected"))
	if err != nil {
		noteError(w, r, err)
		return
	}
	http.Redirect(w, r, "/notes/"+n.ID+"?result=restored", http.StatusSeeOther)
}

func noteError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, notes.ErrInvalid), errors.Is(err, notes.ErrNotFound):
		http.NotFound(w, r)
	case errors.Is(err, notes.ErrConflict):
		http.Error(w, "笔记有更新，请先查看最新版本。", http.StatusConflict)
	default:
		internalError(w)
	}
}

func (s *site) save(w http.ResponseWriter, r *http.Request, u account.User, p page) {
	f := r.PostForm
	p.Page, p.Message = "edit", f.Get("message")
	p.Note = notes.Note{ID: f.Get("id"), Revision: f.Get("revision"), Title: f.Get("title"), Body: strings.ReplaceAll(f.Get("body"), "\r\n", "\n")}
	// Attachment IDs come from the authorized prior version or a new upload.
	// Form values can only remove references, never introduce another one.
	if p.Note.ID != "" {
		prior, err := s.notes.Get(r.Context(), u.ID, p.Note.ID, "")
		if err != nil {
			noteError(w, r, err)
			return
		}
		if prior.Revision != p.Note.Revision {
			stale(w, p)
			return
		}
		p.Note.UpdatedAt = prior.UpdatedAt
		p.Note.Attachments = prior.Attachments
		p.Note.Credit = prior.Credit
		p.Note.Description, p.Note.Format = prior.Description, prior.Format
	}
	next := p.Note
	next.Attachments = nil
	for _, digest := range p.Note.Attachments {
		if !slices.Contains(f["remove"], digest) {
			next.Attachments = append(next.Attachments, digest)
		}
	}
	if err := notes.ValidateDraft(next, p.Message); err != nil {
		p.Error = "请填写标题。标题和保存说明各限 200 字，正文限 1 MiB。如有新增图片，请重新选择。"
		render(w, http.StatusUnprocessableEntity, p)
		return
	}
	var err error
	next.Attachments, err = s.upload(u.ID, next.Attachments, r.MultipartForm.File["images"])
	switch {
	case errors.Is(err, media.ErrInvalid), errors.Is(err, media.ErrTooLarge):
		p.Error = "请重新选择有效的 PNG、JPEG 或 GIF 图片。最多 8 张，每张不超过 8 MiB 和 2,000 万像素。"
		render(w, http.StatusUnprocessableEntity, p)
		return
	case err != nil:
		internalError(w)
		return
	}
	saved, err := s.notes.Save(r.Context(), u.ID, next, p.Message)
	switch {
	case err == nil:
		http.Redirect(w, r, "/notes/"+saved.ID+"?result=saved", http.StatusSeeOther)
	case errors.Is(err, notes.ErrConflict):
		stale(w, p)
	default:
		noteError(w, r, err)
	}
}

func stale(w http.ResponseWriter, p page) {
	p.Error = "这篇笔记已有新版本，未覆盖。请复制下方内容，再打开最新版本。"
	render(w, http.StatusConflict, p)
}

func (s *site) upload(owner string, existing []string, parts []*multipart.FileHeader) ([]string, error) {
	if len(parts) == 0 {
		return existing, nil
	}
	if len(existing)+len(parts) > notes.MaxAttachments {
		return nil, media.ErrInvalid
	}
	inputs := make([]io.Reader, 0, len(parts))
	for _, file := range parts {
		if file.Size > media.MaxBytes {
			return nil, media.ErrTooLarge
		}
		input, err := file.Open()
		if err != nil {
			return nil, err
		}
		defer input.Close()
		inputs = append(inputs, input)
	}
	digests, err := s.media.PutAll(owner, inputs)
	if err != nil {
		return nil, err
	}
	for _, digest := range digests {
		if !slices.Contains(existing, digest) {
			existing = append(existing, digest)
		}
	}
	return existing, nil
}

func (s *site) image(w http.ResponseWriter, r *http.Request, u account.User, _ page) {
	f, kind, err := s.media.Open(u.ID, r.PathValue("digest"))
	if errors.Is(err, media.ErrNotFound) || errors.Is(err, media.ErrInvalid) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		internalError(w)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	http.ServeContent(w, r, "image", time.Time{}, f)
}
