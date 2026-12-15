package site

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"

	"github.com/core607/poketto-go/internal/account"
	"github.com/core607/poketto-go/internal/community"
	"github.com/core607/poketto-go/internal/notes"
)

func (s *site) previewPublication(w http.ResponseWriter, r *http.Request, u account.User, p page) {
	note, err := s.notes.Get(r.Context(), u.ID, r.PathValue("id"), "")
	if err != nil {
		noteError(w, r, err)
		return
	}
	state, err := s.community.Publication(r.Context(), u.ID, community.KindNote, note.ID)
	if err != nil && !errors.Is(err, community.ErrNotFound) {
		communityError(w, r, err)
		return
	}
	if state.Version == 0 {
		state.AllowRepost, state.AllowRemix = true, true
	}
	selected := make(map[string]bool, len(state.Attachments))
	for _, digest := range state.Attachments {
		selected[digest] = true
	}
	note.Body += note.Credit
	if len(note.Body) > notes.MaxBodyBytes {
		p.Error = "正文加上来源署名超过 1 MiB。请缩短正文后再发布。"
	}
	p.Note = note
	renderCommunity(w, http.StatusOK, p, communityPage{
		Surface: "publish", Viewer: u.ID, Publication: state, SelectedImages: selected,
	})
}

func (s *site) publishNote(w http.ResponseWriter, r *http.Request, u account.User, _ page) {
	ctx := r.Context()
	note, err := s.notes.Get(ctx, u.ID, r.PathValue("id"), "")
	if err != nil {
		noteError(w, r, err)
		return
	}
	if note.Revision != r.PostForm.Get("revision") {
		communityError(w, r, community.ErrConflict)
		return
	}
	expected, err := strconv.ParseInt(r.PostForm.Get("version"), 10, 64)
	if err != nil {
		communityError(w, r, community.ErrInvalid)
		return
	}
	submitted := r.PostForm["include_image"]
	attachments := make([]string, 0, len(note.Attachments))
	for _, digest := range note.Attachments {
		if slices.Contains(submitted, digest) {
			attachments = append(attachments, digest)
		}
	}
	if len(attachments) != len(submitted) {
		communityError(w, r, community.ErrInvalid)
		return
	}
	for _, digest := range attachments {
		file, _, err := s.media.Open(u.ID, digest)
		if err != nil {
			communityError(w, r, err)
			return
		}
		file.Close()
	}
	if len(note.Body)+len(note.Credit) > notes.MaxBodyBytes {
		http.Error(w, "请为来源署名预留空间，缩短正文后再发布。", http.StatusUnprocessableEntity)
		return
	}
	note.Body += note.Credit
	snapshot := community.NoteSnapshot{ID: note.ID, Revision: note.Revision, Title: note.Title, Body: note.Body, Credit: note.Credit, Attachments: attachments}
	opts := community.PublishOptions{
		Format: note.Format, Description: note.Description, Topic: r.PostForm.Get("topic") == "on",
		AllowRepost: r.PostForm.Get("no_repost") != "1",
		AllowRemix:  r.PostForm.Get("no_remix") != "1",
	}
	post, err := s.community.PublishNote(ctx, u.ID, snapshot, opts, expected)
	if err != nil {
		communityError(w, r, err)
		return
	}
	http.Redirect(w, r, "/p/"+post.ID+"?result=published", http.StatusSeeOther)
}

func (s *site) unpublishCommunity(w http.ResponseWriter, r *http.Request, u account.User, _ page) {
	err := s.community.Unpublish(r.Context(), u.ID, r.PathValue("id"), publicVersion(r))
	if err != nil {
		communityError(w, r, err)
		return
	}
	http.Redirect(w, r, "/discover?result=unpublished", http.StatusSeeOther)
}

func (s *site) remixCommunity(w http.ResponseWriter, r *http.Request, u account.User, _ page) {
	copied, err := s.copyPost(r.Context(), u, r.PathValue("id"), publicVersion(r))
	if err != nil {
		communityError(w, r, err)
		return
	}
	http.Redirect(w, r, "/notes/"+copied.ID, http.StatusSeeOther)
}

func (s *site) copyPost(ctx context.Context, u account.User, id string, version int64) (notes.Note, error) {
	var copied notes.Note
	err := s.community.WithRemix(ctx, u.ID, id, version, func(source community.Post) error {
		note := notes.Note{Title: source.Title, Body: source.Body, Format: source.Format, Description: source.Description}
		// Keep attribution outside the editable body, including at the body byte limit.
		note.Credit = fmt.Sprintf("\n\n---\n来源：[@%s · 公开版本 %d](/p/%s)\n", source.Username, source.Version, source.ID)
		for _, digest := range source.Attachments {
			if err := ctx.Err(); err != nil {
				return err
			}
			input, _, err := s.media.Open(source.OwnerID, digest)
			if err != nil {
				return err
			}
			copiedDigest, err := s.media.Put(u.ID, input)
			input.Close()
			if err != nil {
				return err
			}
			if copiedDigest != digest {
				return errors.New("public attachment content no longer matches its digest")
			}
			note.Attachments = append(note.Attachments, copiedDigest)
		}
		var err error
		copied, err = s.notes.Save(ctx, u.ID, note, fmt.Sprintf("Remix from @%s public version %d /p/%s", source.Username, source.Version, source.ID))
		return err
	})
	return copied, err
}
