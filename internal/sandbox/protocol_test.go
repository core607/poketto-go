package sandbox

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
)

const epoch = "24885a08-3d20-4837-ad32-2230b8b9c3a7"

type fakeService struct {
	t            *testing.T
	network      any
	hostCalls    any
	runState     string
	snapshot     map[string][]byte
	snapshotFail string
	cleanupFails bool
	denySession  bool
	postCommand  func()
	mu           sync.Mutex
	steps        []string
	sessionID    string
	runID        string
}

func (f *fakeService) connect() *Client {
	server := httptest.NewServer(http.HandlerFunc(f.handle))
	f.t.Cleanup(server.Close)
	return &Client{protocol: protocol{http: server.Client(), base: server.URL},
		profile: "poketto"}
}

func (f *fakeService) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
		f.t.Error("adapter sent credentials")
	}
	write := func(status int, data any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(data)
	}
	read := func() map[string]any {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			f.t.Error(err)
		}
		return body
	}
	sessionPath := "/v1/sessions/" + f.sessionID
	runPath := "/v1/runs/" + f.runID
	switch r.Method + " " + r.URL.Path {
	case "GET /v1/info":
		f.steps = append(f.steps, "info")
		write(200, map[string]any{
			"apiVersion": 1, "releaseVersion": supportedRelease, "serverId": epoch,
			"capabilities": []string{"runs", "sessions", "files"}, "files": map[string]any{"available": true},
			"profiles": map[string]any{
				"poketto": map[string]any{"network": f.network, "hostCalls": f.hostCalls, "transferBytes": 2 << 20,
					"sessionTtlMillis": 60_000, "timeoutMillis": 20_000, "outputLimitBytes": 128 << 10},
				"online": map[string]any{"network": map[string]any{"allow": []string{"example.com"}}},
			},
		})
	case "POST /v1/sessions":
		f.steps = append(f.steps, "open")
		body := read()
		f.sessionID, _ = body["id"].(string)
		if f.denySession {
			write(429, map[string]any{"error": map[string]string{"code": "SESSION_CAPACITY"}})
			return
		}
		if len(body) != 4 || body["serverId"] != epoch || body["profile"] != "poketto" ||
			body["ttlMillis"] != float64(50_000) || !serverIDRE.MatchString(f.sessionID) {
			f.t.Errorf("invalid admission: %v", body)
		}
		write(202, map[string]any{"id": f.sessionID, "serverId": epoch, "state": "starting"})
	case "GET " + sessionPath:
		f.steps = append(f.steps, "ready")
		write(200, map[string]any{"id": f.sessionID, "serverId": epoch, "state": "ready"})
	case "PUT " + sessionPath + "/files":
		name := r.URL.Query().Get("path")
		f.steps = append(f.steps, "put "+name)
		content, err := io.ReadAll(r.Body)
		if err != nil || r.URL.Query().Get("parents") != "true" || r.URL.Query().Get("replace") != "false" {
			f.t.Errorf("invalid upload request: %s (%v)", r.URL, err)
		}
		if name == "connections/steam/library.json" && string(content) != "{}" {
			f.t.Errorf("wrong preloaded bytes: %q", content)
		}
		write(200, map[string]any{"path": name, "bytes": len(content), "sha256": fmt.Sprintf("%x", sha256.Sum256(content))})
	case "POST " + sessionPath + "/commands":
		f.steps = append(f.steps, "command")
		body := read()
		f.runID, _ = body["id"].(string)
		if len(body) != 5 || !serverIDRE.MatchString(f.runID) || body["serverId"] != epoch || body["command"] != "printf success" ||
			body["timeoutMillis"] != float64(10_000) || body["outputLimitBytes"] != float64(32<<10) {
			f.t.Errorf("invalid command: %v", body)
		}
		if f.postCommand != nil {
			f.postCommand()
		}
		write(202, map[string]any{"id": f.runID, "sessionId": f.sessionID, "serverId": epoch, "state": "queued"})
	case "GET " + runPath:
		f.steps = append(f.steps, "result")
		exit := 0
		if f.runState == "failed" {
			exit = 7
		}
		write(200, map[string]any{"id": f.runID, "sessionId": f.sessionID, "serverId": epoch, "state": f.runState,
			"result": map[string]any{"exitCode": exit, "stdout": "success"}})
	case "POST " + sessionPath + "/snapshot":
		body := read()
		name, _ := body["path"].(string)
		f.steps = append(f.steps, "capture "+name)
		if len(body) != 3 || body["format"] != "raw" || body["frozen"] != true {
			f.t.Errorf("invalid snapshot request: %v", body)
		}
		responseEpoch := epoch
		if f.snapshotFail == name {
			responseEpoch = "00000000-0000-4000-8000-000000000000"
		}
		content := f.snapshot[name]
		w.Header().Set("Content-Length", strconv.Itoa(len(content)))
		w.Header().Set("ETag", fmt.Sprintf(`"%x"`, sha256.Sum256(content)))
		w.Header().Set("X-Sandcrab-Server-Id", responseEpoch)
		_, _ = w.Write(content)
	case "POST " + sessionPath + "/close":
		f.steps = append(f.steps, "close")
		state := "closed"
		if f.cleanupFails {
			state = "closing"
		}
		write(200, map[string]any{"id": f.sessionID, "serverId": epoch, "state": state})
	case "POST " + sessionPath + "/forget", "POST " + runPath + "/forget":
		f.steps = append(f.steps, "forget "+strings.Split(r.URL.Path, "/")[2])
		write(200, map[string]any{"forgotten": true})
	default:
		f.t.Errorf("unexpected request %s %s", r.Method, r.URL)
		w.WriteHeader(500)
	}
}

