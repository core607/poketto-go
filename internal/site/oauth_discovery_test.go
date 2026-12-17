package site

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/core607/poketto-go/internal/testdb"
)

func discoveryRequest(t *testing.T, mux *http.ServeMux, method, path, body string, want int) []byte {
	t.Helper()
	req := httptest.NewRequest(method, "https://wrong.example"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json; charset=UTF-8")
	req.Header.Set("X-Forwarded-For", "198.51.100.42")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != want || strings.Contains(w.Body.String(), "wrong.example") {
		t.Fatalf("%s %s: got %d %s, want %d", method, path, w.Code, w.Body.String(), want)
	}
	return w.Body.Bytes()
}

func TestOAuthDiscovery(t *testing.T) {
	disabled, mux := http.NewServeMux(), http.NewServeMux()
	new(site).registerDiscovery(disabled)
	(&site{publicHost: "books.example:8443"}).registerDiscovery(mux)
	const origin = "https://books.example:8443"
	const auth = "/.well-known/oauth-authorization-server"
	paths := []string{auth, "/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"}
	for _, path := range paths {
		discoveryRequest(t, disabled, "GET", path, "", 404)
		discoveryRequest(t, mux, "POST", path, "", 405)
		var meta map[string]any
		body := discoveryRequest(t, mux, "GET", path, "", 200)
		if json.Unmarshal(body, &meta) != nil || !slices.Equal(meta["scopes_supported"].([]any), []any{"read", "media", "write", "profile", "steam", "draft"}) {
			t.Fatalf("unexpected scopes %s", body)
		}
		if path == auth {
			if meta["issuer"] != origin || meta["registration_endpoint"] != origin+"/oauth/register" ||
				meta["authorization_endpoint"] != origin+"/oauth/authorize" || meta["token_endpoint"] != origin+"/oauth/token" ||
				meta["authorization_response_iss_parameter_supported"] != true ||
				!slices.Equal(meta["code_challenge_methods_supported"].([]any), []any{"S256"}) ||
				!slices.Equal(meta["token_endpoint_auth_methods_supported"].([]any), []any{"none"}) {
				t.Fatalf("unexpected issuer metadata %s", body)
			}
		} else if meta["resource"] != origin+"/mcp" || !slices.Equal(meta["authorization_servers"].([]any), []any{origin}) {
			t.Fatalf("unexpected resource metadata %s", body)
		}
	}
	discoveryRequest(t, disabled, "POST", "/oauth/register", "{}", 404)
	discoveryRequest(t, mux, "GET", "/oauth/register", "", 405)
}

func TestOAuthCallbackValidation(t *testing.T) {
	for _, raw := range []string{
		"file:///dev/null", "//books.example/a", "http://books.example", "http://localhost.example", "http://localhost.",
		"http://127.1", "http://[localhost]", "http://[::ffff:127.0.0.1]", "http://[::1%25zone]", "http://[::1]:0", "http://127.0.0.1:65536",
		"http://localhost:", "http://localhost:080", "https://user@evil.example", "https://example.com\\@evil.example/a", "https://*.example",
		"https://example.com/a#", "https://example.com/#abc", "https://example.com/%2e%2e/a", "https://example.com/a%0d%0a",
		"https://example.com/a?a=a&a=b", "https://example.com/a?x=%", "https://example.com/?a=1;state=2",
		"https://example.com/a?%63ode=x", "https://example.com/?state", "https://example.com?error=", "https://example.com?ISS=0",
	} {
		if callbackKey(raw) != "" {
			t.Errorf("accepted %q", raw)
		}
	}
}

func TestOAuthRegistrationRejections(t *testing.T) {
	const redirect = `"redirect_uris":["https://client.example/cb"]`
	for _, body := range []string{
		`{}`, `{"redirect_uris":["http://localhost:1","http://localhost:2"]}`, `{"redirect_uris":["http://client.example"]}`,
		`{` + redirect + `,` + redirect + `}`, `{` + redirect + `}{}`, `{` + redirect + `,"grant_types":["implicit"]}`,
		`{` + redirect + `,"response_types":["token"]}`, `{` + redirect + `,"token_endpoint_auth_method":"client_secret_basic"}`,
		`{` + redirect + `,"client_name":"名称\n"}`, `{` + redirect + `,"client_name":"` + strings.Repeat("名", 49) + `"}`,
		`{` + redirect + `,"other":"` + strings.Repeat("x", 16384) + `"}`,
	} {
		mux := http.NewServeMux()
		(&site{publicHost: "books.example"}).registerDiscovery(mux)
		discoveryRequest(t, mux, "POST", "/oauth/register", body, 400)
	}
	mux := http.NewServeMux()
	(&site{publicHost: "books.example"}).registerDiscovery(mux)
	for range 12 {
		discoveryRequest(t, mux, "POST", "/oauth/register", "{}", 400)
	}
	discoveryRequest(t, mux, "POST", "/oauth/register", "{}", 429)
}

func TestOAuthPublicRegistration(t *testing.T) {
	ctx, pool := testdb.Open(t)
	if _, err := pool.Exec(ctx, clientSchema); err != nil {
		t.Fatal(err)
	}
	s := &site{publicHost: "books.example", pool: pool}
	mux := http.NewServeMux()
	s.registerDiscovery(mux)
	const body = `{"redirect_uris":["https://client.example/cb?q=1","http://localhost:9021/%63b?x=1","http://[::1]/cb","http://127.0.0.1/cb","https://localhost:443/cb"],
 "client_name":"笔记助手","token_endpoint_auth_method":"none","grant_types":["authorization_code","refresh_token"],
 "response_types":["code"],"logo_uri":"http://wrong.example/logo","other":{"nested":true}}`
	result := discoveryRequest(t, mux, "POST", "/oauth/register", body, 201)
	var client map[string]any
	if json.Unmarshal(result, &client) != nil || client["token_endpoint_auth_method"] != "none" || client["client_secret"] != nil || client["logo_uri"] != nil {
		t.Fatalf("unexpected registration %s", result)
	}
	id, _ := client["client_id"].(string)
	if id == "" {
		t.Fatal("missing client id")
	}
	for _, raw := range []string{"https://client.example/cb?q=1", "http://localhost:54000/%63b?x=1", "http://[::1]:50001/cb", "http://127.0.0.1:65535/cb"} {
		if name, err := s.oauthClient(ctx, id, raw); err != nil || name != "笔记助手" {
			t.Fatalf("lookup %s: %s %v", raw, name, err)
		}
	}
	for _, raw := range []string{"https://localhost:444/cb", "https://client.example:443/cb?q=1", "https://client.example/cb", "http://localhost:2/cb?x=1", "http://localhost/%63b?x=2", "http://localhost:99999/%63b?x=1", "https://localhost:9021/%63b?x=1"} {
		if _, err := s.oauthClient(ctx, id, raw); err == nil {
			t.Errorf("matched %s", raw)
		}
	}
	var lifetimeOK bool
	if err := pool.QueryRow(ctx, `SELECT expires_at-now() BETWEEN interval '23 hours 59 minutes' AND interval '24 hours'
 FROM poketto_oauth_clients WHERE id=$1`, id).Scan(&lifetimeOK); err != nil || !lifetimeOK {
		t.Fatalf("expected a 24-hour registration: %v", err)
	}
	if _, err := s.oauthClient(ctx, "unknown", "https://client.example/cb?q=1"); err == nil {
		t.Fatal("unknown client matched")
	}
	other := &site{pool: pool, publicHost: "another.example"}
	if _, err := other.oauthClient(ctx, id, "https://client.example/cb?q=1"); err == nil {
		t.Fatal("client crossed issuers")
	}
	if _, err := pool.Exec(ctx, `INSERT INTO poketto_oauth_clients(id,issuer,name,redirects)
 SELECT n::text,issuer,name,redirects FROM poketto_oauth_clients,generate_series(1,4095) n`); err != nil {
		t.Fatal(err)
	}
	discoveryRequest(t, mux, "POST", "/oauth/register", body, 503)
	if _, err := pool.Exec(ctx, `UPDATE poketto_oauth_clients SET expires_at=now() WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.oauthClient(ctx, id, "https://client.example/cb?q=1"); err == nil {
		t.Fatal("expired client matched")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `LOCK TABLE poketto_oauth_clients IN ROW EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	discoveryRequest(t, mux, "POST", "/oauth/register", body, 503)
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	discoveryRequest(t, mux, "POST", "/oauth/register", `{"redirect_uris":["https://client.example"]}`, 201)
}
