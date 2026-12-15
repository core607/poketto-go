package site_test

import (
	"testing"

	"github.com/core607/poketto-go/internal/steam"
)

func TestSteamDraftAndPublicationCompareVersions(t *testing.T) {
	base := ownerServer(t)
	user, reader := newBrowser(t, base), newBrowser(t, base)
	user.authenticate(t, "/register", "Curator")
	user.apiPost(t, "/api/steam/demo", args{}, 200)
	type snapshot struct {
		Draft       steam.ShowcaseDraft
		Version     string
		Changed     bool
		Publication struct {
			ID      string
			Version int64
			Active  bool
		}
	}
	current := func() snapshot { return decodeOwner[snapshot](t, user.get(t, "/api/steam", 200).body) }
	draft := current().Draft
	draft.Title = "Summer"
	draft.Description = "Along the coast"
	draft.Reviews = map[uint32]string{draft.AppIDs[0]: "Last train"}
	user.apiPost(t, "/api/steam/draft", draft, 200)
	draft.Title = "Overwrite"
	user.apiPost(t, "/api/steam/draft", draft, 409)
	saved := current()
	if saved.Draft.Title != "Summer" || saved.Draft.Revision == "" {
		t.Fatal("stale draft edit was not rejected")
	}
	publish := args{"version": saved.Version, "confirm": true, "publicationVersion": 0}
	user.apiPost(t, "/api/steam/publish", publish, 200)
	public := current()
	if public.Changed || !public.Publication.Active {
		t.Fatal("publication diverged from its preview")
	}
	path := "/api/posts/" + public.Publication.ID
	includes(t, reader.get(t, path, 200).body, "Summer", "Along the coast", "Last train")
	publish["publicationVersion"] = public.Publication.Version
	user.apiPost(t, path+"/unpublish", args{"version": public.Publication.Version}, 200)
	user.apiPost(t, "/api/steam/publish", publish, 409)
	reader.get(t, path, 404)
	publish["publicationVersion"] = current().Publication.Version
	user.apiPost(t, "/api/steam/publish", publish, 200)
	user.apiPost(t, "/api/steam/revoke", args{"connection": draft.ConnectionID}, 200)
	if !current().Publication.Active {
		t.Fatal("lost management link after disconnect")
	}
}
