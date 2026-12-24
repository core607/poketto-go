package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestNativeRelease(t *testing.T) {
	socket := os.Getenv("POKETTO_TEST_SANDCRAB_SOCKET")
	if socket == "" {
		t.Skipf("requires POKETTO_TEST_SANDCRAB_SOCKET for a disposable Sandcrab v%s daemon", supportedRelease)
	}
	client, err := New(socket, os.Getenv("POKETTO_TEST_SANDCRAB_PROFILE"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if err := client.Check(ctx); err != nil {
		t.Fatal(err)
	}
	assertEmptyInventory(t, ctx, socket)
	defer assertEmptyInventory(t, context.WithoutCancel(ctx), socket)

	host, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	port := host.Addr().(*net.TCPAddr).Port
	// JSON string quoting handles both the Unix socket and the optional sentinel
	// without placing either on the command line as Bash source.
	controlSocket, _ := json.Marshal(socket)
	sentinel := os.Getenv("POKETTO_TEST_SANDCRAB_SENTINEL")
	if sentinel != "" {
		if data, err := os.ReadFile(sentinel); err != nil || string(data) != "host fixture\n" {
			t.Fatal("host sentinel must exist and be readable outside the guest", err)
		}
	}
	hostSentinel, _ := json.Marshal(sentinel)
	code := fmt.Sprintf(`python3 - <<'PY'
from pathlib import Path
import json, os, socket
assert os.getcwd() == '/workspace'
assert os.geteuid() != 0
assert not Path(%s).exists()
sentinel = %s
if sentinel:
    assert not Path(sentinel).exists()
try:
    socket.create_connection(('127.0.0.1', %d), .5).close()
except OSError:
    pass
else:
    raise RuntimeError('guest reached the host loopback')
assert Path('notes/first.md').read_text() == '# 旧笔记\n'
games = json.loads(Path('connections/steam/library.json').read_text())
assert games == {'count': 7}
assert Path('notes/empty.md').read_bytes() == b''
Path('notes/first.md').write_text('# 本地草稿\n')
Path('notes/result.md').write_text(f"{games['count']} 款游戏\n")
Path('scratch').write_text('discard')
print('guest ok')
PY`, controlSocket, hostSentinel, port)
	result, err := client.Run(ctx, Request{
		Command: code,
		Files: map[string][]byte{
			"notes/first.md":                 []byte("# 旧笔记\n"),
			"notes/empty.md":                 {},
			"connections/steam/library.json": []byte(`{"count":7}`),
		},
		Capture: []string{"notes/first.md", "notes/result.md", "notes/empty.md"},
	})
	if err != nil || result.State != "succeeded" || result.ExitCode == nil || *result.ExitCode != 0 || result.Stdout != "guest ok\n" {
		t.Fatalf("guest execution: %+v (%v)", result, err)
	}
	if len(result.Files) != 3 || string(result.Files["notes/first.md"]) != "# 本地草稿\n" ||
		string(result.Files["notes/result.md"]) != "7 款游戏\n" || string(result.Files["notes/empty.md"]) != "" {
		t.Fatalf("unexpected selective capture: %+v", result.Files)
	}
	assertEmptyInventory(t, ctx, socket)

	result, err = client.Run(ctx, Request{Command: `test ! -e notes && test ! -e scratch && (exit 7)`, Capture: []string{"notes/first.md"}})
	if err != nil || result.State != "failed" || result.ExitCode == nil || *result.ExitCode != 7 || result.Files != nil {
		t.Fatalf("fresh workspace or failed-command result: %+v (%v)", result, err)
	}
	result, err = client.Run(ctx, Request{Command: `mkdir notes && printf 'draft\n' > notes/real.md && ln -s real.md notes/link.md`,
		Capture: []string{"notes/real.md", "notes/link.md"}})
	if err == nil || result.State != "succeeded" || result.Files != nil {
		t.Fatalf("symlink or partial capture accepted: %+v (%v)", result, err)
	}
	t.Run("persistent files and fresh process state", func(t *testing.T) {
		id := NewVolumeID()
		grant, err := client.CreateVolume(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if want := os.Getenv("POKETTO_TEST_VOLUME_GRANT"); want != "" && fmt.Sprintf("%d/%d", grant.ByteLimit, grant.InodeLimit) != want {
			t.Fatalf("unexpected provider grant: %+v, want %s", grant, want)
		}
		result, err := client.Run(ctx, Request{Volume: id, Command: "mkdir .tmp && printf hello >.tmp/draft && touch /tmp/transient && export POKETTO_X=1"})
		if err != nil || result.State != "succeeded" {
			t.Fatalf("stage: %v %v", result, err)
		}
		result, err = client.Run(ctx, Request{Volume: id, Command: "test ! -e /tmp/transient && test -z \"$POKETTO_X\" && cat .tmp/draft"})
		if err != nil || result.Stdout != "hello" {
			t.Fatalf("reuse: %v %v", result, err)
		}
		result, err = client.Run(ctx, Request{Command: "test ! -e .tmp/draft"})
		if err != nil || result.State != "succeeded" {
			t.Fatalf("leak: %v %v", result, err)
		}
		for range 2 {
			if err := client.DeleteVolume(ctx, id, grant); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := client.Run(ctx, Request{Volume: id, Command: "true"}); !errors.Is(err, ErrVolumeMissing) {
			t.Fatal("expected a confirmed missing volume", err)
		}
	})
	t.Run("toolbox", func(t *testing.T) {
		result, err := client.Run(t.Context(), Request{
			Command: `python3 - <<'PY'
import ctypes, errno, json, os, subprocess
assert os.listdir('/proc') == [] and os.statvfs('/proc').f_flag & os.ST_RDONLY
libc = ctypes.CDLL(None, use_errno=True)
for call in (libc.uname, libc.sysinfo):
    assert call(ctypes.create_string_buffer(1024)) == -1 and ctypes.get_errno() == errno.EPERM
subprocess.run(['sb', '--help'], check=True)
reply = subprocess.check_output(['sb', 'hello', '--name', 'Forest'])
print(json.loads(reply)['name'])
PY`,
			Files: map[string][]byte{".sb/commands.json": []byte(`{"version":1,"commands":[{"name":"hello","args":[{"name":"name","kind":"str"}],"exec":["/bin/cat"]}]}`)},
		})
		if err != nil || result.State != "succeeded" || !strings.Contains(result.Stdout, "Forest") {
			t.Fatalf("native sb invocation: %+v (%v)", result, err)
		}
	})
}

func assertEmptyInventory(t *testing.T, ctx context.Context, socket string) {
	t.Helper()
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}
	defer transport.CloseIdleConnections()
	for _, endpoint := range []string{"/v1/runs", "/v1/sessions"} {
		var records struct {
			IDs []string `json:"ids"`
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://sandcrab"+endpoint, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := transport.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		err = json.NewDecoder(res.Body).Decode(&records)
		res.Body.Close()
		if res.StatusCode != 200 || err != nil {
			t.Fatal(endpoint, res.Status, err)
		}
		if records.IDs == nil || len(records.IDs) != 0 {
			t.Fatalf("expected an empty %s inventory, got %v", endpoint, records.IDs)
		}
	}
}
