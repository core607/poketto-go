package site

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/core607/poketto-go/internal/account"
	"github.com/core607/poketto-go/internal/notes"
)

const albumDigestLength = 64

type personalAlbum struct {
	Photos      []albumPhoto
	PhotoCount  int
	NoteCount   int
	TotalNotes  int
	SharedCount int
	RefCount    int
}

type albumPhoto struct {
	Digest    string
	ShortID   string
	UpdatedAt time.Time
	Notes     []albumNoteRef
}

type albumNoteRef struct {
	ID        string
	Title     string
	UpdatedAt time.Time
}

func (s *site) registerPersonal(mux *http.ServeMux) {
	mux.HandleFunc("GET /album", s.private(s.album))
}

func (s *site) album(w http.ResponseWriter, r *http.Request, u account.User, p page) {
	list, err := s.notes.List(r.Context(), u.ID)
	if err != nil {
		internalError(w)
		return
	}
	p.Page = "personal"
	p.Personal = buildPersonalAlbum(list)
	render(w, http.StatusOK, p)
}

func buildPersonalAlbum(list []notes.Note) personalAlbum {
	album := personalAlbum{TotalNotes: len(list)}
	if len(list) == 0 {
		return album
	}
	ordered := slices.Clone(list)
	slices.SortStableFunc(ordered, func(a, b notes.Note) int {
		return b.UpdatedAt.Compare(a.UpdatedAt)
	})

	byDigest := make(map[string]int)
	for _, n := range ordered {
		if n.ID == "" || len(n.Attachments) == 0 {
			continue
		}
		ref := albumNoteRef{
			ID:        n.ID,
			Title:     albumNoteTitle(n.Title),
			UpdatedAt: n.UpdatedAt,
		}
		noteHasPhoto := false
		seenInNote := make(map[string]bool, len(n.Attachments))
		for _, digest := range n.Attachments {
			if !isAlbumDigest(digest) || seenInNote[digest] {
				continue
			}
			seenInNote[digest] = true
			noteHasPhoto = true
			album.RefCount++

			idx, exists := byDigest[digest]
			if !exists {
				byDigest[digest] = len(album.Photos)
				album.Photos = append(album.Photos, albumPhoto{
					Digest:    digest,
					ShortID:   digest[:8],
					UpdatedAt: n.UpdatedAt,
					Notes:     []albumNoteRef{ref},
				})
				continue
			}
			if !slices.ContainsFunc(album.Photos[idx].Notes, func(existing albumNoteRef) bool {
				return existing.ID == ref.ID
			}) {
				album.Photos[idx].Notes = append(album.Photos[idx].Notes, ref)
			}
		}
		if noteHasPhoto {
			album.NoteCount++
		}
	}

	album.PhotoCount = len(album.Photos)
	for _, photo := range album.Photos {
		if len(photo.Notes) > 1 {
			album.SharedCount++
		}
	}
	return album
}

func albumNoteTitle(title string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		return "未命名笔记"
	}
	return title
}

func isAlbumDigest(value string) bool {
	if len(value) != albumDigestLength {
		return false
	}
	for i := 0; i < len(value); i++ {
		b := value[i]
		if !(b >= '0' && b <= '9' || b >= 'a' && b <= 'f') {
			return false
		}
	}
	return true
}
