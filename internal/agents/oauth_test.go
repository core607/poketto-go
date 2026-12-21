package agents

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func consent(w *workspaceTest, p Permissions) (CodeGrant, string, string) {
	w.Helper()
	verifier := randomID(32)
	g := CodeGrant{"client", "http://localhost:49151/return", "https://example.test/mcp", base64.RawURLEncoding.EncodeToString(digest(verifier))}
	code, err := w.Authorize(w.ctx, w.owner, "Desktop client", "desktop", p, g)
	w.check(err)
	return g, code, verifier
}

func TestOAuthBindingAndWorkspace(t *testing.T) {
	w := workspaceSetup(t)
	ctx := w.ctx
	p := Permissions{Read: true, Workspace: true, Write: true, Media: true, SteamID: "bound", Draft: true, Profile: true}
	if p.Scope() != "read media write profile steam draft" {
		t.Fatal("unexpected scopes")
	}
	g, code, verifier := consent(w, p)
	badProofs := func() {
		t.Helper()
		for _, bad := range []CodeGrant{
			{"other", g.RedirectURI, g.Resource, g.Challenge},
			{g.ClientID, g.RedirectURI + "/", g.Resource, g.Challenge},
			{g.ClientID, g.RedirectURI, g.Resource + "/", g.Challenge},
		} {
			if _, err := w.Exchange(ctx, bad, code, verifier, true); !errors.Is(err, ErrDenied) {
				t.Fatal("code binding", err)
			}
		}
		if _, err := w.Exchange(ctx, g, code, strings.Repeat("a", 43), true); !errors.Is(err, ErrDenied) {
			t.Fatal("PKCE", err)
		}
	}
	badProofs()
	tok, err := w.Exchange(ctx, g, code, verifier, true)
	w.check(err)
	badProofs()
	if tok.ExpiresIn != 600 || tok.Permissions != p {
		t.Fatal("wrong grant")
	}
	for _, v := range []string{code, tok.AccessToken, tok.RefreshToken} {
		if _, err := w.Resolve(ctx, v); !errors.Is(err, ErrDenied) {
			t.Fatal("OAuth credential accepted as static", err)
		}
		var ok bool
		w.check(w.db.QueryRow(ctx, `SELECT expires_at<=now()+CASE kind
 WHEN 'code' THEN interval '5 minutes' WHEN 'access' THEN interval '10 minutes' ELSE interval '720 hours' END
 FROM poketto_oauth_tokens WHERE token_hash=$1`, digest(v)).Scan(&ok))
		if !ok {
			t.Fatal("excessive lifetime")
		}
	}
	if _, err := w.ResolveOAuth(ctx, tok.AccessToken, g.Resource+"/"); !errors.Is(err, ErrDenied) {
		t.Fatal("wrong audience", err)
	}
	k, err := w.ResolveOAuth(ctx, tok.AccessToken, g.Resource)
	w.check(err)
	if !k.OAuth || k.Permissions != p || k.Owner != w.owner {
		t.Fatal("wrong key")
	}
	w.check(w.Current(ctx, k))
	c := w.claim(k, true)
	w.check(w.FinishCopy(ctx, &c, false))
	op := randomID(16)
	_, err = w.ClaimOperation(ctx, k, op, [32]byte{})
	w.check(err)
	w.check(w.SetAlias(ctx, w.owner, k.ID, "desktop", "server"))
	w.check(w.Current(ctx, k))
	w.Store, err = New(ctx, w.db)
	w.check(err)
	next, err := w.Refresh(ctx, g.ClientID, g.Resource, tok.RefreshToken, "steam draft profile write media read")
	w.check(err)
	if _, err = w.Refresh(ctx, "other", g.Resource, tok.RefreshToken, ""); !errors.Is(err, ErrDenied) {
		t.Fatal("wrong client", err)
	}
	if _, err = w.Refresh(ctx, g.ClientID, g.Resource+"/", tok.RefreshToken, ""); !errors.Is(err, ErrDenied) {
		t.Fatal("wrong audience", err)
	}
	fresh, err := w.ResolveOAuth(ctx, next.AccessToken, g.Resource)
	w.check(err)
	if fresh.ID != k.ID || fresh.Alias != "server" || fresh.Revision != k.Revision || fresh.Permissions != p || tok.RefreshToken == next.RefreshToken {
		t.Fatal("rotation changed connection or reused refresh")
	}
	if _, err = w.ClaimOperation(ctx, fresh, op, [32]byte{}); !errors.Is(err, ErrUnconfirmed) {
		t.Fatal("rotation forgot the operation", err)
	}
	if after := w.claim(fresh, false); after.Volume != c.Volume {
		t.Fatal("workspace changed")
	}
	w.check(w.Revoke(ctx, w.owner, k.ID))
	if !errors.Is(w.Current(ctx, fresh), ErrDenied) {
		t.Fatal("revoked grant still live")
	}
	if _, err = w.Refresh(ctx, g.ClientID, g.Resource, next.RefreshToken, ""); !errors.Is(err, ErrDenied) {
		t.Fatal("revoked refresh", err)
	}
}

