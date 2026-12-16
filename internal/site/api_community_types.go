package site

import (
	"fmt"
	"strings"
	"time"

	"github.com/core607/poketto-go/internal/community"
)

// Private publication state is returned alongside the owner's editable note.
// Public reads use postJSON and versioned media URLs, never storage digests.
type publicationJSON struct {
	ID             string   `json:"id"`
	Version        int64    `json:"version"`
	Active         bool     `json:"active"`
	SourceID       string   `json:"sourceId"`
	SourceRevision string   `json:"sourceRevision"`
	Kind           string   `json:"kind"`
	Description    string   `json:"description"`
	Attachments    []string `json:"attachments"`
	AllowRepost    bool     `json:"allowRepost"`
	AllowRemix     bool     `json:"allowRemix"`
	Topic          bool     `json:"topic"`
}

func workKind(p community.Post) string {
	if p.Format != "" {
		return p.Format
	}
	if p.Kind == community.KindShowcase {
		return p.Kind
	}
	return community.KindNote
}

func publicationState(p community.Post) publicationJSON {
	return publicationJSON{ID: p.ID, Version: p.Version, Active: p.Active, SourceID: p.SourceID, SourceRevision: p.SourceRevision,
		Kind: workKind(p), Description: p.Description, Attachments: append([]string{}, p.Attachments...),
		AllowRepost: p.AllowRepost, AllowRemix: p.AllowRemix, Topic: p.Topic}
}

type identityJSON struct {
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Mine        bool   `json:"mine"`
	IsBot       bool   `json:"isBot"`
}

type authorJSON struct {
	identityJSON
	Bio        string `json:"bio"`
	WorldTheme string `json:"worldTheme"`
	Followers  int    `json:"followers"`
	Following  int    `json:"following"`
	Followed   bool   `json:"followed"`
	Works      int    `json:"works"`
}

type publicGameJSON struct {
	AppID           uint32 `json:"appId"`
	Name            string `json:"name"`
	PlaytimeMinutes *int   `json:"playtimeMinutes,omitempty"`
	Review          string `json:"review,omitempty"`
}

func publicGame(g community.Game) publicGameJSON {
	return publicGameJSON{g.AppID, g.Name, g.PlaytimeMinutes, g.Review}
}

type postJSON struct {
	ID          string           `json:"id"`
	SourceID    string           `json:"sourceId,omitempty"`
	Version     int64            `json:"version"`
	Kind        string           `json:"kind"`
	Author      authorJSON       `json:"author"`
	Reposter    *identityJSON    `json:"reposter,omitempty"`
	Title       string           `json:"title"`
	Body        string           `json:"body"`
	Description string           `json:"description"`
	Source      string           `json:"source,omitempty"`
	Credit      string           `json:"credit,omitempty"`
	PublishedAt time.Time        `json:"publishedAt"`
	Media       []string         `json:"media"`
	Games       []publicGameJSON `json:"games"`
	Demo        bool             `json:"demo"`
	Topic       bool             `json:"topic"`
	AllowRepost bool             `json:"allowRepost"`
	AllowRemix  bool             `json:"allowRemix"`
	Liked       bool             `json:"liked"`
	Saved       bool             `json:"saved"`
	Reposted    bool             `json:"reposted"`
	Likes       int              `json:"likes"`
	Comments    int              `json:"comments"`
	Reposts     int              `json:"reposts"`
}

