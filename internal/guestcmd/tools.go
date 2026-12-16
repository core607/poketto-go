// Package guestcmd describes and implements private offline workspace tools.
// It is built into a separate executable which receives no service credentials.
package guestcmd

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/core607/sandcrab/sdk/go/sb"
)

type limit struct {
	Limit int `json:"limit"`
}

type page struct {
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
}

const guestBinary = "poketto-tools"

// Registry accepts additional commands only from the application. The
// executable in the guest registers no external effects.
func Registry(extra ...sb.Tool) (*sb.Registry, error) {
	n := sb.Arg{Name: "limit", Kind: "int", Default: 10, Description: "Return up to 50 results"}
	commands := []sb.Tool{
		sb.Guest(sb.Command{Name: "status", Description: "Show offline workspace inputs and lifetime"}, guestBinary, status),
		sb.Guest(sb.Command{
			Name:        "notes",
			Description: "List loaded Markdown paths and page through index.json. Use next_index_offset as the offset for a new repo_exec note_index request.",
			Args:        []sb.Arg{n, {Name: "offset", Kind: "int", Default: 0, Description: "Zero-based position within this index.json"}},
		}, guestBinary, notes),
		sb.Guest(sb.Command{Name: "games", Description: "Rank the selected Steam snapshot by known playtime", Args: []sb.Arg{n}}, guestBinary, games),
	}
	return sb.New(append(commands, extra...)...)
}

func available(name string) bool {
	info, err := os.Stat(name)
	return err == nil && info.Mode().IsRegular()
}

func status(_ context.Context, _ struct{}) ([]byte, error) {
	return json.Marshal(map[string]bool{
		"offline": true, "index": available("index.json"), "image": available("input/image"),
		"steam": available("connections/steam/library.json"), "temporary_copy": available(".tmp/AGENTS.md"),
	})
}

func read(name string, target any) error {
	f, err := os.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	const max = 2 << 20
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil || len(b) > max {
		return errors.New("invalid workspace input")
	}
	return json.Unmarshal(b, target)
}

func notes(_ context.Context, p page) ([]byte, error) {
	if p.Offset < 0 || p.Limit < 1 {
		return nil, errors.New("use a nonnegative offset and a positive limit")
	}
	loaded, _ := filepath.Glob("notes/*.md")
	loaded = slices.DeleteFunc(loaded, func(s string) bool { return strings.EqualFold(filepath.Base(s), "AGENTS.md") })
	out := map[string]any{"loaded": loaded}
	if available("index.json") {
		var index struct {
			Notes         []json.RawMessage
			Total, Offset int
			More          bool
		}
		if err := read("index.json", &index); err != nil {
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
		out["hint"] = "Request note_index on entry for the current index."
	}
	return json.Marshal(out)
}

func games(_ context.Context, p limit) ([]byte, error) {
	var snapshot struct{ Games []json.RawMessage }
	if err := read("connections/steam/library.json", &snapshot); err != nil {
		return nil, errors.New("request the Steam snapshot at creation")
	}
	type row struct {
		minutes int
		game    json.RawMessage
	}
	ranked := make([]row, 0, len(snapshot.Games))
	for _, game := range snapshot.Games {
		var g struct {
			Minutes *int `json:"playtime_minutes"`
		}
		if err := json.Unmarshal(game, &g); err != nil {
			return nil, err
		}
		if g.Minutes != nil {
			ranked = append(ranked, row{*g.Minutes, game})
		}
	}
	slices.SortStableFunc(ranked, func(a, b row) int { return cmp.Compare(b.minutes, a.minutes) })
	out := make([]json.RawMessage, min(len(ranked), max(0, min(p.Limit, 50))))
	for i := range out {
		out[i] = ranked[i].game
	}
	return json.Marshal(out)
}
