// Package sandbox runs a single command in a fresh, offline Sandcrab session.
// The application owns authorization and persistence. The adapter only receives
// the input bytes and capture paths the application has already authorized.
package sandbox

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	sandcrab "github.com/core607/sandcrab/sdk/go"
	"github.com/core607/sandcrab/sdk/go/sb"
)

const (
	MaxCommandBytes = 8 << 10
	MaxPreloadFiles = 128
	MaxPreloadBytes = 8 << 20
	MaxCaptureFiles = 8
	MaxCaptureBytes = 4 << 20
	MaxFileBytes    = 2 << 20
	maxOutputBytes  = 32 << 10
	commandTimeout  = 10 * time.Second
	operationLimit  = 45 * time.Second
	sessionTTL      = 50 * time.Second
	cleanupLimit    = 12 * time.Second
)

var (
	// ErrBusy means this process is already using its permitted sandbox slots.
	ErrVolumeMissing = errors.New("sandbox volume no longer exists")
	ErrBusy          = errors.New("all local sandbox slots are occupied")
	profileRE        = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_-]{0,63}$`)
	segmentRE        = regexp.MustCompile(`^[\pL\pN_][\pL\pN\pM_ .-]{0,119}$`)
)

// DeliverFile refreshes an application-selected input in the active session.
type DeliverFile func(context.Context, string, []byte) error

// CallHandler receives an untrusted message and file transfers scoped to
// this run. Effects may only be staged until Run has confirmed cleanup.
type CallHandler func(context.Context, []byte, sb.ReadFile, DeliverFile) ([]byte, error)

type Request struct {
	OnCall CallHandler
	// Command is Bash source executed from /workspace. Files and Capture are
	// application-selected, workspace-relative names. An empty Volume is disposable.
	// Volume is a server-issued ID selected by an authorized caller, never an MCP field.
	Volume  string
	Command string
	Files   map[string][]byte
	Capture []string
}

type Result struct {
	Prepared  bool // All initial files are present even if command or artifact collection later fails.
	State     string
	Code      string
	Stdout    string
	Stderr    string
	ExitCode  *int
	Truncated bool
	// Files is complete or nil. Each named file is snapshotted with guest
	// writers frozen. Sandcrab v0.5.0 does not freeze across multiple snapshots.
	Files map[string][]byte
}

type Client struct {
	protocol
	calls   *sandcrab.Client
	profile string
	slots   chan struct{}
}

// New connects only to an operator-configured local Unix socket. The daemon must
// restrict the socket to the trusted application account and its profile must
// mount only tools and guest runtime files needed for execution.
func New(socketPath, profile string) (*Client, error) {
	if !path.IsAbs(socketPath) || socketPath == "/" || path.Clean(socketPath) != socketPath ||
		strings.ContainsAny(socketPath, "\\\x00\r\n") {
		return nil, errors.New("Sandcrab socket must be an absolute, clean Unix path")
	}
	if !profileRE.MatchString(profile) {
		return nil, errors.New("invalid Sandcrab profile name")
	}
	return &Client{protocol: unixProtocol(socketPath), profile: profile, slots: make(chan struct{}, 2)}, nil
}

// NewStagingClient requires an operator-enabled, offline host-call profile.
func NewStagingClient(socketPath, profile string) (*Client, error) {
	c, err := New(socketPath, profile)
	if err != nil {
		return nil, err
	}
	c.calls, err = sandcrab.NewClient(socketPath)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// Check verifies the supported release and profile configuration without
// admitting a sandbox. Run checks again before each admission.
func (c *Client) Check(ctx context.Context) error {
	_, _, err := c.discover(ctx)
	return err
}

// Run uses one session and one command. Command outcomes, including a nonzero
// exit or sandbox timeout, are returned in Result. Infrastructure, capture and
// teardown failures return an error and never return capturable data.
func (c *Client) Run(ctx context.Context, request Request) (result Result, err error) {
	paths, err := validate(request)
	if err != nil {
		return Result{}, err
	}
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	default:
		return Result{}, ErrBusy
	}
	ctx, cancel := context.WithTimeout(ctx, operationLimit)
	defer cancel()
	serverID, bounds, err := c.discover(ctx)
	if err != nil {
		return Result{}, err
	}
	for _, name := range paths {
		if len(request.Files[name]) > bounds.TransferBytes {
			return Result{}, errors.New("sandbox input exceeds the Sandcrab profile transfer limit")
		}
	}
	work := session{client: c, serverID: serverID, id: newID()}
	// A response may be lost after admission. Cleanup uses the locally chosen
	// IDs, has its own deadline, and the service TTL still bounds orphaned work.
	defer func() {
		cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), cleanupLimit)
		defer stop()
		if cleanupErr := work.cleanup(cleanup); cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("sandbox cleanup: %w", cleanupErr))
		}
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			result.Files = nil
		}
	}()
	if request.OnCall != nil && (c.calls == nil || request.Volume == "") {
		return Result{}, errors.New("host staging needs an authorized copy")
	}
	if err = work.open(ctx, bounds, request.Volume); err != nil {
		// Session admission can fail asynchronously without the storage
		// error. Only retire a previous workspace after a confirmed absence.
		if request.Volume != "" && ctx.Err() == nil {
			var state volume
			probe := c.json(ctx, http.MethodGet, "/v1/volumes/"+request.Volume, nil, http.StatusOK, &state)
			if isMissing(probe, "VOLUME_NOT_FOUND") {
				return Result{}, ErrVolumeMissing
			}
		}
		return Result{}, err
	}
	for _, name := range paths {
		// Refresh only application-owned guidance and the command manifest.
		replace := request.Volume != "" && (name == ".sb/commands.json" || name == "AGENTS.md")
		if err = work.transfer(ctx, name, request.Files[name], replace); err != nil {
			return Result{}, fmt.Errorf("prepare sandbox file %q: %w", name, err)
		}
	}
	result, err = work.command(ctx, bounds, request.Command, request.OnCall)
	result.Prepared = true
	if err != nil || result.State != "succeeded" {
		return result, err
	}
	if result.ExitCode == nil || *result.ExitCode != 0 || result.Truncated {
		return result, errors.New("inconsistent Sandcrab success result")
	}
	if len(request.Capture) == 0 {
		return result, nil
	}
	files := make(map[string][]byte, len(request.Capture))
	remaining := MaxCaptureBytes
	for _, name := range request.Capture {
		file, captureErr := work.capture(ctx, name, min(MaxFileBytes, remaining, bounds.TransferBytes))
		if captureErr != nil {
			return result, fmt.Errorf("capture sandbox file %q: %w", name, captureErr)
		}
		files[name] = file
		remaining -= len(file)
	}
	result.Files = files
	return result, nil
}

func validate(r Request) ([]string, error) {
	if r.Volume != "" && !serverIDRE.MatchString(r.Volume) {
		return nil, errors.New("invalid sandbox volume")
	}
	if strings.TrimSpace(r.Command) == "" || len(r.Command) > MaxCommandBytes ||
		!utf8.ValidString(r.Command) || strings.ContainsRune(r.Command, 0) {
		return nil, errors.New("sandbox command is empty, too large or invalid UTF-8")
	}
	if len(r.Files) > MaxPreloadFiles || len(r.Capture) > MaxCaptureFiles {
		return nil, errors.New("too many sandbox files")
	}
	paths := make([]string, 0, len(r.Files))
	total := 0
	for name, file := range r.Files {
		if name != ".sb/commands.json" && !validPath(name) {
			return nil, errors.New("invalid sandbox input path")
		}
		if len(file) > MaxFileBytes || len(file) > MaxPreloadBytes-total {
			return nil, errors.New("sandbox input exceeds the byte limit")
		}
		total += len(file)
		paths = append(paths, name)
	}
	seen := make(map[string]bool, len(r.Capture))
	for _, name := range r.Capture {
		if !validPath(name) || seen[name] {
			return nil, errors.New("invalid or duplicate sandbox capture path")
		}
		seen[name] = true
	}
	slices.Sort(paths)
	return paths, nil
}

func validPath(name string) bool {
	if len(name) == 0 || len(name) > 240 {
		return false
	}
	for component := range strings.SplitSeq(name, "/") {
		if component != ".tmp" && !segmentRE.MatchString(component) {
			return false
		}
	}
	return true
}

func newID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
