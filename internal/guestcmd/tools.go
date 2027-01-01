// Package guestcmd describes and implements private offline workspace tools.
// It is built into a separate executable which receives no service credentials.
package guestcmd

import (
	"context"
	"encoding/json"

	"github.com/core607/poketto-go/internal/tools/guest"
	"github.com/core607/poketto-go/internal/tools/notes"
	"github.com/core607/poketto-go/internal/tools/steam"
	"github.com/core607/sandcrab/sdk/go/sb"
)

// Registry serves the guest executable. It has no host handlers.
func Registry() (*sb.Registry, error) {
	tools, groups := Tools(true, true)
	return sb.NewWithGroups(groups, tools...)
}

// Tools describes local computations only. A modified manifest or direct
// invocation cannot fetch inputs that the host did not admit.
func Tools(readNotes, steamAccess bool) ([]sb.Tool, []sb.Group) {
	var groups []sb.Group
	commands := []sb.Tool{sb.Guest(sb.Command{Name: "status", Description: "Show available local workspace inputs"}, guest.Binary, status)}
	if readNotes {
		groups = append(groups, notes.Group())
		commands = append(commands, notes.Guests()...)
	}
	if steamAccess {
		groups = append(groups, steam.Group())
		commands = append(commands, steam.Guests()...)
	}
	return commands, groups
}

func status(_ context.Context, _ struct{}) ([]byte, error) {
	return json.Marshal(map[string]bool{
		"offline": true, "index": guest.Available("index.json"), "image": guest.Available("input/image"),
		"steam": guest.Available("connections/steam/library.json"), "temporary_copy": guest.Available(".tmp/AGENTS.md"),
	})
}
