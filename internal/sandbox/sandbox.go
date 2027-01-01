// Package sandbox runs a single command in a fresh, offline Sandcrab session.
// The application owns authorization and persistence. The adapter only receives
// the input bytes and capture paths the application has already authorized.
package sandbox

import (
	"context"
	"errors"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	sandcrab "github.com/core607/sandcrab/sdk/go"
	"github.com/core607/sandcrab/sdk/go/sb"
)

const supportedRelease = "0.7.0"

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
	cleanupLimit    = 12 * time.Second
)

var (
	ErrVolumeMissing = sandcrab.ErrVolumeMissing
	ErrVolumeExists  = sandcrab.ErrVolumeExists
	ErrNoCapacity    = errors.New("no eligible sandbox capacity")
	serverIDRE       = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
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
	NotSubmitted bool
	Executed     *bool
	Prepared     bool // All initial files are present even if command or artifact collection later fails.
	State        string
	Code         string
	Stdout       string
	Stderr       string
	ExitCode     *int
	Truncated    bool
	// Files is complete or nil. Each named file is snapshotted with guest
	// writers frozen. Writers can resume between snapshots.
	Files map[string][]byte
}

type Client struct {
	retireUnused func(id string) error
	sdk          *sandcrab.Client
	profile      sandcrab.OfflineProfile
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
	sdk, err := sandcrab.NewClient(socketPath)
	if err != nil {
		return nil, err
	}
	return &Client{sdk: sdk, profile: sandcrab.OfflineProfile{Name: profile, Release: supportedRelease}}, nil
}

// NewStagingClient requires an operator-enabled, offline host-call profile.
func NewStagingClient(socketPath, profile string) (*Client, error) {
	c, err := New(socketPath, profile)
	if err != nil {
		return nil, err
	}
	c.profile.HostCalls = true
	return c, nil
}

// Check verifies the supported release and profile configuration without
// admitting a sandbox. Run checks again before each admission.
func (c *Client) Check(ctx context.Context) error {
	return c.sdk.CheckOffline(ctx, c.profile)
}

// Run uses one session and one command. Command outcomes, including a nonzero
// exit or sandbox timeout, are returned in Result. Infrastructure, capture and
// teardown failures return an error and never return capturable data.
func (c *Client) Run(ctx context.Context, request Request) (Result, error) {
	paths, err := validate(request)
	if err != nil {
		return Result{NotSubmitted: true}, err
	}
	e := sandcrab.Execution{
		Profile: c.profile, VolumeID: request.Volume, Command: request.Command,
		Limits:  sandcrab.Limits{TimeoutMillis: int(commandTimeout.Milliseconds()), OutputLimitBytes: maxOutputBytes},
		Capture: request.Capture, MaxFileBytes: MaxFileBytes, MaxCaptureBytes: MaxCaptureBytes,
	}
	for _, name := range paths {
		// Refresh only application-owned guidance and the command manifest.
		replace := request.Volume != "" && (name == ".sb/commands.json" || name == "AGENTS.md" || name == "notes/AGENTS.md")
		e.Inputs = append(e.Inputs, sandcrab.InputFile{Path: name, Data: request.Files[name], Replace: replace})
	}
	if request.OnCall != nil {
		if request.Volume == "" || !c.profile.HostCalls {
			return Result{NotSubmitted: true}, errors.New("host staging needs an authorized copy")
		}
		e.OnCall = staging(request.OnCall)
	}
	ctx, cancel := context.WithTimeout(ctx, operationLimit)
	defer cancel()
	out, err := c.sdk.Execute(ctx, e)
	result := Result{NotSubmitted: out.NotSubmitted, Prepared: out.Prepared, State: out.Run.State, Files: out.Files}
	if r := out.Run.Result; r != nil {
		result.Stdout, result.Stderr, result.Truncated = r.Stdout, r.Stderr, r.Truncated
		result.Code, result.ExitCode, result.Executed = r.Code, r.ExitCode, r.Executed
	} else if api, ok := errors.AsType[*sandcrab.APIError](err); ok && out.NotSubmitted {
		result.Code = api.Code
	}
	return result, err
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
