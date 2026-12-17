package site

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestOAuthPendingProof(t *testing.T) {
	var p pendingAuthorizations
	w := httptest.NewRecorder()
	if !p.start(w, authorization{id: "request"}) {
		t.Fatal("start failed")
	}
	r := httptest.NewRequest("GET", "https://example.test/agents", nil)
	r.AddCookie(w.Result().Cookies()[0])
	if p.returnID(r) != "request" {
		t.Fatal("pending login lost")
	}
	r.AddCookie(&http.Cookie{Name: cookieName, Value: "one"})
	if _, ok := p.lookup(r, "request", false); !ok {
		t.Fatal("cannot show review page")
	}
	other := httptest.NewRequest("POST", "https://example.test/api/agents/consent", nil)
	other.AddCookie(w.Result().Cookies()[0])
	other.AddCookie(&http.Cookie{Name: cookieName, Value: "two"})
	if _, ok := p.lookup(other, "request", true); ok {
		t.Fatal("review moved to another session")
	}
	r.Method = "POST"
	if _, ok := p.lookup(r, "request", true); !ok {
		t.Fatal("review not consumed")
	}
	if _, ok := p.lookup(r, "request", true); ok {
		t.Fatal("review consumed twice")
	}
}
func TestOAuthParameters(t *testing.T) {
	s := &site{publicHost: "books.example"}
	for _, q := range []string{"client_id=abc", "client_id=abc&resource=https://books.example/mcp"} {
		v, e := url.ParseQuery(q)
		if e != nil || !s.oauthParams(v) {
			t.Fatal("rejected fixed audience")
		}
	}
	for _, q := range []string{"", "client_id=a&resource=", "client_id=a&resource=https://books.example/mcp/", "client_id=a&client_id=a", "client_id=a&state=%0a", "client_id=a&state=%ff"} {
		v, e := url.ParseQuery(q)
		if e != nil || s.oauthParams(v) {
			t.Fatal("accepted malformed or ambiguous request")
		}
	}
}
