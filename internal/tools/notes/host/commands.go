// Package host binds note commands to a connection's authorized inputs.
package host

import (
	"context"

	"github.com/core607/sandcrab/sdk/go/sb"
)

type Reader interface {
	Index(context.Context, Search) ([]byte, error)
	Read(context.Context, Read) ([]byte, error)
	Inspect(context.Context, struct{}) ([]byte, error)
	Image(context.Context, Image) ([]byte, error)
}

type Search struct {
	Query  string `json:"query"`
	Offset int    `json:"offset" default:"0" description:"Zero-based page start"`
}

type Read struct {
	ID       string `json:"id" sb:"required,positional"`
	Revision string `json:"revision"`
}

type Image struct {
	ID       string `json:"id" sb:"required,positional"`
	Revision string `json:"revision" sb:"required"`
	Index    int    `json:"index" sb:"required" description:"Zero-based attachment index"`
}

func Sources(src Reader, images bool) []sb.Tool {
	tools := []sb.Tool{
		sb.Host(sb.Command{Name: "notes index", Description: "Search titles, descriptions and text; replace index.json with up to 50 summaries"}, src.Index),
		sb.Host(sb.Command{Name: "notes read", Description: "Write one note to input/note.md and return its metadata"}, src.Read),
		sb.Host(sb.Command{Name: "notes inspect", Description: "Write tracked paths and conflicts to input/status.json"}, src.Inspect),
	}
	if images {
		tools = append(tools, sb.Host(sb.Command{Name: "notes image", Description: "Write a current attachment to input/image"}, src.Image))
	}
	return tools
}
