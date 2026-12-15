package site

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/core607/poketto-go/internal/agents"
	"github.com/core607/poketto-go/internal/media"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const maxTransfer = 1 << 20

type imageSelection struct {
	ID       string `json:"id"`
	Revision string `json:"revision" jsonschema:"Current revision from notebook list or read"`
	Index    *int   `json:"image_index" jsonschema:"Zero-based image position in this revision"`
}

// Resolve the current attachment by position. Neither an arbitrary digest nor
// access to the Markdown history grants access to a removed original.
func (s *site) selectedImage(ctx context.Context, k agents.Key, sel imageSelection) (*mcp.ImageContent, error) {
	if !k.Read || !k.Media {
		return nil, agents.ErrDenied
	}
	n, err := s.notes.Get(ctx, k.Owner, sel.ID, "")
	if err != nil || n.Revision != sel.Revision || sel.Index == nil || *sel.Index < 0 || *sel.Index >= len(n.Attachments) {
		return nil, errors.New("select a current note revision and valid zero-based image index")
	}
	input, _, err := s.media.Open(k.Owner, n.Attachments[*sel.Index])
	if err != nil {
		return nil, errors.New("image unavailable")
	}
	defer input.Close()
	data, err := io.ReadAll(io.LimitReader(input, maxTransfer+1))
	if err != nil {
		return nil, errors.New("image unavailable")
	}
	image, err := s.agentRaster(data)
	if err != nil {
		return nil, err
	}
	if s.keys.Current(ctx, k) != nil {
		return nil, agents.ErrDenied
	}
	return image, nil
}

func (s *site) agentRaster(data []byte) (*mcp.ImageContent, error) {
	if len(data) > maxTransfer {
		return nil, errors.New("image exceeds 1 MiB")
	}
	select {
	case s.uploads <- struct{}{}:
		defer func() { <-s.uploads }()
	default:
		return nil, errors.New("image processing busy")
	}
	mime, err := media.ValidateImage(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("expected a valid PNG, JPEG or GIF")
	}
	return &mcp.ImageContent{MIMEType: mime, Data: data}, nil
}

func imageResult(out responseMap, image *mcp.ImageContent) (*mcp.CallToolResult, responseMap, error) {
	summary, err := json.Marshal(out)
	if err != nil {
		return nil, nil, err
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(summary)}, image}}, out, nil
}

// One inline file is scoped to this reply. Never store an artifact for a
// later unauthenticated fetch or return arbitrary binary as text.
func (s *site) agentArtifact(name string, data []byte, out responseMap) (*mcp.ImageContent, error) {
	if len(data) > maxTransfer {
		return nil, errors.New("artifact exceeds 1 MiB")
	}
	artifact := responseMap{"file": name, "bytes": len(data)}
	out["artifact"] = artifact
	switch strings.ToLower(path.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".gif":
		image, err := s.agentRaster(data)
		if err != nil {
			return nil, err
		}
		artifact["mime_type"] = image.MIMEType
		return image, nil
	default:
		if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
			return nil, errors.New("expected UTF-8 text, .png, .jpg, .jpeg or .gif")
		}
		artifact["mime_type"] = "text/plain"
		artifact["text"] = string(data)
		return nil, nil
	}
}
