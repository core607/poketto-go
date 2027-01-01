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
	Offset int    `json:"offset"`
}

type Read struct {
	ID       string `json:"id"`
	Revision string `json:"revision"`
}

type Image struct {
	ID       string `json:"id"`
	Revision string `json:"revision"`
	Index    int    `json:"index"`
}

func Sources(src Reader, images bool) []sb.Tool {
	offset := sb.Arg{Name: "offset", Kind: "int", Default: 0, Description: "Zero-based page start"}
	id := sb.Arg{Name: "id", Kind: "str", Required: true, Positional: true}
	tools := []sb.Tool{
		sb.Host(sb.Command{Name: "notes index", Description: "Search titles, descriptions and text; replace index.json with up to 50 summaries", Args: []sb.Arg{{Name: "query", Kind: "str"}, offset}}, src.Index),
		sb.Host(sb.Command{Name: "notes read", Description: "Write one note to input/note.md and return its metadata", Args: []sb.Arg{id, {Name: "revision", Kind: "str"}}}, src.Read),
		sb.Host(sb.Command{Name: "notes inspect", Description: "Write tracked paths and conflicts to input/status.json"}, src.Inspect),
	}
	if images {
		tools = append(tools, sb.Host(sb.Command{Name: "notes image", Description: "Write a current attachment to input/image", Args: []sb.Arg{id, {Name: "revision", Kind: "str", Required: true}, {Name: "index", Kind: "int", Required: true, Description: "Zero-based attachment index"}}}, src.Image))
	}
	return tools
}
