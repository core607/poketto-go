package site

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const oauthScopes = "read media write profile steam draft"

const clientSchema = `CREATE TABLE IF NOT EXISTS poketto_oauth_clients (
 id text PRIMARY KEY, issuer text NOT NULL, name text NOT NULL, redirects text[] NOT NULL, refreshable boolean NOT NULL DEFAULT false,
 expires_at timestamptz NOT NULL DEFAULT now()+interval '24 hours'
);`

func (s *site) issuer() string {
	if s.publicHost == "" {
		return ""
	}
	return "https://" + s.publicHost
}

func (s *site) registerDiscovery(mux *http.ServeMux) {
	origin := s.issuer()
	if origin == "" {
		return
	}
	scopes := strings.Fields(oauthScopes)
	resource := func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, responseMap{
			"resource": origin + "/mcp", "authorization_servers": []string{origin},
			"bearer_methods_supported": []string{"header"}, "scopes_supported": scopes,
		})
	}
	mux.HandleFunc("GET /.well-known/oauth-protected-resource/mcp", resource)
	mux.HandleFunc("GET /.well-known/oauth-protected-resource", resource)
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, responseMap{
			"issuer": origin, "authorization_endpoint": origin + "/oauth/authorize",
			"token_endpoint": origin + "/oauth/token", "registration_endpoint": origin + "/oauth/register",
			"response_types_supported": []string{"code"}, "grant_types_supported": []string{"authorization_code", "refresh_token"},
			"token_endpoint_auth_methods_supported": []string{"none"}, "scopes_supported": scopes,
			"code_challenge_methods_supported": []string{"S256"}, "authorization_response_iss_parameter_supported": true,
		})
	})
	mux.HandleFunc("POST /oauth/register", oauthLimit(12, s.registerClient))
}

// Count the actual peer, never a caller-supplied forwarding header. Bound
// both the map and total admissions even if every request has a new address.
func oauthLimit(perMinute int, next http.HandlerFunc) http.HandlerFunc {
	var mu sync.Mutex
	peers := map[string]int{}
	var total int
	reset := time.Now().Add(time.Minute)
	return func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		mu.Lock()
		if time.Now().After(reset) {
			clear(peers)
			total, reset = 0, time.Now().Add(time.Minute)
		}
		allowed := total < 10*perMinute && peers[host] < perMinute
		if allowed {
			peers[host]++
			total++
		}
		mu.Unlock()
		if !allowed {
			w.Header().Set("Retry-After", "60")
			apiError(w, 429, "temporarily_unavailable")
			return
		}
		next(w, r)
	}
}

type registration struct {
	Name      string   `json:"client_name"`
	Redirects []string `json:"redirect_uris"`
	Method    string   `json:"token_endpoint_auth_method"`
	Grants    []string `json:"grant_types"`
	Responses []string `json:"response_types"`
}

func (c registration) valid() bool {
	if c.Method != "none" || !slices.Equal(c.Responses, []string{"code"}) ||
		strings.TrimSpace(c.Name) == "" || utf8.RuneCountInString(c.Name) > 48 ||
		strings.IndexFunc(c.Name, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return false
	}
	return slices.Contains(c.Grants, "authorization_code") &&
		(len(c.Grants) == 1 || len(c.Grants) == 2 && slices.Contains(c.Grants, "refresh_token"))
}

func (s *site) registerClient(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || kind != "application/json" {
		apiError(w, 415, "invalid_client_metadata")
		return
	}
	// JSON v2 rejects duplicate fields. Unknown metadata is neither fetched nor stored.
	c := registration{Name: "MCP client", Method: "none", Grants: []string{"authorization_code", "refresh_token"}, Responses: []string{"code"}}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
	if err != nil || json.Unmarshal(data, &c) != nil || !c.valid() {
		apiError(w, 400, "invalid_client_metadata")
		return
	}
	if len(c.Redirects) == 0 || len(c.Redirects) > 8 {
		apiError(w, 400, "invalid_redirect_uri")
		return
	}
	seen := map[string]bool{}
	for _, raw := range c.Redirects {
		key := callbackKey(raw)
		if key == "" || seen[key] {
			apiError(w, 400, "invalid_redirect_uri")
			return
		}
		seen[key] = true
	}
	id := rand.Text()
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `LOCK TABLE poketto_oauth_clients IN SHARE ROW EXCLUSIVE MODE NOWAIT;
 DELETE FROM poketto_oauth_clients WHERE expires_at<=now()`); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO poketto_oauth_clients(id,issuer,name,redirects,refreshable)
 SELECT $1,$2,$3,$4,$5 WHERE (SELECT count(*) FROM poketto_oauth_clients)<4096 RETURNING id`, id, s.issuer(), c.Name, c.Redirects, slices.Contains(c.Grants, "refresh_token")).Scan(&id)
	})
	if err != nil {
		apiError(w, 503, "temporarily_unavailable")
		return
	}
	writeJSON(w, 201, struct {
		registration
		ID string `json:"client_id"`
	}{c, id})
}

var callbackHost = regexp.MustCompile(`(?i)^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)*[a-z](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

func validCallbackHost(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Zone() == ""
	}
	return len(host) <= 253 && callbackHost.MatchString(host)
}

// Preserve the exact spelling, including escaped path and query. Native
// clients may choose a different listening port at authorization time.
func callbackKey(raw string) string {
	if len(raw) > 2048 || strings.ContainsAny(raw, "#\\<>\"{}|^`") || strings.IndexFunc(raw, func(r rune) bool { return r <= 32 || r >= 127 }) >= 0 {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || !strings.HasPrefix(raw, u.Scheme+"://") || !validCallbackHost(u.Hostname()) ||
		strings.HasSuffix(u.Host, ":") || strings.HasPrefix(u.Host, "[") != strings.Contains(u.Hostname(), ":") {
		return ""
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 || port[0] == '0' {
			return ""
		}
	}
	if strings.Contains(u.Path, `\`) || strings.IndexFunc(u.Path, unicode.IsControl) >= 0 {
		return ""
	}
	for segment := range strings.SplitSeq(u.Path, "/") {
		if segment == "." || segment == ".." {
			return ""
		}
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return ""
	}
	for k, values := range query {
		if len(values) != 1 || strings.IndexFunc(k+values[0], unicode.IsControl) >= 0 {
			return ""
		}
		switch strings.ToLower(k) {
		case "code", "state", "iss", "error", "error_description", "error_uri":
			return ""
		}
	}
	local := u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"
	if u.Scheme != "https" && !(local && u.Scheme == "http") {
		return ""
	}
	if u.Scheme == "http" && u.Port() != "" {
		return strings.Replace(raw, u.Host, strings.TrimSuffix(u.Host, ":"+u.Port()), 1)
	}
	return raw
}

func (s *site) oauthClient(ctx context.Context, id, redirect string) (string, error) {
	key := callbackKey(redirect)
	if key != "" && s.issuer() != "" {
		var name string
		var redirects []string
		err := s.pool.QueryRow(ctx, `SELECT name,redirects FROM poketto_oauth_clients
 WHERE id=$1 AND issuer=$2 AND expires_at>statement_timestamp()`, id, s.issuer()).Scan(&name, &redirects)
		if err != nil {
			return "", err
		}
		for _, registered := range redirects {
			if callbackKey(registered) == key {
				return name, nil
			}
		}
	}
	return "", errors.New("invalid OAuth callback")
}
