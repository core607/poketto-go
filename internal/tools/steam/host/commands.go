// Package host binds Steam commands to an authorized connection.
package host

import (
	"context"

	"github.com/core607/sandcrab/sdk/go/sb"
)

type Reader interface {
	Library(context.Context, Page) ([]byte, error)
	Achievements(context.Context, Achievements) ([]byte, error)
}

type Page struct {
	Offset int `json:"offset"`
}

type Achievements struct {
	ID     int64 `json:"app_id"`
	Offset int   `json:"offset"`
}

func Sources(src Reader) []sb.Tool {
	offset := sb.Arg{Name: "offset", Kind: "int", Default: 0, Description: "Zero-based page start"}
	appID := sb.Arg{Name: "app_id", Kind: "int", Required: true, Positional: true}
	return []sb.Tool{
		sb.Host(sb.Command{Name: "steam library", Description: "Replace connections/steam/library.json with up to 1000 games from the private snapshot", Args: []sb.Arg{offset}}, src.Library),
		sb.Host(sb.Command{Name: "steam achievements", Description: "Fetch up to 1000 achievements into connections/steam/achievements.json; may contact Steam", Args: []sb.Arg{appID, offset}}, src.Achievements),
	}
}
