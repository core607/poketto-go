// Package site owns the loopback web interface. Every storage call uses the
// account resolved for this request, independent of submitted fields.
package site

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"errors"
	"html/template"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/core607/poketto-go/internal/account"
	"github.com/core607/poketto-go/internal/agents"
	"github.com/core607/poketto-go/internal/community"
	"github.com/core607/poketto-go/internal/guestcmd"
	"github.com/core607/poketto-go/internal/media"
	"github.com/core607/poketto-go/internal/notes"
	"github.com/core607/poketto-go/internal/sandbox"
	"github.com/core607/poketto-go/internal/steam"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/semaphore"
)

//go:embed views/*
var views embed.FS

var pageTemplate = template.Must(template.New("page.html").Funcs(template.FuncMap{
	"minutes": steamMinutes,
	"number":  func(total, index int) int { return total - index },
	"date":    func(t time.Time) string { return t.Local().Format("2006年1月2日") },
	"stamp":   func(t time.Time) string { return t.Local().Format("2006年1月2日 15:04") },
}).ParseFS(views, "views/*.html"))

type site struct {
	pending            pendingAuthorizations
	pool               *pgxpool.Pool
	community          *community.Store
	steam              *steam.Store
	keys               *agents.Store
	routes             *sandbox.Router
	copies             bool
	stageSaves         bool
	publicHost         string
	registrationClosed bool
	toolbox            []byte
	mcpBuffers         *semaphore.Weighted

	accounts *account.Store
	notes    *notes.Store
	media    *media.Store
	uploads  chan struct{}
}

type page struct {
	Origin, Nav, Title                 string
	Community, Steam, Agents, Personal any
	World, IsBot                       bool

	Page, Username, CSRF, Error, Notice string
	Notes                               []notes.Note
	Note                                notes.Note
	Versions                            []notes.Version
	Expected, Message                   string
}

type Server struct {
	http.Handler
	site *site
}

func New(ctx context.Context, pool *pgxpool.Pool, root string) (*Server, error) {
	ns, err := notes.New(root)
	if err != nil {
		return nil, err
	}
	images, err := media.New(root)
	if err != nil {
		return nil, err
	}
	users, err := account.New(ctx, pool, ns.Ensure)
	if err != nil {
		return nil, err
	}
	sea, err := steam.New(ctx, pool)
	if err != nil {
		return nil, err
	}
	public, err := community.New(ctx, pool)
	if err != nil {
		return nil, err
	}
	if _, err := pool.Exec(ctx, clientSchema); err != nil {
		return nil, err
	}
	keys, err := agents.New(ctx, pool)
	if err != nil {
		return nil, err
	}
	mib := 64
	if raw := os.Getenv("POKETTO_MCP_BUFFER_MIB"); raw != "" {
		mib, err = strconv.Atoi(raw)
		if err != nil || mib < 12 || mib > 65536 {
			return nil, errors.New("POKETTO_MCP_BUFFER_MIB must be between 12 and 65536")
		}
	}
	s := &site{mcpBuffers: semaphore.NewWeighted(int64(mib) << 20), pool: pool, steam: sea, community: public, keys: keys, accounts: users, notes: ns, media: images, uploads: make(chan struct{}, 2)}
	switch os.Getenv("POKETTO_SB_SAVES") {
	case "":
	case "on":
		if os.Getenv("POKETTO_COPY_STORAGE") != "on" {
			return nil, errors.New("sb saves require working copies")
		}
		s.stageSaves = true
	default:
		return nil, errors.New("invalid POKETTO_SB_SAVES")
	}
	socket, profile := os.Getenv("POKETTO_SANDCRAB_SOCKET"), os.Getenv("POKETTO_SANDCRAB_PROFILE")
	raw, state := os.Getenv("POKETTO_SANDCRAB_NODES"), os.Getenv("POKETTO_SANDCRAB_STATE")
	storage := os.Getenv("POKETTO_COPY_STORAGE")
	if raw != "" || state != "" {
		if socket != "" || profile != "" || storage != "on" {
			return nil, errors.New("Sandcrab nodes require copy storage and no single socket or profile")
		}
		s.routes, err = sandbox.NewRouter(raw, state, s.stageSaves)
		if err != nil {
			return nil, err
		}
	} else if socket != "" {
		connect := sandbox.New
		if s.stageSaves {
			connect = sandbox.NewStagingClient
		}
		client, err := connect(socket, profile)
		if err != nil {
			return nil, errors.New("invalid Sandcrab socket or profile")
		}
		if storage == "on" {
			if err := client.CheckCopies(ctx); err != nil {
				return nil, err
			}
		}
		s.routes = sandbox.Local(client)
	}
	if storage != "" {
		if storage != "on" || s.routes == nil {
			return nil, errors.New("POKETTO_COPY_STORAGE needs on and a Sandcrab profile")
		}
		tools, err := guestcmd.Registry()
		if err != nil {
			return nil, err
		}
		s.toolbox = tools.Manifest()
		s.copies = true
	}
	if raw := os.Getenv("POKETTO_PUBLIC_URL"); raw != "" {
		u, e := url.Parse(raw)
		if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || strings.TrimSuffix(raw, "/") != "https://"+u.Host {
			return nil, errors.New("POKETTO_PUBLIC_URL must be an HTTPS origin")
		}
		s.publicHost = u.Host
	}
	switch os.Getenv("POKETTO_REGISTRATION") {
	case "closed":
		s.registrationClosed = true
	case "open", "":
	default:
		return nil, errors.New("POKETTO_REGISTRATION must be open or closed")
	}
	mux := http.NewServeMux()
	s.registerAPI(mux)
	for _, name := range []string{"notebook", "community", "steam", "personal", "agents"} {
		mux.HandleFunc("GET /static/"+name+".css", func(w http.ResponseWriter, r *http.Request) { http.ServeFileFS(w, r, views, "views/"+name+".css") })
	}
	mux.HandleFunc("GET /static/card.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		http.ServeFileFS(w, r, views, "views/card.js")
	})
	s.registerPersonal(mux)
	s.registerSteam(mux)
	s.registerCommunity(mux)
	s.registerAgents(mux)
	s.registerOAuth(mux)
	mux.HandleFunc("GET /login", s.auth)
	mux.HandleFunc("GET /register", s.auth)
	mux.HandleFunc("POST /login", s.auth)
	mux.HandleFunc("POST /register", s.auth)
	mux.HandleFunc("POST /logout", s.private(s.logout))
	mux.HandleFunc("GET /{$}", s.private(s.index))
	mux.HandleFunc("GET /new", s.private(s.edit))
	mux.HandleFunc("GET /notes/{id}", s.private(s.edit))
	mux.HandleFunc("GET /notes/{id}/history", s.private(s.history))
	mux.HandleFunc("POST /save", s.private(s.save))
	mux.HandleFunc("POST /restore", s.private(s.restore))
	mux.HandleFunc("GET /media/{digest}", s.private(s.image))
	handler, err := webHandler(mux, os.Getenv("POKETTO_WEB_URL"))
	if err != nil {
		return nil, err
	}
	return &Server{s.headers(http.NewCrossOriginProtection().Handler(handler)), s}, nil
}

