package site

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/core607/poketto-go/internal/testdb"
)

const oauthOrigin = "https://notes.example"
const oauthCallback = "https://reader.example/cb?source=web"

type oauthBrowser struct {
	*testing.T
	h                       *Server
	cookies                 map[string]*http.Cookie
	token, client, verifier string
}

func (b *oauthBrowser) do(method, path, content, body string, status int) *httptest.ResponseRecorder {
	b.Helper()
	r := httptest.NewRequest(method, oauthOrigin+path, strings.NewReader(body))
	if content != "" {
		r.Header.Set("Content-Type", content)
	}
	if path == "/mcp" {
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("MCP-Protocol-Version", "2025-11-25")
		if b.token != "" {
			r.Header.Set("Authorization", "Bearer "+b.token)
		}
	} else if strings.HasPrefix(path, "/api/") || strings.HasPrefix(path, "/agents") || path == "/login" {
		for _, c := range b.cookies {
			r.AddCookie(c)
		}
		if method == "POST" {
			r.Header.Set("Origin", oauthOrigin)
			if b.token != "" {
				r.Header.Set("X-CSRF-Token", csrf(b.token))
			}
		}
	}
	w := httptest.NewRecorder()
	b.h.ServeHTTP(w, r)
	if w.Code != status {
		b.Fatalf("%s %s got %d want %d", method, strings.Split(path, "?")[0], w.Code, status)
	}
	for _, c := range w.Result().Cookies() {
		if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
			b.Fatal("unsafe cookie")
		}
		b.cookies[c.Name] = c
	}
	return w
}

func (b *oauthBrowser) post(path string, payload any, status int) map[string]any {
	b.Helper()
	raw, _ := json.Marshal(payload)
	w := b.do("POST", path, "application/json", string(raw), status)
	var data map[string]any
	if status == 200 || status == 201 {
		if json.Unmarshal(w.Body.Bytes(), &data) != nil {
			b.Fatal("expected JSON")
		}
	}
	return data
}

func oauthSetup(t *testing.T) *oauthBrowser {
	t.Helper()
	ctx, pool := testdb.Open(t)
	t.Setenv("POKETTO_PUBLIC_URL", oauthOrigin)
	h, err := New(ctx, pool, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b := &oauthBrowser{T: t, h: h, cookies: map[string]*http.Cookie{}, verifier: strings.Repeat("v", 43)}
	client := b.post("/oauth/register", responseMap{"redirect_uris": []string{oauthCallback}, "client_name": "Mobile reader", "token_endpoint_auth_method": "none"}, 201)
	b.client = client["client_id"].(string)
	return b
}

func (b *oauthBrowser) params() url.Values {
	sum := sha256.Sum256([]byte(b.verifier))
	return url.Values{"client_id": {b.client}, "response_type": {"code"}, "redirect_uri": {oauthCallback}, "scope": {"read write"}, "state": {"state + &"}, "resource": {oauthOrigin + "/mcp"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}}
}

func (b *oauthBrowser) start() string {
	w := b.do("GET", "/oauth/authorize?"+b.params().Encode(), "", "", 303)
	id := strings.TrimPrefix(w.Header().Get("Location"), "/agents?oauth=")
	if len(id) != 32 {
		b.Fatal("missing authorization request")
	}
	return id
}

func (b *oauthBrowser) signIn() {
	b.do("GET", "/api/session", "", "", 200)
	b.token = b.cookies[cookieName].Value
	b.post("/api/register", responseMap{"username": "Writer", "password": "a secure local password"}, 200)
	b.token = b.cookies[cookieName].Value
}

func (b *oauthBrowser) redeem(v url.Values, status int) map[string]string {
	b.Helper()
	w := b.do("POST", "/oauth/token", "application/x-www-form-urlencoded", v.Encode(), status)
	var reply map[string]any
	if w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &reply) != nil {
		b.Fatal("uncacheable JSON required")
	}
	if status == 400 {
		return map[string]string{"error": reply["error"].(string)}
	}
	if reply["scope"] != "read" || reply["token_type"] != "Bearer" || reply["expires_in"] != float64(600) {
		b.Fatal("wrong token privileges")
	}
	return map[string]string{"access": reply["access_token"].(string), "refresh": reply["refresh_token"].(string)}
}

