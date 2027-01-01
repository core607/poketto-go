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
	for _, name := range []string{"notes", "games", "steam library", "notes save"} {
		if err := tools.Serve(t.Context(), []string{name}, strings.NewReader("{}"), &bytes.Buffer{}); err == nil || err.Error() != "unknown guest command" {
			t.Fatalf("unexpected entry %s: %v", name, err)
		}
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
	const unknown = `{"playtime_minutes":null,"recent_minutes":88,"total_playtime_status":"unknown"}`
	const zero = `{"playtime_minutes":0,"total_playtime_status":"zero_recorded","purchase_status":"unknown"}`
	const played = `{"playtime_minutes":420,"total_playtime_status":"played","purchase_status":"unknown"}`
	const snapshot = `{"games":[` + unknown + "," + zero + "," + played + "]}"
	if err := os.WriteFile("connections/steam/library.json", []byte(snapshot), 0600); err != nil {
		t.Fatal(err)
	}
	if got := run("steam games", `{"limit":1}`); got != "["+played+"]" {
		t.Fatal(got)
	}
	if got := run("steam games", "{}"); got != "["+played+","+zero+"]" {
		t.Fatal(got)
	}
	if err := os.WriteFile("index.json", []byte(`{"notes":[{"id":"x"},{"id":"y"}],"total":2}`), 0600); err != nil {
		t.Fatal(err)
	}
	if got := run("notes list", `{"offset":1}`); strings.Contains(got, `"x"`) || !strings.Contains(got, `"y"`) {
		t.Fatal(got)
	}
}
