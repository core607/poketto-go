package host

import (
	"context"
	"errors"
	"path"
	"strings"

	"github.com/core607/sandcrab/sdk/go/sb"
)

type Selection struct {
	ID       string    `json:"id"`
	Revision string    `json:"revision"`
	Files    []sb.File `json:"files"`
	Title    string    `json:"title"`
	Message  string    `json:"message"`
	Image    sb.File   `json:"image"`
}

func Save(stage func(context.Context, Selection) ([]byte, error)) sb.Tool {
	return sb.Host(sb.Command{Name: "notes save", Description: "Stage Markdown for a single private commit after a successful command", Args: []sb.Arg{
		{Name: "files", Kind: "file", Positional: true, Required: true, Multiple: true, Description: "One to sixteen Markdown files, 1 MiB each and 4 MiB total"},
		{Name: "id", Kind: "str", Description: "With --revision, edit an existing note by ID after merging"},
		{Name: "revision", Kind: "str", Description: "Latest revision read for --id"},
		{Name: "title", Kind: "str", Description: "Title for a single note. Defaults to existing title or filename"},
		{Name: "message", Kind: "str", Description: "One-line reason for the commit"},
		{Name: "image", Kind: "file", Description: "Optional PNG, JPEG or GIF attachment for a single note"},
	}}, stage)
}

func (p Selection) Validate(maxTransfer int) error {
	if (p.ID == "") != (p.Revision == "") || p.ID != "" && len(p.Files) != 1 {
		return errors.New("use --id and --revision together for a single file")
	}
	if len(p.Files) == 0 || len(p.Files) > 16 || len(p.Files) > 1 && (p.Title != "" || p.Image.Path != "") {
		return errors.New("title and image apply only to a single file")
	}
	names := map[string]bool{}
	total := len(p.Image.Bytes)
	for _, f := range p.Files {
		if f.Path == "README.md" || strings.HasPrefix(f.Path, "input/") || strings.HasPrefix(f.Path, ".sb/") || names[f.Path] || !strings.EqualFold(path.Ext(f.Path), ".md") || strings.EqualFold(path.Base(f.Path), "AGENTS.md") || strings.HasPrefix(f.Path, "connections/") || len(f.Bytes) > maxTransfer {
			return errors.New("select distinct Markdown drafts up to 1 MiB")
		}
		names[f.Path] = true
		total += len(f.Bytes)
	}
	if total > 4<<20 || len(p.Image.Bytes) > maxTransfer || p.Image.Path != "" && len(p.Image.Bytes) == 0 {
		return errors.New("save size limit exceeded")
	}
	return nil
}
