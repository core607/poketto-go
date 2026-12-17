package site

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	"github.com/core607/poketto-go/internal/account"
	"github.com/core607/poketto-go/internal/media"
	"github.com/core607/poketto-go/internal/notes"
)

// The optional same-origin gateway forwards only page and asset reads to a
// dedicated loopback Next.js server. Its process never receives a login cookie,
// MCP credentials or a browser write. A standalone ingress can route these paths instead.
func webHandler(goSite http.Handler, raw string) (http.Handler, error) {
	if raw == "" {
		return goSite, nil
	}
	endpoint, err := url.Parse(raw)
	if err != nil || endpoint.Scheme != "http" || !net.ParseIP(endpoint.Hostname()).IsLoopback() || endpoint.User != nil || endpoint.Port() == "" || endpoint.Path != "" || endpoint.RawQuery != "" || endpoint.Fragment != "" {
		return nil, errors.New("POKETTO_WEB_URL requires an HTTP loopback address and port")
	}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(endpoint)
			r.Out.Header = make(http.Header)
			// Next extracts this request's script nonce from the policy.
			r.Out.Header.Set("Content-Security-Policy", r.In.Header.Get("Content-Security-Policy"))
			for _, name := range []string{"Accept", "Accept-Encoding", "Accept-Language", "User-Agent", "If-None-Match", "If-Modified-Since", "Rsc", "Next-Router-State-Tree", "Next-Router-Prefetch", "Next-Router-Segment-Prefetch", "Next-Url"} {
				if v := r.In.Header.Values(name); len(v) > 0 {
					r.Out.Header[http.CanonicalHeaderKey(name)] = v
				}
			}
			r.Out.Body = nil
			r.Out.ContentLength = 0
			r.Out.TransferEncoding = nil
		},
		ModifyResponse: func(res *http.Response) error {
			res.Header.Del("Set-Cookie")
			res.Header.Del("Content-Security-Policy")
			res.Header.Del("X-Powered-By")
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			http.Error(w, "页面服务暂时不可用，请稍后再试。", http.StatusBadGateway)
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if r.Method != http.MethodGet && r.Method != http.MethodHead || path == "/mcp" || strings.HasPrefix(path, "/oauth/") || strings.HasPrefix(path, "/.well-known/oauth-") || path == "/steam/callback" || strings.HasPrefix(path, "/api/") || strings.HasPrefix(path, "/media/") || strings.HasPrefix(path, "/static/") || strings.HasPrefix(path, "/p/") && strings.Contains(path, "/image/") {
			goSite.ServeHTTP(w, r)
			return
		}
		var nonce [18]byte
		rand.Read(nonce[:])
		policy := "default-src 'self'; base-uri 'none'; object-src 'none'; frame-ancestors 'none'; form-action 'self' https://steamcommunity.com/openid/login; img-src 'self' blob: data:; script-src 'self' 'nonce-" + hex.EncodeToString(nonce[:]) + "'; style-src 'self' 'unsafe-inline'"
		w.Header().Set("Content-Security-Policy", policy)
		r = r.Clone(r.Context())
		r.Header.Set("Content-Security-Policy", policy)
		if strings.HasPrefix(path, "/_next/static/") {
			w.Header().Del("Cache-Control")
		}
		proxy.ServeHTTP(w, r)
	}), nil
}

