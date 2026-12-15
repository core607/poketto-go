package site

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/core607/poketto-go/internal/account"
	"github.com/core607/poketto-go/internal/community"
)

func (s *site) apiUserProfile(w http.ResponseWriter, r *http.Request, u account.User) {
	world := strings.HasPrefix(r.URL.Path, "/api/world/")
	p, err := s.community.Profile(r.Context(), u.ID, r.PathValue("username"))
	if err != nil {
		apiCommunityError(w, err)
		return
	}
	order := "recent"
	if world {
		if !p.WorldEnabled && u.ID != p.ID {
			apiCommunityError(w, community.ErrNotFound)
			return
		}
		order = cardOrder(p)
	}
	posts, err := s.community.FilteredProfile(r.Context(), u.ID, p.ID, order, world, r.URL.Query().Get("kind"), communityPageNumber(r))
	if err != nil {
		apiCommunityError(w, err)
		return
	}
	writeJSON(w, 200, publicProfile(p, u.ID, world, posts))
}

func (s *site) apiProfileEditor(w http.ResponseWriter, r *http.Request, u account.User) {
	ctx := r.Context()
	p, err := s.community.Profile(ctx, u.ID, u.Username)
	if err != nil {
		apiCommunityError(w, err)
		return
	}
	choices, picks, err := s.community.CardPosts(ctx, u.ID)
	if err != nil {
		apiCommunityError(w, err)
		return
	}
	if !p.Manual {
		picks = nil
	}
	originals := community.Page[community.Post]{Items: choices}
	data := responseMap{"profile": publicProfile(p, u.ID, true, community.Page[community.Post]{}), "picks": picks, "choices": publicPosts(originals, u.ID).Items}
	draft, err := s.community.ProfileDraft(ctx, u.ID)
	if err == nil {
		data["draft"] = settingsJSON(draft)
	} else if !errors.Is(err, community.ErrNotFound) {
		apiCommunityError(w, err)
		return
	}
	writeJSON(w, 200, data)
}

func (s *site) apiUpdateProfile(w http.ResponseWriter, r *http.Request, u account.User) {
	var in struct {
		settingsJSON
		Revision *int64
		Confirm  bool
		Picks    json.RawMessage
	}
	if !readJSON(w, r, &in) {
		return
	}
	// Explicit null follows all public works. An empty array follows none.
	var picks []string
	if !in.Confirm || in.Revision == nil || json.Unmarshal(in.Picks, &picks) != nil {
		apiCommunityError(w, community.ErrInvalid)
		return
	}
	communityResult(w, s.community.UpdatePublicProfile(r.Context(), u.ID, community.ProfileSettings(in.settingsJSON), *in.Revision, picks))
}

func (s *site) apiShareProfile(w http.ResponseWriter, r *http.Request, u account.User) {
	var in struct {
		Revision *int64
		Enabled  *bool
		Confirm  bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !in.Confirm || in.Revision == nil || in.Enabled == nil {
		apiCommunityError(w, community.ErrInvalid)
		return
	}
	communityResult(w, s.community.SetCardSharing(r.Context(), u.ID, *in.Revision, *in.Enabled))
}