func (f *fakeService) expect(t *testing.T, want ...string) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if !reflect.DeepEqual(f.steps, want) {
		t.Fatalf("requests %v, want %v", f.steps, want)
	}
}

func TestNoSubmissionAtCapacity(t *testing.T) {
	f := fakeService{t: t, network: "none", hostCalls: false, denySession: true}
	result, err := f.connect().Run(t.Context(), Request{Command: "echo denied"})
	if err == nil || !result.NotSubmitted || result.Code != "SESSION_CAPACITY" {
		t.Fatal(result, err)
	}
}

func TestRunLifecycle(t *testing.T) {
	for _, tc := range []struct {
		name         string
		state        string
		snapshotFail string
		invalidFile  []byte
		cleanupFails bool
		capture      bool
		wantError    string
	}{
		{name: "success", state: "succeeded", capture: true},
		{name: "exit code", state: "failed"},
		{name: "snapshot error discards the entire capture", state: "succeeded", snapshotFail: "notes/b.md", wantError: "invalid or oversized"},
		{name: "integrity checked snapshot preserves binary bytes", state: "succeeded", invalidFile: []byte{0xff, 0, 0x42}, capture: true},
		{name: "oversized snapshot discards the entire capture", state: "succeeded", invalidFile: make([]byte, MaxFileBytes+1), wantError: "invalid or oversized"},
		{name: "unconfirmed teardown discards capture", state: "succeeded", cleanupFails: true, wantError: "workspace teardown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fakeService{t: t, network: "none", hostCalls: false, runState: tc.state, snapshotFail: tc.snapshotFail, cleanupFails: tc.cleanupFails,
				snapshot: map[string][]byte{"notes/a.md": []byte("草稿\n"), "notes/b.md": {}}}
			if tc.invalidFile != nil {
				f.snapshot["notes/b.md"] = tc.invalidFile
			}
			client := f.connect()
			response, err := client.Run(t.Context(), Request{
				Command: "printf success",
				Files:   map[string][]byte{"notes/a.md": []byte("old"), "connections/steam/library.json": []byte("{}")},
				Capture: []string{"notes/a.md", "notes/b.md"},
			})
			if tc.wantError == "" && err != nil || tc.wantError != "" && (err == nil || !strings.Contains(err.Error(), tc.wantError)) {
				t.Fatalf("unexpected error: %v", err)
			}
			if response.State != tc.state || response.Stdout != "success" {
				t.Fatalf("unexpected command outcome: %+v", response)
			}
			if tc.capture && !reflect.DeepEqual(response.Files, f.snapshot) || !tc.capture && response.Files != nil {
				t.Fatalf("unexpected captured files: %+v", response.Files)
			}
			want := []string{"info", "open", "ready", "put connections/steam/library.json", "put notes/a.md", "command", "result"}
			if tc.state == "succeeded" {
				want = append(want, "capture notes/a.md", "capture notes/b.md")
			}
			want = append(want, "close")
			if !tc.cleanupFails {
				want = append(want, "forget sessions")
			}
			f.expect(t, append(want, "forget runs")...)
		})
	}
}

func TestCancelledRequestStillClosesSession(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	f := fakeService{t: t, network: "none", hostCalls: false, postCommand: cancel}
	result, err := f.connect().Run(ctx, Request{Command: "printf success"})
	if !errors.Is(err, context.Canceled) || result.Files != nil {
		t.Fatalf("unexpected cancellation: %+v (%v)", result, err)
	}
	f.expect(t, "info", "open", "ready", "command", "close", "forget sessions", "forget runs")
}

func TestInvalidPathsAndUnsafeProfilesDoNotAdmit(t *testing.T) {
	f := fakeService{t: t, network: "none", hostCalls: false}
	client := f.connect()
	for _, path := range []string{"", "../x", "/etc/passwd", "notes/../x", `notes\x`, "https://example.com", "notes/%2f", "notes//x"} {
		_, err := client.Run(t.Context(), Request{Command: "printf success", Capture: []string{path}})
		if err == nil {
			t.Fatalf("invalid path %q accepted", path)
		}
	}
	f.expect(t)
	for _, tc := range []struct{ network, calls any }{{map[string]any{"allow": []string{"example.com"}}, false}, {"none", true}, {"none", nil}} {
		f := fakeService{t: t, network: tc.network, hostCalls: tc.calls}
		if _, err := f.connect().Run(t.Context(), Request{Command: "printf success"}); err == nil {
			t.Fatalf("unsafe profile accepted: %+v", tc)
		}
		f.expect(t, "info")
	}
}
