package host

import (
	"github.com/core607/poketto-go/internal/tools/draft"
	"github.com/core607/sandcrab/sdk/go/sb"
)

func Draft(stage draft.Stage) sb.Tool {
	return draft.Tool("steam draft", "Stage a private Steam showcase for owner review. Never publishes.", stage)
}
