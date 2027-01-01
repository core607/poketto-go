package site

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/core607/poketto-go/internal/agents"
	"github.com/core607/poketto-go/internal/sandbox"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type execInput struct {
	OperationID operationID `json:"operation_id,omitempty" jsonschema:"Optional random 32 lowercase hex digits per command. Retry only with the same ID and identical arguments on this connection. Without it every call can run."`
	Command     string      `json:"command,omitempty" jsonschema:"Offline Bash in /workspace. Start with cat AGENTS.md and sb --help. Omit for current permissions."`
	Artifact    string      `json:"artifact,omitempty" jsonschema:"Return one relative path as UTF-8 text or PNG, JPEG or GIF up to 1 MiB after success."`
}

func (s *site) agentExec(ctx context.Context, _ *mcp.CallToolRequest, in execInput) (*mcp.CallToolResult, responseMap, error) {
	k := s.agentKey(ctx)
	if k.ID == "" {
		return nil, nil, agents.ErrDenied
	}
	if in == (execInput{}) {
		return nil, s.grants(ctx, k), nil
	}
	if !s.copies {
		return nil, nil, errors.New("workspace unavailable on this server")
	}
	if !k.Workspace {
		return nil, nil, errors.New("ask the owner to review and save this connection at /agents")
	}
	if strings.TrimSpace(in.Command) == "" || len(in.Command) > sandbox.MaxCommandBytes {
		return nil, nil, errors.New("provide a command up to 8 KiB")
	}
	if in.OperationID == "" {
		return s.execCopy(ctx, k, in)
	}
	return s.execOnce(ctx, k, in, s.execCopy)
}

func (s *site) executionCurrent(ctx context.Context, k agents.Key, steam bool) bool {
	if s.keys.Current(ctx, k) != nil {
		return false
	}
	if steam {
		link, err := s.steam.Connection(ctx, k.Owner)
		return err == nil && link.ID == k.SteamID
	}
	return true
}

// Refresh the guide and manifest for the active runtime on every shell.
// Only an empty volume may receive the initial data snapshot.
func (s *site) workspaceFiles(ctx context.Context, k agents.Key, c *agents.Copy, fresh bool) (map[string][]byte, error) {
	files := map[string][]byte{
		"AGENTS.md":         []byte(copyGuide),
		".sb/commands.json": s.toolbox,
	}
	if s.stageSaves {
		allowed := k
		allowed.SteamID = c.SteamID
		files["AGENTS.md"] = append(files["AGENTS.md"], draftGuide(allowed)...)
	}
	if c.SteamID != "" {
		files["AGENTS.md"] = append(files["AGENTS.md"], `Check connections/steam/library.json for all loaded games. sb games ranks only known lifetime totals on this page.
playtime_minutes is the lifetime total. recent_minutes is separate. Null means unknown. Zero means zero recorded minutes.
Neither in_library nor playtime establishes a purchase.
`...)
	}
	if !fresh {
		return files, nil
	}
	files["README.md"] = []byte("Read AGENTS.md and run sb --help. The host refreshes AGENTS.md and .sb/commands.json each command.\n")
	files[".tmp/AGENTS.md"] = []byte("Private scratch files. Unsaved work expires after 30 idle minutes.\n")
	if c.SteamID != "" {
		raw, err := s.libraryBytes(ctx, k, nil)
		if err != nil {
			return nil, err
		}
		files["connections/steam/library.json"] = raw
		files["connections/steam/AGENTS.md"] = []byte("Private Steam snapshot. Check total, offset, updated and coverage. Missing minutes are unknown. Library membership does not establish purchase. Changes here never update Steam.\n")
	}
	if !k.Read {
		return files, nil
	}
	// Reserve room for the manifest and guides. Charge the exact serialized
	// index and per-file metadata below before admitting each body.
	remaining := sandbox.MaxPreloadBytes - (128 << 10)
	for _, data := range files {
		remaining -= len(data)
	}
	list, bodies, err := s.notes.Preload(ctx, k.Owner, notePageSize, remaining)
	if err != nil {
		return nil, errors.New("could not read notebook")
	}
	index, err := notePage(list, 0)
	if err != nil {
		return nil, err
	}
	files["index.json"], err = json.Marshal(index)
	if err != nil {
		return nil, err
	}
	files["notes/AGENTS.md"] = []byte("Use sb notes for loaded Markdown paths. Keep note IDs and revisions. The index and metadata are snapshots. See sb --help for available refresh commands.\n")
	remaining -= len(files["index.json"]) + len(files["notes/AGENTS.md"])
	metadata := map[string]responseMap{}
	items := index["notes"].([]responseMap)
	for i, body := range bodies {
		n := list[i]
		id := n.ID
		item := items[i]
		item["credit"] = n.Credit
		raw, err := json.Marshal(item)
		if err != nil {
			return nil, err
		}
		size := len(body) + len(raw) + len(id) + 4
		if size > remaining {
			break
		}
		remaining -= size
		name := "notes/" + id + ".md"
		files[name] = body
		metadata[id] = item
		c.Baseline[name] = agents.Baseline{ID: id, Revision: n.Revision, SHA256: fmt.Sprintf("%x", sha256.Sum256(files[name])), Title: n.Title}
	}
	files["notes/metadata.json"], err = json.Marshal(metadata)
	return files, err
}

func (s *site) commandOutput(in execInput, result sandbox.Result) (*mcp.ImageContent, responseMap, error) {
	out := responseMap{"state": result.State, "exit_code": result.ExitCode, "stdout": result.Stdout, "stderr": result.Stderr, "truncated": result.Truncated}
	if in.Artifact == "" {
		return nil, out, nil
	}
	data, ok := result.Files[in.Artifact]
	if !ok || result.State != "succeeded" || result.ExitCode == nil || *result.ExitCode != 0 || result.Truncated {
		return nil, nil, errors.New("command failed or artifact unavailable; nothing saved")
	}
	image, err := s.agentArtifact(in.Artifact, data, out)
	return image, out, err
}