type apiFunc func(http.ResponseWriter, *http.Request, account.User)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func apiError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if kind != "application/json" {
		apiError(w, 415, "请以 JSON 格式提交。")
		return false
	}
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil || d.Decode(new(any)) != io.EOF {
		apiError(w, 400, "提交格式有误，或内容过大。")
		return false
	}
	return true
}
func (s *site) apiPublic(next apiFunc) http.HandlerFunc  { return s.apiHandler(next, false) }
func (s *site) apiPrivate(next apiFunc) http.HandlerFunc { return s.apiHandler(next, true) }
func (s *site) apiHandler(next apiFunc, private bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := session(r)
		u, err := s.accounts.Session(r.Context(), token)
		if err != nil && !errors.Is(err, account.ErrSession) {
			apiError(w, 503, "暂时无法验证会话。")
			return
		}
		if private && err != nil {
			apiError(w, 401, "请先登录。")
			return
		}
		if r.Method == http.MethodPost {
			if token == "" || r.Header.Get("Origin") != s.origin(r) || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(csrf(token))) != 1 {
				apiError(w, 403, "会话已更改，请刷新页面后重试。")
				return
			}
			limit := int64(64 << 10)
			if r.URL.Path == "/api/notes/save" {
				limit = notes.MaxAttachments*media.MaxBytes + (2 << 20)
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}
		next(w, r, u)
	}
}
func (s *site) registerAPI(mux *http.ServeMux) {
	// Auth subrequests must never rely on the status of an HTML page shell.
	mux.HandleFunc("GET /api/admission", s.apiPrivate(func(w http.ResponseWriter, r *http.Request, u account.User) {
		w.WriteHeader(http.StatusNoContent)
	}))
	mux.HandleFunc("GET /api/session", s.apiPublic(s.apiSession))
	mux.HandleFunc("POST /api/login", s.apiPublic(s.apiLogin))
	mux.HandleFunc("POST /api/register", s.apiPublic(s.apiLogin))
	mux.HandleFunc("POST /api/logout", s.apiPrivate(s.apiLogout))
	s.registerNotesAPI(mux)
	s.registerCommunityAPI(mux)
	s.registerSteamAPI(mux)
	s.registerAgentsAPI(mux)
}
func (s *site) apiSession(w http.ResponseWriter, r *http.Request, u account.User) {
	token := session(r)
	if u.ID == "" && !validGuestToken(token) {
		var data [16]byte
		rand.Read(data[:])
		token = hex.EncodeToString(data[:])
		s.setSession(w, r, token, 0)
	}
	s.sessionJSON(w, r, u, token)
}
func validGuestToken(token string) bool {
	_, err := hex.DecodeString(token)
	return len(token) == 32 && err == nil
}
func (s *site) sessionJSON(w http.ResponseWriter, r *http.Request, u account.User, token string) {
	var user any
	if u.ID != "" {
		p, err := s.community.Profile(r.Context(), u.ID, u.Username)
		if err != nil {
			apiError(w, 503, "个人资料暂时不可用。")
			return
		}
		user = responseMap{"username": u.Username, "displayName": p.DisplayName, "isBot": p.IsBot}
	}
	writeJSON(w, 200, responseMap{"user": user, "csrf": csrf(token), "registration": !s.registrationClosed})
}
func (s *site) apiLogin(w http.ResponseWriter, r *http.Request, u account.User) {
	if u.ID != "" {
		apiError(w, 409, "请先退出当前账号。")
		return
	}
	var in struct{ Username, Password string }
	if !readJSON(w, r, &in) {
		return
	}
	action := s.accounts.Login
	if r.URL.Path == "/api/register" {
		if s.registrationClosed {
			apiError(w, 403, "本站暂未开放注册。")
			return
		}
		action = s.accounts.Register
	}
	user, token, err := action(r.Context(), in.Username, in.Password)
	switch {
	case errors.Is(err, account.ErrInvalid):
		apiError(w, 422, "用户名为 3–32 位英文字母、数字、下划线或短横线。密码至少 10 字节。")
	case errors.Is(err, account.ErrTaken):
		apiError(w, 409, "这个用户名已被使用。")
	case errors.Is(err, account.ErrCredentials):
		apiError(w, 401, "用户名或密码不正确。")
	case err != nil:
		apiError(w, 503, "现在无法登录，请稍后重试。")
	default:
		s.setSession(w, r, token, int(account.SessionTTL.Seconds()))
		s.sessionJSON(w, r, user, token)
	}
}
func (s *site) apiLogout(w http.ResponseWriter, r *http.Request, _ account.User) {
	if err := s.accounts.Logout(r.Context(), session(r)); err != nil {
		apiError(w, 503, "退出失败，请重试。")
		return
	}
	s.setSession(w, r, "", -1)
	writeJSON(w, 200, responseMap{"ok": true})
}
