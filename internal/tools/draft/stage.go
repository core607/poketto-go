// Package draft validates staged JSON file sizes before owner review.
package draft

import (
	"context"
	"errors"

	"github.com/core607/sandcrab/sdk/go/sb"
)

type Stage func([]byte) ([]byte, error)

func Tool(name, description string, stage Stage) sb.Tool {
	type input struct {
		File sb.File `json:"file" sb:"required,positional" description:"JSON up to 32 KiB. See AGENTS.md for fields."`
	}
	return sb.Host(sb.Command{Name: name, Description: description}, func(_ context.Context, in input) ([]byte, error) {
		if len(in.File.Bytes) == 0 || len(in.File.Bytes) > 32<<10 {
			return nil, errors.New("select a JSON draft up to 32 KiB")
		}
		return stage(in.File.Bytes)
	})
}
