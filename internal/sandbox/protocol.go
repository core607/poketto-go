package sandbox

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"time"

	sandcrab "github.com/core607/sandcrab/sdk/go"
)

const (
	supportedRelease = "0.7.0"
	maxControlBytes  = 256 << 10
	pollInterval     = 50 * time.Millisecond
)

var (
	serverIDRE  = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	errorCodeRE = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,79}$`)
)

type protocol struct {
	http *http.Client
	base string
}

func unixProtocol(socketPath string) protocol {
	dialer := &net.Dialer{Timeout: 2 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", socketPath)
		},
		DisableKeepAlives:      true,
		DisableCompression:     true,
		MaxResponseHeaderBytes: 8 << 10,
	}
	return protocol{base: "http://sandcrab", http: &http.Client{
		Transport: transport,
		Timeout:   12 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
}

type profileLimits struct {
	volumes            bool
	ReduceHostMetadata bool            `json:"reduceHostMetadata"`
	Network            json.RawMessage `json:"network"`
	HostCalls          *bool           `json:"hostCalls"`
	SessionTTLMillis   int             `json:"sessionTtlMillis"`
	TimeoutMillis      int             `json:"timeoutMillis"`
	OutputLimitBytes   int             `json:"outputLimitBytes"`
	TransferBytes      int             `json:"transferBytes"`
}

func (c *Client) discover(ctx context.Context) (string, profileLimits, error) {
	var info struct {
		APIVersion     int                      `json:"apiVersion"`
		ReleaseVersion string                   `json:"releaseVersion"`
		ServerID       string                   `json:"serverId"`
		Capabilities   []string                 `json:"capabilities"`
		Profiles       map[string]profileLimits `json:"profiles"`
		Files          struct{ Available bool } `json:"files"`
	}
	if err := c.json(ctx, http.MethodGet, "/v1/info", nil, http.StatusOK, &info); err != nil {
		return "", profileLimits{}, fmt.Errorf("Sandcrab discovery: %w", err)
	}
	if info.APIVersion != 1 || info.ReleaseVersion != supportedRelease || !serverIDRE.MatchString(info.ServerID) {
		return "", profileLimits{}, errors.New("unsupported Sandcrab release or API")
	}
	if !info.Files.Available || !slices.Contains(info.Capabilities, "sessions") || !slices.Contains(info.Capabilities, "files") {
		return "", profileLimits{}, errors.New("Sandcrab sessions or file transfers are unavailable")
	}
	profile, ok := info.Profiles[c.profile]
	if !ok || string(profile.Network) != `"none"` || profile.HostCalls == nil || *profile.HostCalls != (c.calls != nil) || c.calls != nil && !slices.Contains(info.Capabilities, "calls") {
		return "", profileLimits{}, errors.New("Sandcrab profile must disable network and match the selected host-call mode")
	}
	if profile.SessionTTLMillis < 100 || profile.TimeoutMillis < 1 || profile.OutputLimitBytes < 1 || profile.TransferBytes < 1 {
		return "", profileLimits{}, errors.New("Sandcrab profile reports invalid limits")
	}
	profile.volumes = slices.Contains(info.Capabilities, "volumes")
	if c.reduced && (!profile.ReduceHostMetadata || !profile.volumes) {
		return "", profileLimits{}, errors.New("routed Sandcrab profile requires reduced host metadata and volumes")
	}
	return info.ServerID, profile, nil
}

type apiError struct {
	status int
	code   string
}

func (e *apiError) Error() string {
	if e.code == "" {
		return fmt.Sprintf("Sandcrab returned HTTP %d", e.status)
	}
	return fmt.Sprintf("Sandcrab returned HTTP %d (%s)", e.status, e.code)
}

func isMissing(err error, code string) bool {
	var api *apiError
	return errors.As(err, &api) && api.status == http.StatusNotFound && api.code == code
}

func (p protocol) request(ctx context.Context, method, route, contentType string, body []byte, expected int) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, p.base+route, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := p.http.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode == expected {
		return res, nil
	}
	defer res.Body.Close()
	var fault struct{ Error struct{ Code string } }
	if body, readErr := bounded(res.Body, 4096); readErr == nil {
		_ = json.Unmarshal(body, &fault)
	}
	if !errorCodeRE.MatchString(fault.Error.Code) {
		fault.Error.Code = ""
	}
	return nil, &apiError{status: res.StatusCode, code: fault.Error.Code}
}

func (p protocol) json(ctx context.Context, method, route string, data any, expected int, result any) error {
	var body []byte
	var contentType string
	if data != nil {
		var err error
		body, err = json.Marshal(data)
		if err != nil {
			return err
		}
		contentType = "application/json"
	}
	res, err := p.request(ctx, method, route, contentType, body, expected)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	return decode(res.Body, result)
}

func decode(reader io.Reader, result any) error {
	body, err := bounded(reader, maxControlBytes)
	if err != nil {
		return err
	}
	return json.Unmarshal(body, result)
}

func bounded(reader io.Reader, limit int) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(reader, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if len(body) > limit {
		return nil, errors.New("Sandcrab response exceeded the byte limit")
	}
	return body, nil
}

type record struct {
	ID        string `json:"id"`
	ServerID  string `json:"serverId"`
	SessionID string `json:"sessionId"`
	VolumeID  string `json:"volumeId"`
	State     string `json:"state"`
	Result    struct {
		Code      string `json:"code"`
		Executed  *bool  `json:"executed"`
		Stdout    string `json:"stdout"`
		Stderr    string `json:"stderr"`
		ExitCode  *int   `json:"exitCode"`
		Truncated bool   `json:"truncated"`
	} `json:"result"`
}

type session struct {
	client   *Client
	serverID string
	id       string
	runID    string
}

func (s session) route() string    { return "/v1/sessions/" + s.id }
func (s session) runRoute() string { return "/v1/runs/" + s.runID }

func (s session) open(ctx context.Context, limits profileLimits, volume string) error {
	admission := struct {
		ID       string `json:"id"`
		ServerID string `json:"serverId"`
		Profile  string `json:"profile"`
		TTL      int    `json:"ttlMillis"`
		VolumeID string `json:"volumeId,omitempty"`
	}{s.id, s.serverID, s.client.profile, min(limits.SessionTTLMillis, int(sessionTTL.Milliseconds())), volume}
	var state record
	if err := s.client.json(ctx, http.MethodPost, "/v1/sessions", admission, http.StatusAccepted, &state); err != nil {
		return fmt.Errorf("open sandbox: %w", err)
	}
	if err := s.wait(ctx, s.route(), &state, func(state string) bool { return state == "starting" }); err != nil {
		return fmt.Errorf("wait for sandbox: %w", err)
	}
	if state.State != "ready" || state.VolumeID != volume {
		return errors.New("Sandcrab could not prepare the sandbox workspace")
	}
	return nil
}

func (s session) transfer(ctx context.Context, name string, content []byte, replace bool) error {
	query := url.Values{"path": {name}, "parents": {"true"}, "replace": {strconv.FormatBool(replace)}}
	res, err := s.client.request(ctx, http.MethodPut, s.route()+"/files?"+query.Encode(),
		"application/octet-stream", content, http.StatusOK)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var receipt struct {
		Path   string `json:"path"`
		Bytes  *int   `json:"bytes"`
		SHA256 string `json:"sha256"`
	}
	if err := decode(res.Body, &receipt); err != nil {
		return err
	}
	if receipt.Path != name || receipt.Bytes == nil || *receipt.Bytes != len(content) ||
		receipt.SHA256 != fmt.Sprintf("%x", sha256.Sum256(content)) {
		return errors.New("invalid Sandcrab upload receipt")
	}
	return nil
}

func (s *session) command(ctx context.Context, limits profileLimits, command string, onCall CallHandler) (Result, error) {
	s.runID = newID()
	request := struct {
		ID          string `json:"id"`
		ServerID    string `json:"serverId"`
		Command     string `json:"command"`
		Timeout     int    `json:"timeoutMillis"`
		OutputBytes int    `json:"outputLimitBytes"`
	}{s.runID, s.serverID, command, min(limits.TimeoutMillis, int(commandTimeout.Milliseconds())), min(limits.OutputLimitBytes, maxOutputBytes)}
	var state record
	if err := s.client.json(ctx, http.MethodPost, s.route()+"/commands", request, http.StatusAccepted, &state); err != nil {
		return Result{}, fmt.Errorf("start sandbox command: %w", err)
	}
	if onCall != nil {
		if state.ServerID != s.serverID || state.ID != s.runID || state.SessionID != s.id {
			return Result{}, errors.New("unexpected Sandcrab call identity")
		}
		remaining, files := MaxCaptureBytes, 0
		read := func(ctx context.Context, name string) ([]byte, error) {
			if !validPath(name) || files >= 17 || remaining <= 0 {
				return nil, errors.New("file outside staging budget")
			}
			files++
			data, err := s.capture(ctx, name, min(remaining, 1<<20, limits.TransferBytes))
			remaining -= len(data)
			return data, err
		}
		budget, deliveries := MaxPreloadBytes, MaxPreloadFiles
		deliver := func(ctx context.Context, name string, data []byte) error {
			if !validPath(name) || deliveries == 0 || len(data) > min(budget, MaxFileBytes, limits.TransferBytes) {
				return errors.New("file outside input budget")
			}
			deliveries--
			budget -= len(data)
			return s.transfer(ctx, name, data, true)
		}
		d, err := sandcrab.NewDispatcher(s.client.calls, sandcrab.Ref{ID: s.runID, ServerID: s.serverID}, func(ctx context.Context, c sandcrab.Call) ([]byte, error) {
			return onCall(ctx, c.Payload, read, deliver)
		})
		if err != nil {
			return Result{}, err
		}
		if _, err = d.Drive(ctx); err != nil {
			return Result{}, fmt.Errorf("observe staging calls: %w", err)
		}
	}
	if err := s.wait(ctx, s.runRoute(), &state, func(state string) bool { return state == "queued" || state == "running" }); err != nil {
		return Result{}, fmt.Errorf("wait for sandbox command: %w", err)
	}
	switch state.State {
	case "succeeded", "failed", "cancelled", "timed_out", "output_limit", "resource_limit", "refused":
		return Result{State: state.State, Code: state.Result.Code, Executed: state.Result.Executed, Stdout: state.Result.Stdout,
			Stderr: state.Result.Stderr, ExitCode: state.Result.ExitCode, Truncated: state.Result.Truncated}, nil
	default:
		return Result{}, errors.New("Sandcrab did not confirm a terminal command outcome")
	}
}

func (s session) capture(ctx context.Context, name string, limit int) ([]byte, error) {
	request := struct {
		Path   string `json:"path"`
		Format string `json:"format"`
		Frozen bool   `json:"frozen"`
	}{name, "raw", true}
	body, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	res, err := s.client.request(ctx, http.MethodPost, s.route()+"/snapshot", "application/json", body, http.StatusOK)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.Header.Get("X-Sandcrab-Server-Id") != s.serverID || res.ContentLength < 0 || res.ContentLength > int64(limit) {
		return nil, errors.New("invalid or oversized Sandcrab snapshot")
	}
	content, err := bounded(res.Body, limit)
	if err != nil {
		return nil, err
	}
	if int64(len(content)) != res.ContentLength || res.Header.Get("ETag") != fmt.Sprintf(`"%x"`, sha256.Sum256(content)) {
		return nil, errors.New("Sandcrab snapshot integrity check failed")
	}
	// Integrity and limits apply equally to binary and text. The consumer
	// validates image decoding or the Markdown/text encoding before use.
	return content, nil
}

func (s session) wait(ctx context.Context, route string, state *record, pending func(string) bool) error {
	expectedID, expectedSession := s.id, ""
	if route == s.runRoute() {
		expectedID, expectedSession = s.runID, s.id
	}
	tick := time.NewTicker(pollInterval)
	defer tick.Stop()
	for {
		if state.ServerID != s.serverID || state.ID != expectedID || state.SessionID != expectedSession {
			return errors.New("unexpected Sandcrab record identity")
		}
		if !pending(state.State) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
		*state = record{}
		if err := s.client.json(ctx, http.MethodGet, route, nil, http.StatusOK, state); err != nil {
			return err
		}
	}
}

func (s session) cleanup(ctx context.Context) error {
	closeErr := s.close(ctx)
	var runErr error
	if s.runID != "" {
		runErr = s.forget(ctx, s.runRoute(), "RUN_NOT_FOUND")
	}
	return errors.Join(closeErr, runErr)
}

func (s session) close(ctx context.Context) error {
	var state record
	err := s.client.json(ctx, http.MethodPost, s.route()+"/close", struct{}{}, http.StatusOK, &state)
	if err == nil {
		err = s.wait(ctx, s.route(), &state, func(state string) bool {
			return slices.Contains([]string{"starting", "ready", "busy", "stopping"}, state)
		})
	}
	if isMissing(err, "SESSION_NOT_FOUND") {
		return nil
	}
	if err != nil {
		return err
	}
	if state.State != "closed" && state.State != "expired" && state.State != "failed" {
		return errors.New("Sandcrab did not confirm workspace teardown")
	}
	return s.forget(ctx, s.route(), "SESSION_NOT_FOUND")
}

func (s session) forget(ctx context.Context, route, missing string) error {
	var receipt struct{ Forgotten bool }
	err := s.client.json(ctx, http.MethodPost, route+"/forget", struct{}{}, http.StatusOK, &receipt)
	if isMissing(err, missing) {
		return nil
	}
	if err != nil {
		return err
	}
	if !receipt.Forgotten {
		return errors.New("Sandcrab did not confirm record removal")
	}
	return nil
}
