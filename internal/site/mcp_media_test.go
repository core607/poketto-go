package site_test

import (
	"bytes"

	"image"
	"image/png"

	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func agentImageFixture(t *testing.T) []byte {
	t.Helper()
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 2, 1))); err != nil {
		t.Fatal(err)
	}
	return picture.Bytes()
}

func requireAgentImage(t *testing.T, client *mcp.ClientSession, tool string, input args, want []byte) {
	t.Helper()
	res, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: input})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError || len(res.Content) != 2 {
		t.Fatalf("%s missing image result", tool)
	}
	img, ok := res.Content[1].(*mcp.ImageContent)
	if !ok || img.MIMEType != "image/png" || !bytes.Equal(img.Data, want) {
		t.Fatal("unexpected image type or bytes")
	}
}
