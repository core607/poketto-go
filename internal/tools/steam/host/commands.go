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
	Offset int `json:"offset" default:"0" description:"Zero-based page start"`
}

type Achievements struct {
	ID     int64 `json:"app_id" sb:"required,positional"`
	Offset int   `json:"offset" default:"0" description:"Zero-based page start"`
}

func Sources(src Reader) []sb.Tool {
	return []sb.Tool{
		sb.Host(sb.Command{Name: "steam library", Description: "Replace connections/steam/library.json with up to 1000 games from the private snapshot"}, src.Library),
		sb.Host(sb.Command{Name: "steam achievements", Description: "Fetch up to 1000 achievements into connections/steam/achievements.json; may contact Steam"}, src.Achievements),
	}
}