func TestOAuthBrowserToMCP(t *testing.T) {
	b := oauthSetup(t)
	const call = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"repo_exec","arguments":{}}}`
	mcp := func(status int) *httptest.ResponseRecorder {
		return b.do("POST", "/mcp", "application/json", call, status)
	}
	if !strings.Contains(mcp(401).Header().Get("WWW-Authenticate"), `resource_metadata="`+oauthOrigin+`/.well-known/oauth-protected-resource/mcp"`) {
		t.Fatal("missing discovery")
	}
	id := b.start()
	consent := "/api/agents/consent"
	info := consent + "?id=" + id
	b.do("GET", info, "", "", 401)
	b.signIn()
	if !strings.Contains(b.do("GET", "/api/agents", "", "", 200).Body.String(), `"keys":[]`) {
		t.Fatal("implicit approval")
	}
	approve := responseMap{"approve": true, "id": id, "read": true}
	b.post(consent, approve, 400)
	proof := b.cookies[consentCookie]
	delete(b.cookies, consentCookie)
	b.do("GET", info, "", "", 400)
	b.cookies[consentCookie] = proof
	page := b.do("GET", info, "", "", 200).Body.String()
	if !strings.Contains(page, "Mobile reader") || !strings.Contains(page, `"requested":["read","write"]`) {
		t.Fatal("wrong consent request")
	}
	sessionToken := b.token
	b.token = ""
	b.post(consent, approve, 403)
	b.token = sessionToken
	b.post(consent, responseMap{"id": id, "approve": true, "profile": true}, 403)
	b.post(consent, responseMap{"id": id, "approve": true, "write": true}, 422)
	b.post(consent, responseMap{"id": id, "approve": true, "read": true, "alias": "bad\nlabel"}, 422)
	approve["alias"] = "desktop"
	result := b.post(consent, approve, 200)
	b.post(consent, approve, 400)
	target, err := url.Parse(result["redirect"].(string))
	if err != nil || target.Host != "reader.example" || target.Query().Get("iss") != oauthOrigin || target.Query().Get("state") != "state + &" || target.Query().Get("source") != "web" {
		t.Fatal("callback mismatch")
	}
	v := url.Values{"grant_type": {"authorization_code"}, "client_id": {b.client}, "code": {target.Query().Get("code")}, "code_verifier": {strings.Repeat("x", 43)}, "redirect_uri": {oauthCallback}}
	b.redeem(v, 400)
	v.Set("code_verifier", b.verifier)
	v.Set("resource", "https://other.example/mcp")
	b.redeem(v, 400)
	v.Del("resource")
	pair := b.redeem(v, 200)
	var listing struct {
		Keys []struct {
			ID, Alias, Name string
			Revision        int64
		}
	}
	first := func() string {
		t.Helper()
		page := b.do("GET", "/api/agents", "", "", 200)
		if json.Unmarshal(page.Body.Bytes(), &listing) != nil || len(listing.Keys) != 1 || listing.Keys[0].Name != "Mobile reader" || listing.Keys[0].Revision != 1 {
			t.Fatal("unexpected client identity or revision")
		}
		return listing.Keys[0].Alias
	}
	if first() != "desktop" || strings.Contains(target.String(), "desktop") {
		t.Fatal("private alias missing or leaked")
	}
	keyID := listing.Keys[0].ID
	const endpoint = "/api/agents/alias"
	change := responseMap{"id": keyID, "previous": "desktop", "alias": " server "}
	b.token = ""
	b.post(endpoint, change, 403)
	b.token = sessionToken
	b.post(endpoint, responseMap{"id": keyID, "alias": "test", "write": true}, 400)
	b.post(endpoint, responseMap{"id": keyID, "alias": strings.Repeat("字", 49)}, 422)
	otherUser := &oauthBrowser{T: t, h: b.h, cookies: map[string]*http.Cookie{}}
	otherUser.do("GET", "/api/session", "", "", 200)
	otherUser.token = otherUser.cookies[cookieName].Value
	otherUser.post("/api/register", responseMap{"username": "Other", "password": "a secure local password"}, 200)
	otherUser.token = otherUser.cookies[cookieName].Value
	otherUser.post(endpoint, change, 404)
	b.post(endpoint, change, 200)
	b.post(endpoint, change, 409)
	if first() != "server" {
		t.Fatal("alias not saved")
	}
	b.token = pair["access"]
	status := mcp(200).Body.String()
	if !strings.Contains(status, `"read_notes":true`) || !strings.Contains(status, `"connection":"`+keyID[:10]+`"`) ||
		strings.Contains(status, `"server"`) || strings.Contains(status, keyID) {
		t.Fatal("unexpected grant or connection disclosure")
	}
	b.token = sessionToken
	b.post(endpoint, responseMap{"id": keyID, "previous": "server", "alias": ""}, 200)
	if first() != "" {
		t.Fatal("alias not cleared")
	}
	refresh := url.Values{"grant_type": {"refresh_token"}, "client_id": {b.client}, "refresh_token": {pair["refresh"]}, "scope": {"read write"}}
	other := b.post("/oauth/register", responseMap{"redirect_uris": []string{oauthCallback}}, 201)
	refresh.Set("client_id", other["client_id"].(string))
	if b.redeem(refresh, 400)["error"] != "invalid_grant" {
		t.Fatal("different public client redeemed refresh token")
	}
	refresh.Set("client_id", b.client)
	if b.redeem(refresh, 400)["error"] != "invalid_scope" {
		t.Fatal("scope increase")
	}
	refresh.Set("scope", "read offline_access")
	b.token = b.redeem(refresh, 200)["access"]
	mcp(200)
	b.redeem(refresh, 400)
	mcp(401)
}

func TestOAuthConsentRejection(t *testing.T) {
	b := oauthSetup(t)
	b.signIn()
	for _, field := range []string{"client_id", "redirect_uri", "resource"} {
		for _, bad := range []string{"", "https://other.example/mcp"} {
			q := b.params()
			q.Set(field, bad)
			w := b.do("GET", "/oauth/authorize?"+q.Encode(), "", "", 400)
			if w.Header().Get("Location") != "" {
				t.Fatal("redirected unknown client or audience")
			}
		}
	}
	q := b.params()
	for _, scope := range []string{"write", "media", "draft", "read draft"} {
		v := b.params()
		v.Set("scope", scope)
		w := b.do("GET", "/oauth/authorize?"+v.Encode(), "", "", 303)
		if !strings.Contains(w.Header().Get("Location"), "error=invalid_scope") {
			t.Fatal("unusable scope accepted", scope)
		}
	}
	q.Add("client_id", b.client)
	b.do("GET", "/oauth/authorize?"+q.Encode(), "", "", 400)
	for field, value := range map[string]string{"code_challenge_method": "plain", "scope": "read manage_keys", "code_challenge": "invalid", "response_type": "token"} {
		q := b.params()
		q.Set(field, value)
		w := b.do("GET", "/oauth/authorize?"+q.Encode(), "", "", 303)
		if !strings.Contains(w.Header().Get("Location"), "error=") {
			t.Fatal("did not reject", field)
		}
	}
	id := b.start()
	b.do("GET", "/api/agents/consent?id="+id, "", "", 200)
	reply := b.post("/api/agents/consent", responseMap{"id": id, "approve": false}, 200)
	if !strings.Contains(reply["redirect"].(string), "error=access_denied") {
		t.Fatal("denial lost")
	}
	id = b.start()
	a := b.h.site.pending.entries[id]
	a.expires = time.Now().Add(-time.Second)
	b.h.site.pending.entries[id] = a
	b.do("GET", "/agents?oauth="+id, "", "", 400)
	if !strings.Contains(b.do("GET", "/api/agents", "", "", 200).Body.String(), `"keys":[]`) {
		t.Fatal("rejection created a key")
	}
}

func TestOAuthCodeOnlyAndDisconnect(t *testing.T) {
	b := oauthSetup(t)
	client := b.post("/oauth/register", responseMap{"redirect_uris": []string{oauthCallback}, "grant_types": []string{"authorization_code"}}, 201)
	b.client = client["client_id"].(string)
	b.signIn()
	id := b.start()
	b.do("GET", "/api/agents/consent?id="+id, "", "", 200)
	result := b.post("/api/agents/consent", responseMap{"approve": true, "id": id, "read": true}, 200)
	target, _ := url.Parse(result["redirect"].(string))
	v := url.Values{"grant_type": {"authorization_code"}, "client_id": {b.client}, "code": {target.Query().Get("code")}, "code_verifier": {b.verifier}, "redirect_uri": {oauthCallback}}
	w := b.do("POST", "/oauth/token", "application/x-www-form-urlencoded", v.Encode(), 200)
	var pair map[string]any
	if json.Unmarshal(w.Body.Bytes(), &pair) != nil || pair["refresh_token"] != nil || pair["access_token"] == nil {
		t.Fatal("refresh issued to code-only client")
	}
	var listing struct {
		Keys []struct {
			OAuth bool
			ID    string
		}
	}
	page := b.do("GET", "/api/agents", "", "", 200)
	if json.Unmarshal(page.Body.Bytes(), &listing) != nil || len(listing.Keys) != 1 || !listing.Keys[0].OAuth || strings.Contains(page.Body.String(), pair["access_token"].(string)) {
		t.Fatal("incorrect OAuth listing")
	}
	req := responseMap{"id": listing.Keys[0].ID}
	credential := b.token
	b.token = ""
	b.post("/api/agents/revoke", req, 403)
	b.token = credential
	b.post("/api/agents/revoke", req, 200)
	b.token = pair["access_token"].(string)
	b.do("POST", "/mcp", "application/json", "{}", 401)
}

func TestOAuthFormLoginAndReview(t *testing.T) {
	b := oauthSetup(t)
	_, _, err := b.h.site.accounts.Register(t.Context(), "Reader", "a temporary password")
	if err != nil {
		t.Fatal(err)
	}
	id := b.start()
	path := "/agents?oauth=" + id
	b.do("GET", path, "", "", 303)
	b.do("GET", "/login", "", "", 200)
	typeForm := "application/x-www-form-urlencoded"
	token := b.cookies[cookieName].Value
	login := url.Values{"csrf": {csrf(token)}, "username": {"Reader"}, "password": {"a temporary password"}}
	w := b.do("POST", "/login", typeForm, login.Encode(), 303)
	if w.Header().Get("Location") != path {
		t.Fatal("login lost pending request")
	}
	page := b.do("GET", path, "", "", 200).Body.String()
	if !strings.Contains(page, `name="read"`) || strings.Contains(page, `name="profile"`) || strings.Contains(page, " checked") {
		t.Fatal("consent displayed the wrong grants")
	}
	fields := url.Values{"id": {id}, "read": {"on"}, "decision": {"approve"}, "csrf": {csrf(token)}}
	b.do("POST", "/agents/consent", typeForm, fields.Encode(), 403)
	fields.Set("csrf", csrf(b.cookies[cookieName].Value))
	response := b.do("POST", "/agents/consent", typeForm, fields.Encode(), 303)
	if !strings.HasPrefix(response.Header().Get("Location"), oauthCallback+"&code=") {
		t.Fatal("incorrect return")
	}
}
