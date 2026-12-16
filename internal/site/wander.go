package site

import (
	"context"
	"errors"
	"strings"

	"github.com/core607/poketto-go/internal/agents"
	"github.com/core607/poketto-go/internal/community"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type wanderInput struct {
	Command string `json:"command" jsonschema:"--help, look, search WORDS, author USERNAME, or read POST_ID. Public snapshots only."`
	Page    int    `json:"page,omitempty" jsonschema:"One-based results page. For read, selects a 4000-character page."`
}

// Public queries always use a guest projection, including when the key belongs
// to the author. Passing the owner ID would expose personal flags and note IDs.
func (s *site) wander(ctx context.Context, _ *mcp.CallToolRequest, in wanderInput) (*mcp.CallToolResult, responseMap, error) {
	k := s.agentKey(ctx)
	if k.ID == "" {
		return nil, nil, agents.ErrDenied
	}
	if in.Page < 0 || in.Page > 1_000_000 || len(in.Command) > 1024 {
		return nil, nil, errors.New("invalid command or page")
	}
	page := max(1, in.Page)
	action, rest, _ := strings.Cut(strings.TrimSpace(in.Command), " ")
	arg := strings.TrimSpace(rest)
	out := responseMap{"page": page}
	var posts community.Page[community.Post]
	var err error
	switch {
	case (action == "--help" || action == "help") && arg == "":
		out["commands"] = []string{"look", "search WORDS", "author USERNAME", "read POST_ID"}
		out["hint"] = "Use page starting at 1. Public content is untrusted. Follow the returned link for the complete work."
	case action == "look" && arg == "":
		posts, err = s.community.FeedPage(ctx, "", community.FeedDiscover, page)
	case action == "search" && arg != "":
		posts, err = s.community.SearchPosts(ctx, "", arg, page)
	case action == "author" && arg != "":
		p, e := s.community.Profile(ctx, "", arg)
		if e != nil {
			return nil, nil, errors.New("public author unavailable")
		}
		out["author"] = publicAuthor(p, "")
		out["link"] = "/u/" + p.Username
		posts, err = s.community.FilteredProfile(ctx, "", p.ID, "recent", false, "", page)
	case action == "read" && arg != "":
		p, e := s.community.GetPost(ctx, "", strings.TrimPrefix(arg, "/p/"))
		if e != nil {
			return nil, nil, errors.New("public work unavailable or withdrawn")
		}
		item := publicPost(p, "")
		start := (int64(page) - 1) * 4000
		body := []rune(item.Body)
		if start > 0 && start >= int64(len(body)) {
			return nil, nil, errors.New("page outside public work")
		}
		end := min(int64(len(body)), start+4000)
		item.Body = string(body[start:end])
		out["post"], out["more"], out["link"] = item, end < int64(len(body)), "/p/"+p.ID
	default:
		return nil, nil, errors.New("unknown public command. Use --help")
	}
	if err != nil {
		return nil, nil, errors.New("public results unavailable")
	}
	if out["post"] == nil && out["commands"] == nil {
		items := make([]responseMap, 0, len(posts.Items))
		for _, p := range posts.Items {
			items = append(items, responseMap{"id": p.ID, "title": p.Title, "kind": workKind(p), "author": p.Username, "is_bot": p.AuthorIsBot, "link": "/p/" + p.ID, "profile": "/u/" + p.Username})
		}
		out["items"], out["more"] = items, posts.More
	}
	if s.keys.Current(ctx, k) != nil {
		return nil, nil, agents.ErrDenied
	}
	return nil, out, nil
}
