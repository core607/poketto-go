package site

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/core607/poketto-go/internal/account"
	"github.com/core607/poketto-go/internal/agents"
	"github.com/core607/poketto-go/internal/steam"
)

func (s *site) registerOAuth(mux *http.ServeMux) {
	if s.issuer() == "" {
		return
	}
	s.registerDiscovery(mux)
	mux.HandleFunc("GET /oauth/authorize", oauthLimit(60, s.oauthAuthorize))
	mux.HandleFunc("POST /oauth/token", oauthLimit(120, s.oauthToken))
	mux.HandleFunc("GET /api/agents/consent", s.apiPrivate(s.showConsent))
	mux.HandleFunc("POST /api/agents/consent", s.apiPrivate(s.submitConsent))
}

const expiredConsent = "授权请求已过期或浏览器会话已更改。请从客户端重新连接。"

type consentDecision struct {
	Alias                                     string
	ID, WorkspacePolicy, Link                 string
	Approve                                   *bool
	Read, Media, Write, Profile, Steam, Draft bool
}

func (s *site) showConsent(w http.ResponseWriter, r *http.Request, u account.User) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	a, ok := s.pending.lookup(r, q.Get("id"), false)
	if err != nil || len(q["id"]) != 1 || !ok {
		apiError(w, 400, expiredConsent)
		return
	}
	link, err := s.steam.Connection(r.Context(), u.ID)
	if err != nil && !errors.Is(err, steam.ErrNotConnected) {
		apiSteamError(w, err)
		return
	}
	writeJSON(w, 200, responseMap{"name": a.name, "redirectURI": a.grant.RedirectURI, "requested": a.requested,
		"origin": s.issuer(), "link": link.ID, "demo": link.Demo, "workspace": s.copies, "sbSave": s.stageSaves})
}

func (s *site) submitConsent(w http.ResponseWriter, r *http.Request, u account.User) {
	var in consentDecision
	if !readJSON(w, r, &in) {
		return
	}
	redirect, status := s.decide(r, u, in)
	if status != 200 {
		apiError(w, status, redirect)
		return
	}
	writeJSON(w, 200, responseMap{"redirect": redirect})
}

// Check the same business permissions and workspace disclosure as a static
// key. Neither the client nor a stale browser tab can choose the active link.
func (s *site) decide(r *http.Request, u account.User, in consentDecision) (string, int) {
	ctx := r.Context()
	a, ok := s.pending.lookup(r, in.ID, false)
	if !ok || in.Approve == nil {
		return expiredConsent, 400
	}
	if !*in.Approve {
		if _, ok = s.pending.lookup(r, in.ID, true); !ok {
			return expiredConsent, 400
		}
		return a.response(s.issuer(), "error", "access_denied"), 200
	}
	if s.staleWorkspacePolicy("issue", in.WorkspacePolicy) {
		return workspaceConflict, 409
	}
	if !agents.ValidAlias(in.Alias) {
		return invalidAlias, 422
	}
	p := agents.Permissions{Read: in.Read, Media: in.Media, Write: in.Write, Profile: in.Profile, Draft: in.Draft, Workspace: s.copies}
	if in.Steam {
		link, err := s.steam.Connection(ctx, u.ID)
		if err != nil || link.ID == "" || link.ID != in.Link {
			return "游戏库连接已更改，请重新确认权限。", 409
		}
		p.SteamID = link.ID
	}
	for scope := range strings.FieldsSeq(p.Scope()) {
		if !slices.Contains(a.requested, scope) {
			return "所选权限超出了该应用请求的范围。", 403
		}
	}
	if p.Scope() == "" || (p.Write || p.Media) && !p.Read || p.Draft && !in.Steam {
		return "请选择所需权限，并确认相关读取权限。", 422
	}
	tag, err := s.pool.Exec(ctx, `UPDATE poketto_oauth_clients SET expires_at=now()+interval '90 days'
 WHERE id=$1 AND issuer=$2 AND expires_at>statement_timestamp()`, a.grant.ClientID, s.issuer())
	if err != nil {
		return "暂时无法验证客户端。", 503
	}
	if tag.RowsAffected() != 1 {
		return expiredConsent, 400
	}
	// Take once, before issuance. A lost response cannot create a second grant.
	if _, ok = s.pending.lookup(r, in.ID, true); !ok {
		return expiredConsent, 400
	}
	code, err := s.keys.Authorize(ctx, u.ID, a.name, in.Alias, p, a.grant)
	if err != nil {
		return "授权未确认，请在连接管理里检查后重新发起。", 503
	}
	return a.response(s.issuer(), "code", code), 200
}

type consentForm struct {
	ID, Name, Callback string
	Requested          map[string]bool
}

func (s *site) browserConsent(w http.ResponseWriter, r *http.Request, u account.User, p page, v agentPage) {
	if r.Method == http.MethodPost {
		fields := r.PostForm
		on := func(name string) bool { return fields.Get(name) == "on" }
		approve := fields.Get("decision") == "approve"
		location, status := s.decide(r, u, consentDecision{ID: fields.Get("id"), Approve: &approve, WorkspacePolicy: fields.Get("workspacePolicy"), Link: fields.Get("link"),
			Read: on("read"), Media: on("media"), Write: on("write"), Profile: on("profile"), Steam: on("steam"), Draft: on("draft")})
		if status != 200 {
			http.Error(w, location, status)
			return
		}
		http.Redirect(w, r, location, http.StatusSeeOther)
		return
	}
	a, ok := s.pending.lookup(r, r.URL.Query().Get("oauth"), false)
	if !ok {
		http.Error(w, expiredConsent, 400)
		return
	}
	v.Consent = &consentForm{ID: a.id, Name: a.name, Callback: a.grant.RedirectURI, Requested: map[string]bool{}}
	for _, scope := range a.requested {
		v.Consent.Requested[scope] = true
	}
	// Only a reviewed callback's validated origin may receive a form redirect.
	target, _ := url.Parse(a.grant.RedirectURI)
	const policy = "Content-Security-Policy"
	w.Header().Set(policy, strings.Replace(w.Header().Get(policy), "form-action 'self'", "form-action 'self' "+target.Scheme+"://"+target.Host, 1))
	p.Page, p.Agents = "agents", v
	render(w, 200, p)
}
