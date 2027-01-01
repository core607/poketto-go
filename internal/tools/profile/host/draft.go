package host

import (
	"github.com/core607/poketto-go/internal/tools/draft"
	"github.com/core607/sandcrab/sdk/go/sb"
)

func Group() sb.Group {
	return sb.Group{Name: "profile", Description: "Prepare private profile changes for review"}
}

func Draft(stage draft.Stage) sb.Tool {
	return draft.Tool("profile draft", "Stage a private profile for owner review. Never publishes.", stage)
}
