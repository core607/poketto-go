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
	"strings"
	"time"

	"github.com/core607/poketto-go/internal/account"
	"github.com/core607/poketto-go/internal/media"
	"github.com/core607/poketto-go/internal/notes"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed views/*
var views embed.FS

var pageTemplate = template.Must(template.New("page.html").Funcs(template.FuncMap{
	"number": func(total, index int) int { return total - index },
	"date":   func(t time.Time) string { return t.Local().Format("2006年1月2日") },
	"stamp":  func(t time.Time) string { return t.Local().Format("2006年1月2日 15:04") },
}).ParseFS(views, "views/page.html"))

type site struct {
	accounts *account.Store
	notes    *notes.Store
	media    *media.Store
	uploads  chan struct{}
}

type page struct {
	Page, Username, CSRF, Error, Notice string
	Notes                               []notes.Note
	Note                                notes.Note
	Versions                            []notes.Version
	Expected, Message                   string
}

func New(ctx context.Context, pool *pgxpool.Pool, root string) (http.Handler, error) {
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
	s := &site{accounts: users, notes: ns, media: images, uploads: make(chan struct{}, 2)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /static/notebook.css", func(w http.ResponseWriter, r *http.Request) { http.ServeFileFS(w, r, views, "views/notebook.css") })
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
	return headers(http.NewCrossOriginProtection().Handler(mux)), nil
}

func headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if host != "localhost" && !net.ParseIP(host).IsLoopback() {
			http.Error(w, "仅允许本机访问。", http.StatusForbidden)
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

func setSession(w http.ResponseWriter, r *http.Request, value string, seconds int) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: value, Path: "/", MaxAge: seconds,
		HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteLaxMode})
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
		r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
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
			setSession(w, r, token, 0)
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
		setSession(w, r, token, int(account.SessionTTL.Seconds()))
		http.Redirect(w, r, "/", http.StatusSeeOther)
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
		next(w, r, u, page{Username: u.Username, CSRF: csrf(token)})
	}
}

func (s *site) logout(w http.ResponseWriter, r *http.Request, _ account.User, _ page) {
	if err := s.accounts.Logout(r.Context(), session(r)); err != nil {
		internalError(w)
		return
	}
	setSession(w, r, "", -1)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}
