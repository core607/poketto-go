package site_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/core607/poketto-go/internal/site"
	"github.com/core607/poketto-go/internal/testdb"
)

func TestSteamPrivateDemoAndExplicitPublish(t *testing.T) {
	ctx, pool := testdb.Open(t)
	t.Setenv("POKETTO_STEAM_API_KEY", "")
	handler, err := site.New(ctx, pool, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	owner := newBrowser(t, server.URL)
	other := newBrowser(t, server.URL)
	public := newBrowser(t, server.URL)
	owner.authenticate(t, "/register", "ShowcaseAlice")
	other.authenticate(t, "/register", "ShowcaseBob")

	requireRedirect(t, public.get(t, "/steam", http.StatusSeeOther), "/login")
	public.form(t, "/steam/demo", nil, http.StatusUnauthorized)
	public.form(t, "/steam/publish", url.Values{"confirm": {"yes"}}, http.StatusUnauthorized)
	notConnected := owner.get(t, "/steam", http.StatusOK)
	includes(t, notConnected.body, "展柜", "启用本机演示", "真实连接暂不可用")
	excludes(t, notConnected.body, "日落铁路")
	owner.form(t, "/steam/demo", nil, http.StatusForbidden)
	owner.form(t, "/steam/link", formFields(t, notConnected.body, "csrf"), http.StatusServiceUnavailable)
	requireRedirect(t, owner.form(t, "/steam/demo", formFields(t, notConnected.body, "csrf"), http.StatusSeeOther), "/steam?notice=demo")

	dashboard := owner.get(t, "/steam", http.StatusOK)
	includes(t, dashboard.body, "本机演示", "日落铁路", "苔藓邮局", "磁带宇宙", "0 分钟", "未知")
	excludes(t, other.get(t, "/steam", http.StatusOK).body, "日落铁路", "资料快照")
	excludes(t, public.get(t, "/discover", http.StatusOK).body, "日落铁路", "Steam 游戏展柜")
	achievement := formFields(t, dashboard.body, "csrf", "connection")
	achievement.Set("app_id", "4000000001")
	includes(t, owner.form(t, "/steam/achievements", achievement, http.StatusOK).body, "日落铁路的成就", "初次出发", "已解锁")

	initial := owner.get(t, "/steam/preview", http.StatusOK)
	includes(t, initial.body, "展柜", "日落铁路")
	excludes(t, initial.body, "0 分钟")
	oldConfirm := formFields(t, initial.body, "csrf", "preview_version")

	draft := formFields(t, dashboard.body, "csrf", "connection")
	draft["app_id"] = []string{"4000000005", "4000000006"}
	draft.Set("playtime", "on")
	draft.Set("description", strings.Repeat("海", 1000))
	foreign := formFields(t, other.get(t, "/steam", http.StatusOK).body, "csrf")
	foreign.Set("connection", draft.Get("connection"))
	foreign["app_id"] = draft["app_id"]
	other.form(t, "/steam/showcase", foreign, http.StatusConflict)
	requireRedirect(t, owner.form(t, "/steam/showcase", draft, http.StatusSeeOther), "/steam?notice=draft")

	oldConfirm.Set("confirm", "yes")
	owner.form(t, "/steam/publish", oldConfirm, http.StatusConflict)
	preview := owner.get(t, "/steam/preview", http.StatusOK)
	includes(t, preview.body, "苔藓邮局", "磁带宇宙", "0 分钟", "虚构", draft.Get("description"))
	excludes(t, preview.body, "日落铁路", "初次出发", "42.0 小时")
	confirm := formFields(t, preview.body, "csrf", "preview_version")
	owner.form(t, "/steam/publish", confirm, http.StatusUnprocessableEntity)
	excludes(t, public.get(t, "/discover", http.StatusOK).body, "Steam 游戏展柜")
	confirm.Set("confirm", "yes")
	published := owner.form(t, "/steam/publish", confirm, http.StatusSeeOther)
	permalink := published.header.Get("Location")
	if !strings.HasPrefix(permalink, "/p/") || len(permalink) <= len("/p/") {
		t.Fatal("publishing did not return a local public permalink")
	}

	page := public.get(t, permalink, http.StatusOK)
	includes(t, page.body, "Steam 游戏展柜", "苔藓邮局", "磁带宇宙", "0 分钟", "虚构")
	excludes(t, page.body, "日落铁路", "初次出发", draft.Get("connection"), "SteamID")
	revoke := formFields(t, dashboard.body, "csrf", "connection")
	requireRedirect(t, owner.form(t, "/steam/revoke", revoke, http.StatusSeeOther), "/steam?notice=revoked")
	excludes(t, owner.get(t, "/steam", http.StatusOK).body, "日落铁路", "资料快照")
	includes(t, public.get(t, permalink, http.StatusOK).body, "苔藓邮局")
}
