package site

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/core607/poketto-go/internal/agents"
)

// Login can rotate the browser session. Keep a separate short-lived proof of
// which browser started the request, then pin consent to the signed-in session.
const consentCookie = "__Host-poketto_oauth"

type authorization struct {
	id, name, state string
	grant           agents.CodeGrant
	requested       []string
	browser, signed [32]byte
	expires         time.Time
}

type pendingAuthorizations struct {
	mu      sync.Mutex
	entries map[string]authorization
}

func (p *pendingAuthorizations) start(w http.ResponseWriter, a authorization) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.entries == nil {
		p.entries = map[string]authorization{}
	}
	now := time.Now()
	for id, v := range p.entries {
		if !now.Before(v.expires) {
			delete(p.entries, id)
		}
	}
	if len(p.entries) >= 1024 {
		return false
	}
	proof := rand.Text()
	a.browser = sha256.Sum256([]byte(proof))
	a.expires = now.Add(10 * time.Minute)
	p.entries[a.id] = a
	http.SetCookie(w, &http.Cookie{Name: consentCookie, Value: a.id + "." + proof, Path: "/", MaxAge: 600, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	return true
}

func (p *pendingAuthorizations) returnID(r *http.Request) string {
	cookie, err := r.Cookie(consentCookie)
	if err != nil {
		return ""
	}
	id, proof, _ := strings.Cut(cookie.Value, ".")
	p.mu.Lock()
	defer p.mu.Unlock()
	a, ok := p.entries[id]
	if !ok || a.signed != ([32]byte{}) || !time.Now().Before(a.expires) || a.browser != sha256.Sum256([]byte(proof)) {
		return ""
	}
	return id
}

func (p *pendingAuthorizations) lookup(r *http.Request, id string, take bool) (authorization, bool) {
	cookie, err := r.Cookie(consentCookie)
	if err != nil || session(r) == "" {
		return authorization{}, false
	}
	cid, proof, ok := strings.Cut(cookie.Value, ".")
	if !ok || cid != id {
		return authorization{}, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	a, ok := p.entries[id]
	if !ok || !time.Now().Before(a.expires) || a.browser != sha256.Sum256([]byte(proof)) {
		return authorization{}, false
	}
	signed := sha256.Sum256([]byte(session(r)))
	if a.signed == ([32]byte{}) && r.Method == http.MethodGet && !take {
		a.signed = signed
		p.entries[id] = a
	}
	if a.signed != signed {
		return authorization{}, false
	}
	if take {
		delete(p.entries, id)
	}
	return a, true
}

func (a authorization) response(issuer, key, value string) string {
	v := url.Values{"iss": {issuer}, key: {value}}
	if a.state != "" {
		v.Set("state", a.state)
	}
	sep := "?"
	if strings.Contains(a.grant.RedirectURI, "?") {
		sep = "&"
	}
	return a.grant.RedirectURI + sep + v.Encode()
}

// This issuer has one audience. An omitted resource still binds the grant
// to that exact resource. Never default an explicitly empty parameter.
func (s *site) oauthParams(v url.Values) bool {
	if v.Get("client_id") == "" || (v.Has("resource") && v.Get("resource") != s.issuer()+"/mcp") {
		return false
	}
	for _, values := range v {
		if len(values) != 1 || !utf8.ValidString(values[0]) || strings.IndexFunc(values[0], unicode.IsControl) >= 0 {
			return false
		}
	}
	return true
}

func (s *site) oauthAuthorize(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || len(r.URL.RawQuery) > 8192 {
		apiError(w, 400, "invalid_request")
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || !s.oauthParams(q) || len(q.Get("state")) > 2048 {
		apiError(w, 400, "invalid_request")
		return
	}
	g := agents.CodeGrant{ClientID: q.Get("client_id"), RedirectURI: q.Get("redirect_uri"), Challenge: q.Get("code_challenge"), Resource: s.issuer() + "/mcp"}
	name, err := s.oauthClient(r.Context(), g.ClientID, g.RedirectURI)
	if err != nil {
		apiError(w, 400, "invalid_request")
		return
	}
	a := authorization{name: name, grant: g, state: q.Get("state")}
	reject := func(reason string) { http.Redirect(w, r, a.response(s.issuer(), "error", reason), http.StatusSeeOther) }
	if q.Get("response_type") != "code" {
		reject("unsupported_response_type")
		return
	}
	challenge, err := base64.RawURLEncoding.Strict().DecodeString(g.Challenge)
	if err != nil || len(challenge) != 32 || q.Get("code_challenge_method") != "S256" {
		reject("invalid_request")
		return
	}
	allowed := strings.Fields(oauthScopes)
	a.requested = allowed
	if q.Has("scope") {
		a.requested = nil
		for _, scope := range strings.Split(q.Get("scope"), " ") {
			if scope == "offline_access" {
				continue
			}
			if !slices.Contains(allowed, scope) || slices.Contains(a.requested, scope) {
				reject("invalid_scope")
				return
			}
			a.requested = append(a.requested, scope)
		}
	}
	has := func(scope string) bool { return slices.Contains(a.requested, scope) }
	if len(a.requested) == 0 || ((has("write") || has("media")) && !has("read")) || (has("draft") && !has("steam")) {
		reject("invalid_scope")
		return
	}
	var id [16]byte
	rand.Read(id[:])
	a.id = hex.EncodeToString(id[:])
	if !s.pending.start(w, a) {
		reject("temporarily_unavailable")
		return
	}
	http.Redirect(w, r, "/agents?oauth="+a.id, http.StatusSeeOther)
}

func (s *site) oauthToken(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	kind, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if e != nil || kind != "application/x-www-form-urlencoded" || r.URL.RawQuery != "" || r.ParseForm() != nil || !s.oauthParams(r.PostForm) {
		apiError(w, 400, "invalid_request")
		return
	}
	v := r.PostForm
	if len(r.Header.Values("Authorization")) != 0 || v.Has("client_assertion") || v.Get("client_secret") != "" {
		apiError(w, 400, "invalid_client")
		return
	}
	var tokens agents.Tokens
	var err error
	resource := s.issuer() + "/mcp"
	clientID := v.Get("client_id")
	switch v.Get("grant_type") {
	case "authorization_code":
		if v.Get("code") == "" || v.Get("redirect_uri") == "" || v.Get("code_verifier") == "" || v.Has("refresh_token") {
			apiError(w, 400, "invalid_request")
			return
		}
		g := agents.CodeGrant{ClientID: clientID, RedirectURI: v.Get("redirect_uri"), Resource: resource}
		var refreshable bool
		e := s.pool.QueryRow(r.Context(), `SELECT refreshable FROM poketto_oauth_clients WHERE id=$1 AND issuer=$2`, clientID, s.issuer()).Scan(&refreshable)
		if e != nil {
			apiError(w, 400, "invalid_grant")
			return
		}
		tokens, err = s.keys.Exchange(r.Context(), g, v.Get("code"), v.Get("code_verifier"), refreshable)
	case "refresh_token":
		if v.Get("refresh_token") == "" || v.Has("code") || v.Has("scope") && v.Get("scope") == "" {
			apiError(w, 400, "invalid_request")
			return
		}
		scope := strings.Split(v.Get("scope"), " ")
		scope = slices.DeleteFunc(scope, func(s string) bool { return s == "offline_access" })
		if len(scope) == 0 {
			apiError(w, 400, "invalid_scope")
			return
		}
		tokens, err = s.keys.Refresh(r.Context(), clientID, resource, v.Get("refresh_token"), strings.Join(scope, " "))
	default:
		apiError(w, 400, "unsupported_grant_type")
		return
	}
	switch {
	case errors.Is(err, agents.ErrDenied):
		apiError(w, 400, "invalid_grant")
	case errors.Is(err, agents.ErrInvalid):
		apiError(w, 400, "invalid_scope")
	case err != nil:
		apiError(w, 503, "temporarily_unavailable")
	default:
		out := responseMap{"token_type": "Bearer", "access_token": tokens.AccessToken, "expires_in": tokens.ExpiresIn, "scope": tokens.Permissions.Scope()}
		if tokens.RefreshToken != "" {
			out["refresh_token"] = tokens.RefreshToken
		}
		writeJSON(w, 200, out)
	}
}