func (s *site) headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		forms := "'self'"
		if r.URL.Path == "/steam" || r.URL.Path == "/steam/link" {
			forms += " https://steamcommunity.com/openid/login"
		}
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; base-uri 'none'; form-action "+forms+"; frame-ancestors 'none'")
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if (s.publicHost != "" && !strings.EqualFold(r.Host, s.publicHost)) || (s.publicHost == "" && host != "localhost" && !net.ParseIP(host).IsLoopback()) {
			http.Error(w, "访问地址不正确。", http.StatusForbidden)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func render(w http.ResponseWriter, status int, p page) {
	var buf bytes.Buffer
	if err := pageTemplate.Execute(&buf, p); err != nil {
		internalError(w)
		return
	}
	if p.Nav == "profile" {
		const header = "Content-Security-Policy"
		w.Header().Set(header, w.Header().Get(header)+"; script-src 'self'; connect-src 'self'")
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	buf.WriteTo(w)
}

func internalError(w http.ResponseWriter) {
	http.Error(w, "暂时无法完成操作，请重新打开笔记确认保存状态。", http.StatusInternalServerError)
}

const cookieName = "poketto_session"

func session(r *http.Request) string {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

func (s *site) setSession(w http.ResponseWriter, r *http.Request, value string, seconds int) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: value, Path: "/", MaxAge: seconds,
		HttpOnly: true, Secure: s.publicHost != "" || r.TLS != nil, SameSite: http.SameSiteLaxMode})
}

// A random anonymous cookie protects the login form. Signing in replaces
// that cookie, invalidating old forms, including those in other tabs.
func csrf(cookie string) string {
	digest := sha256.Sum256([]byte("poketto-form\n" + cookie))
	return hex.EncodeToString(digest[:])
}