func publicPost(p community.Post, viewerID string) postJSON {
	mine := p.OwnerID == viewerID && viewerID != ""
	result := postJSON{
		ID: p.ID, Version: p.Version, Kind: workKind(p),
		Author: authorJSON{
			identityJSON{Username: p.Username, DisplayName: p.DisplayName, Mine: mine, IsBot: p.AuthorIsBot},
			p.AuthorBio, p.AuthorTheme, p.Followers, p.Following, p.Followed, p.Works,
		},
		Title: p.Title, Body: strings.TrimSuffix(p.Body, p.Credit), Description: p.Description,
		Source: p.RemixOf, Credit: p.Credit, PublishedAt: p.PublishedAt, Media: []string{}, Games: []publicGameJSON{}, Demo: p.Demo,
		Topic: p.Topic, AllowRepost: p.AllowRepost, AllowRemix: p.AllowRemix, Liked: p.Liked, Saved: p.Saved, Reposted: p.Reposted,
		Likes: p.Likes, Comments: p.Comments, Reposts: p.Reposts,
	}
	if mine {
		result.SourceID = p.SourceID
	}
	if p.Reposter != "" {
		result.Reposter = &identityJSON{Username: p.Reposter, DisplayName: p.ReposterName, Mine: p.ReposterMine, IsBot: p.ReposterIsBot}
	}
	for i := range p.Attachments {
		result.Media = append(result.Media, fmt.Sprintf("/api/posts/%s/image/%d?v=%d", p.ID, i, p.Version))
	}
	for _, g := range p.Games {
		result.Games = append(result.Games, publicGame(g))
	}
	return result
}

func publicPosts(posts community.Page[community.Post], viewerID string) community.Page[postJSON] {
	out := community.Page[postJSON]{Items: make([]postJSON, len(posts.Items)), More: posts.More}
	for i, p := range posts.Items {
		out.Items[i] = publicPost(p, viewerID)
	}
	return out
}

func publicAuthor(p community.Profile, viewerID string) authorJSON {
	return authorJSON{
		identityJSON{Username: p.Username, DisplayName: p.DisplayName, Mine: p.ID == viewerID, IsBot: p.IsBot},
		p.Bio, p.PublicTheme, p.Followers, p.Following, p.Followed, p.Works,
	}
}

func publicAuthors(authors community.Page[community.Profile], viewerID string) community.Page[authorJSON] {
	out := community.Page[authorJSON]{Items: make([]authorJSON, len(authors.Items)), More: authors.More}
	for i, a := range authors.Items {
		out.Items[i] = publicAuthor(a, viewerID)
	}
	return out
}

type profileJSON struct {
	authorJSON
	Revision     int64                    `json:"revision"`
	WorldEnabled bool                     `json:"worldEnabled"`
	WorldIntro   string                   `json:"worldIntro"`
	WorldOrder   string                   `json:"worldOrder"`
	Manual       bool                     `json:"manual"`
	Posts        community.Page[postJSON] `json:"posts"`
}

func publicProfile(p community.Profile, viewerID string, world bool, posts community.Page[community.Post]) profileJSON {
	result := profileJSON{authorJSON: publicAuthor(p, viewerID), WorldEnabled: p.WorldEnabled, WorldOrder: "recent", Posts: publicPosts(posts, viewerID)}
	if result.Mine {
		result.Revision = p.Revision
	}
	if world || result.Mine {
		result.WorldOrder = p.WorldOrder
		result.WorldIntro = p.WorldIntro
		result.Manual = p.Manual
	}
	if world {
		result.WorldTheme = p.WorldTheme
	}
	return result
}

type settingsJSON struct {
	DisplayName string `json:"displayName"`
	Bio         string `json:"bio"`
	WorldIntro  string `json:"worldIntro"`
	WorldTheme  string `json:"worldTheme"`
	WorldOrder  string `json:"worldOrder"`
}

type commentJSON struct {
	ID        string       `json:"id"`
	Author    identityJSON `json:"author"`
	Body      string       `json:"body"`
	CreatedAt time.Time    `json:"createdAt"`
	CanDelete bool         `json:"canDelete"`
}

type noticeJSON struct {
	ID        string       `json:"id"`
	Kind      string       `json:"kind"`
	Actor     identityJSON `json:"actor"`
	PostID    string       `json:"postId"`
	Title     string       `json:"title"`
	Body      string       `json:"body"`
	CreatedAt time.Time    `json:"createdAt"`
	Read      bool         `json:"read"`
}
