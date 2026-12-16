package guestcmd

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestOfflineCommands(t *testing.T) {
	t.Chdir(t.TempDir())
	tools, err := Registry()
	if err != nil {
		t.Fatal(err)
	}
	run := func(cmd, args string) string {
		t.Helper()
		var out bytes.Buffer
		if err := tools.Serve(t.Context(), []string{cmd}, strings.NewReader(args), &out); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	if !strings.Contains(run("status", "{}"), `"steam":false`) {
		t.Fatal("wrong inputs")
	}
	if err := os.MkdirAll("connections/steam", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("connections/steam/library.json", []byte(`{"games":[{"playtime_minutes":null},{"playtime_minutes":0},{"playtime_minutes":420}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if got := run("games", `{"limit":1}`); got != `[{"playtime_minutes":420}]` {
		t.Fatal(got)
	}
	if got := run("games", "{}"); got != `[{"playtime_minutes":420},{"playtime_minutes":0}]` {
		t.Fatal(got)
	}
	if err := os.WriteFile("index.json", []byte(`{"notes":[{"id":"x"},{"id":"y"}],"total":2}`), 0600); err != nil {
		t.Fatal(err)
	}
	if got := run("notes", `{"offset":1}`); strings.Contains(got, `"x"`) || !strings.Contains(got, `"y"`) {
		t.Fatal(got)
	}
}