func TestOAuthExpiredProofs(t *testing.T) {
	w := workspaceSetup(t)
	ctx := w.ctx
	expire := func(secret string) {
		_, err := w.db.Exec(ctx, "UPDATE poketto_oauth_tokens SET expires_at=now() WHERE token_hash=$1", digest(secret))
		w.check(err)
	}
	g, code, verifier := consent(w, Permissions{Read: true})
	var bounded bool
	w.check(w.db.QueryRow(ctx, "SELECT expires_at<=now()+interval '2160 hours' FROM poketto_agent_keys WHERE oauth").Scan(&bounded))
	if !bounded {
		t.Fatal("excessive connection lifetime")
	}
	expire(code)
	if _, err := w.Exchange(ctx, g, code, verifier, true); !errors.Is(err, ErrDenied) {
		t.Fatal("expired code", err)
	}
	for _, kind := range []string{"code", "refresh"} {
		g, code, verifier := consent(w, Permissions{Read: true})
		first, err := w.Exchange(ctx, g, code, verifier, true)
		w.check(err)
		expire(code)
		next, err := w.Refresh(ctx, g.ClientID, g.Resource, first.RefreshToken, "")
		w.check(err)
		if kind == "code" {
			_, err = w.Exchange(ctx, g, code, verifier, true)
		} else {
			expire(first.RefreshToken)
			next, err = w.Refresh(ctx, g.ClientID, g.Resource, next.RefreshToken, "")
			w.check(err)
			_, err = w.Refresh(ctx, g.ClientID, g.Resource, first.RefreshToken, "")
		}
		if !errors.Is(err, ErrDenied) {
			t.Fatal("expired replay", kind, err)
		}
		if _, err = w.ResolveOAuth(ctx, next.AccessToken, g.Resource); !errors.Is(err, ErrDenied) {
			t.Fatal("survived expired replay", kind, err)
		}
	}
}

func TestOAuthNarrowingAndLifetime(t *testing.T) {
	w := workspaceSetup(t)
	ctx := w.ctx
	p := Permissions{Read: true, Media: true, SteamID: "original"}
	g, code, verifier := consent(w, p)
	tok, err := w.Exchange(ctx, g, code, verifier, true)
	w.check(err)
	k, err := w.ResolveOAuth(ctx, tok.AccessToken, g.Resource)
	w.check(err)
	for _, more := range []Permissions{
		{Read: true, SteamID: "replacement"}, {Read: true, Profile: true},
		{Read: true, Write: true}, {SteamID: "original", Draft: true},
	} {
		if err := w.Update(ctx, w.owner, k.ID, k.Revision, more); !errors.Is(err, ErrInvalid) {
			t.Fatal("expanded grant", err)
		}
	}
	narrow := Permissions{Read: true, Workspace: true}
	w.check(w.Update(ctx, w.owner, k.ID, k.Revision, narrow))
	if !errors.Is(w.Current(ctx, k), ErrDenied) {
		t.Fatal("old revision admitted")
	}
	if _, err = w.ResolveOAuth(ctx, tok.AccessToken, g.Resource); !errors.Is(err, ErrDenied) {
		t.Fatal("old access admitted", err)
	}
	if err = w.Update(ctx, w.owner, k.ID, k.Revision+1, p); !errors.Is(err, ErrInvalid) {
		t.Fatal("reinstated removed permissions", err)
	}
	if _, err = w.Refresh(ctx, g.ClientID, g.Resource, tok.RefreshToken, p.Scope()); !errors.Is(err, ErrInvalid) {
		t.Fatal("scope escalation", err)
	}
	_, err = w.db.Exec(ctx, "UPDATE poketto_agent_keys SET expires_at=now()+interval '1 minute' WHERE id=$1", k.ID)
	w.check(err)
	next, err := w.Refresh(ctx, g.ClientID, g.Resource, tok.RefreshToken, "")
	w.check(err)
	if next.Permissions != narrow || next.ExpiresIn > 60 {
		t.Fatal("scope or lifetime expansion")
	}
	fresh, err := w.ResolveOAuth(ctx, next.AccessToken, g.Resource)
	w.check(err)
	_, err = w.db.Exec(ctx, "UPDATE poketto_oauth_tokens SET expires_at=now() WHERE key_id=$1", k.ID)
	w.check(err)
	if !errors.Is(w.Current(ctx, fresh), ErrDenied) {
		t.Fatal("expired access admitted")
	}
	if _, err = w.Refresh(ctx, g.ClientID, g.Resource, next.RefreshToken, ""); !errors.Is(err, ErrDenied) {
		t.Fatal("expired refresh", err)
	}
}

func TestOAuthConcurrentReplay(t *testing.T) {
	for _, kind := range []string{"code", "refresh"} {
		t.Run(kind, func(t *testing.T) {
			w := workspaceSetup(t)
			ctx := w.ctx
			other := w.issue("")
			g, code, verifier := consent(w, Permissions{Read: true})
			redeem := func() (Tokens, error) { return w.Exchange(ctx, g, code, verifier, true) }
			if kind == "refresh" {
				first, err := redeem()
				w.check(err)
				redeem = func() (Tokens, error) { return w.Refresh(ctx, g.ClientID, g.Resource, first.RefreshToken, "") }
			}
			type result struct {
				t   Tokens
				err error
			}
			start, results := make(chan struct{}), make(chan result, 2)
			for range 2 {
				go func() {
					<-start
					tok, err := redeem()
					results <- result{tok, err}
				}()
			}
			close(start)
			one, two := <-results, <-results
			if one.err != nil {
				one, two = two, one
			}
			w.check(one.err)
			if !errors.Is(two.err, ErrDenied) {
				t.Fatal("concurrent redemption", two.err)
			}
			if _, err := w.ResolveOAuth(ctx, one.t.AccessToken, g.Resource); !errors.Is(err, ErrDenied) {
				t.Fatal("access survived replay", err)
			}
			if _, err := w.Refresh(ctx, g.ClientID, g.Resource, one.t.RefreshToken, ""); !errors.Is(err, ErrDenied) {
				t.Fatal("refresh survived replay", err)
			}
			w.check(w.Current(ctx, other))
		})
	}
}
