// Package steam ranks the loaded page without contacting a provider.
package steam

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/core607/poketto-go/internal/tools/guest"
	"github.com/core607/sandcrab/sdk/go/sb"
)

func Group() sb.Group {
	return sb.Group{Name: "steam", Description: "Explore the linked Steam library"}
}

func Guests() []sb.Tool {
	return []sb.Tool{sb.Guest(sb.Command{Name: "steam games", Description: "Rank the selected Steam snapshot by known playtime"}, guest.Binary, games)}
}

type limit struct {
	Limit int `json:"limit" default:"10" description:"Return up to 50 results"`
}

func games(_ context.Context, p limit) ([]byte, error) {
	var snapshot struct{ Games []json.RawMessage }
	if err := guest.Read("connections/steam/library.json", &snapshot); err != nil {
		return nil, errors.New("cannot read connections/steam/library.json; check sb --help for refresh commands")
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
