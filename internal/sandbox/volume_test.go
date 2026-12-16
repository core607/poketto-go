package sandbox

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestVolumeCleanupChecksOwnershipAndConfirmation(t *testing.T) {
	id := NewVolumeID()
	for _, mode := range []string{"ok", "missing", "wrong-profile", "wrong-id", "wrong-size", "wrong-kind", "busy", "lost-ack", "deleted", "creating"} {
		t.Run(mode, func(t *testing.T) {
			deleted, forgot := false, false
			polls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				v := volume{ID: id, Profile: "poketto", ByteLimit: CopyBytes, InodeLimit: CopyInodes, State: "ready"}
				switch r.URL.Path {
				case "/v1/info":
					json.NewEncoder(w).Encode(map[string]any{"serverId": epoch, "releaseVersion": supportedRelease, "apiVersion": 1, "capabilities": []string{"sessions", "files", "volumes"}, "files": map[string]bool{"available": true}, "profiles": map[string]any{"poketto": map[string]any{"network": "none", "hostCalls": false, "timeoutMillis": 10, "sessionTtlMillis": 500, "transferBytes": 1024, "outputLimitBytes": 12}}})
					return
				case "/v1/volumes/" + id:
					polls++
					switch mode {
					case "missing":
						http.Error(w, `{"error":{"code":"VOLUME_NOT_FOUND"}}`, 404)
						return
					case "wrong-profile":
						v.Profile = "other"
					case "wrong-id":
						v.ID = NewVolumeID()
					case "wrong-kind":
						v.WorkspaceKey = "named"
					case "wrong-size":
						v.ByteLimit++
					case "deleted":
						v.State = "deleted"
					case "creating":
						if polls == 1 {
							v.State = "creating"
						}
					}
					if deleted {
						v.State = "deleted"
					}
				case "/v1/volumes/" + id + "/delete":
					if r.Method != "POST" {
						t.Error("expected POST")
					}
					if mode == "busy" {
						http.Error(w, `{"error":{"code":"VOLUME_IN_USE"}}`, 409)
						return
					}
					deleted = true
					v.State = "deleting"
					w.WriteHeader(http.StatusAccepted)
				case "/v1/volumes/" + id + "/forget":
					forgot = true
					json.NewEncoder(w).Encode(map[string]bool{"forgotten": mode != "lost-ack"})
					return
				default:
					t.Errorf("unexpected request %s", r.URL.Path)
				}
				json.NewEncoder(w).Encode(v)
			}))
			defer server.Close()
			c := Client{protocol: protocol{http: server.Client(), base: server.URL}, profile: "poketto"}
			err := c.DeleteVolume(t.Context(), id)
			success := mode == "ok" || mode == "deleted" || mode == "missing" || mode == "creating"
			if (err == nil) != success || forgot != (success && mode != "missing" || mode == "lost-ack") || deleted != (forgot && mode != "deleted") {
				t.Fatalf("cleanup: %v, delete=%v, forget=%v", err, deleted, forgot)
			}
		})
	}
}

func TestVolumeIDsStayOutOfPaths(t *testing.T) {
	c := Client{}
	for _, id := range []string{"../danger", "xx", epoch + "/delete"} {
		if c.CreateVolume(t.Context(), id) == nil || c.DeleteVolume(t.Context(), id) == nil {
			t.Fatal("accepted malformed id")
		}
		if _, err := validate(Request{Command: "true", Volume: id}); err == nil {
			t.Fatal("accepted malformed request volume")
		}
	}
}