func parsePost(w http.ResponseWriter, r *http.Request) bool {
	var err error
	if r.URL.Path == "/save" {
		r.Body = http.MaxBytesReader(w, r.Body, notes.MaxAttachments*media.MaxBytes+(2<<20))
		err = r.ParseMultipartForm(2 << 20)
	} else {
		limit := int64(8 << 10)
		if r.URL.Path == "/profile" || strings.HasSuffix(r.URL.Path, "/comment") {
			limit = 32 << 10
		}
		if r.URL.Path == "/steam/showcase" {
			// Form encoding may use twelve bytes per Unicode character.
			limit = 64 << 10
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		err = r.ParseForm()
	}
	if err != nil {
		var over *http.MaxBytesError
		if errors.As(err, &over) {
			http.Error(w, "提交内容太大。", http.StatusRequestEntityTooLarge)
		} else {
			http.Error(w, "表单格式有误。", http.StatusBadRequest)
		}
		return false
	}
	token := session(r)
	if token == "" || subtle.ConstantTimeCompare([]byte(r.PostForm.Get("csrf")), []byte(csrf(token))) != 1 {
		http.Error(w, "页面已失效，请刷新后重试。", http.StatusForbidden)
		return false
	}
	return true
}

func (s *site) auth(w http.ResponseWriter, r *http.Request) {
	if s.registrationClosed && r.URL.Path == "/register" {
		http.NotFound(w, r)
		return
	}
	p := page{Page: strings.TrimPrefix(r.URL.Path, "/")}
	if r.Method != http.MethodPost {
		token := session(r)
		if _, err := s.accounts.Session(r.Context(), token); err == nil {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		} else if !errors.Is(err, account.ErrSession) {
			internalError(w)
			return
		}
		if len(token) != 32 {
			var guest [16]byte
			rand.Read(guest[:])
			token = hex.EncodeToString(guest[:])
			s.setSession(w, r, token, 0)
		}
		p.CSRF = csrf(token)
		render(w, http.StatusOK, p)
		return
	}
	if !parsePost(w, r) {
		return
	}
	p.CSRF = csrf(session(r))
	action := s.accounts.Login
	if p.Page == "register" {
		action = s.accounts.Register
	}
	_, token, err := action(r.Context(), r.PostForm.Get("username"), r.PostForm.Get("password"))
	switch {
	case err == nil:
		s.setSession(w, r, token, int(account.SessionTTL.Seconds()))
		destination := "/"
		if id := s.pending.returnID(r); id != "" {
			destination = "/agents?oauth=" + id
		}
		http.Redirect(w, r, destination, http.StatusSeeOther)
		return
	case errors.Is(err, account.ErrInvalid):
		p.Error = "请检查用户名和密码的长度与格式。"
	case errors.Is(err, account.ErrTaken):
		p.Error = "这个用户名已被使用，请换一个。"
	case errors.Is(err, account.ErrCredentials):
		p.Error = "用户名或密码不正确。"
	default:
		internalError(w)
		return
	}
	render(w, http.StatusUnprocessableEntity, p)
}

type privateHandler func(http.ResponseWriter, *http.Request, account.User, page)

func (s *site) private(next privateHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := session(r)
		u, err := s.accounts.Session(r.Context(), token)
		if errors.Is(err, account.ErrSession) {
			if r.Method == http.MethodPost || r.PathValue("digest") != "" {
				http.Error(w, "请先登录。", http.StatusUnauthorized)
				return
			}
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		if err != nil {
			internalError(w)
			return
		}
		if r.Method == http.MethodPost {
			if r.URL.Path == "/save" {
				select {
				case s.uploads <- struct{}{}:
					defer func() { <-s.uploads }()
				default:
					http.Error(w, "已有笔记正在保存，请稍后重试。", http.StatusServiceUnavailable)
					return
				}
			}
			if !parsePost(w, r) {
				return
			}
		}
		next(w, r, u, page{Username: u.Username, IsBot: u.IsBot, CSRF: csrf(token), Origin: s.origin(r)})
	}
}

func (s *site) logout(w http.ResponseWriter, r *http.Request, _ account.User, _ page) {
	if err := s.accounts.Logout(r.Context(), session(r)); err != nil {
		internalError(w)
		return
	}
	s.setSession(w, r, "", -1)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// In proxy mode the configured origin is the only permitted public authority.
// Forwarded host and protocol headers are never trusted.
func (s *site) origin(r *http.Request) string {
	if s.publicHost != "" {
		return "https://" + s.publicHost
	}
	return "http://" + r.Host
}

func (s *site) optional(next privateHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := session(r)
		u, err := s.accounts.Session(r.Context(), token)
		if errors.Is(err, account.ErrSession) {
			next(w, r, account.User{}, page{})
			return
		}
		if err != nil {
			internalError(w)
			return
		}
		next(w, r, u, page{Username: u.Username, IsBot: u.IsBot, CSRF: csrf(token), Origin: s.origin(r)})
	}
}
