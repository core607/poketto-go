// Package notes registers local computations on the note snapshot.
package notes

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/core607/poketto-go/internal/tools/guest"
	"github.com/core607/sandcrab/sdk/go/sb"
)

func Group() sb.Group {
	return sb.Group{Name: "notes", Description: "Browse private notes and loaded files"}
}

func Guests() []sb.Tool {
	return []sb.Tool{sb.Guest(sb.Command{
		Name: "notes list", Description: "List loaded Markdown paths and page through index.json. See sb --help for available refresh commands.",
	}, guest.Binary, notes)}
}

type page struct {
	Limit  int `json:"limit" default:"10" description:"Return up to 50 results"`
	Offset int `json:"offset" default:"0" description:"Zero-based position within this index.json"`
}

func notes(_ context.Context, p page) ([]byte, error) {
	if p.Offset < 0 || p.Limit < 1 {
		return nil, errors.New("use a nonnegative offset and a positive limit")
	}
	loaded, _ := filepath.Glob("notes/*.md")
	loaded = slices.DeleteFunc(loaded, func(s string) bool { return strings.EqualFold(filepath.Base(s), "AGENTS.md") })
	out := map[string]any{"loaded": loaded}
	if guest.Available("index.json") {
		var index struct {
			Notes         []json.RawMessage
			Total, Offset int
			More          bool
		}
		if err := guest.Read("index.json", &index); err != nil {
			return nil, err
		}
		start := min(len(index.Notes), p.Offset)
		end := min(len(index.Notes), start+min(p.Limit, 50))
		out["notes"], out["total"] = index.Notes[start:end], len(index.Notes)
		out["offset"], out["more"] = start, end < len(index.Notes)
		out["index_offset"], out["index_total"] = index.Offset, index.Total
		if end == len(index.Notes) && index.More {
			out["next_index_offset"] = index.Offset + end
		}
	} else {
		out["hint"] = "index.json is missing. Check sb --help for refresh commands."
	}
	return json.Marshal(out)
}
