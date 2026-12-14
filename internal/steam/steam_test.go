package steam

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/core607/poketto-go/internal/account"
	"github.com/core607/poketto-go/internal/testdb"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	testOrigin  = "http://127.0.0.1:7777"
	testSteamID = "76561198000000001"
	testAPIKey  = "synthetic-test-value"
)

type mockTransport func(*http.Request) (*http.Response, error)

func (m mockTransport) RoundTrip(r *http.Request) (*http.Response, error) { return m(r) }

func reply(status int, data string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(data))}
}

func testSteamStore(t *testing.T) (context.Context, *pgxpool.Pool, *Store, string, string) {
	t.Helper()
	ctx, pool := testdb.Open(t)
	accounts, err := account.New(ctx, pool, nil)
	mustSucceed(t, err)
	a, _, err := accounts.Register(ctx, "Alice", "synthetic-long-test-password")
	mustSucceed(t, err)
	b, _, err := accounts.Register(ctx, "Bob", "synthetic-long-test-password")
	mustSucceed(t, err)
	t.Setenv("POKETTO_STEAM_API_KEY", testAPIKey)
	store, err := New(ctx, pool)
	mustSucceed(t, err)
	store.provider.client.Transport = mockTransport(func(*http.Request) (*http.Response, error) {
		t.Error("unexpected provider request")
		return nil, errors.New("unexpected provider request")
	})
	return ctx, pool, store, a.ID, b.ID
}

func mustSucceed(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func assertionFor(t *testing.T, target, nonceSuffix string) url.Values {
	t.Helper()
	providerURL, err := url.Parse(target)
	mustSucceed(t, err)
	if providerURL.Scheme+"://"+providerURL.Host+providerURL.Path != openidEndpoint {
		t.Fatal("OpenID did not start at the fixed Steam provider")
	}
	form := providerURL.Query()
	if form.Get("openid.mode") != "checkid_setup" || form.Get("openid.realm") != testOrigin+"/" {
		t.Fatal("OpenID did not select the expected realm and mode")
	}
	ret, err := url.Parse(form.Get("openid.return_to"))
	mustSucceed(t, err)
	return url.Values{
		"state":                 {ret.Query().Get("state")},
		"openid.ns":             {openidNS},
		"openid.mode":           {"id_res"},
		"openid.op_endpoint":    {openidEndpoint},
		"openid.return_to":      {ret.String()},
		"openid.claimed_id":     {claimedPrefix + testSteamID},
		"openid.identity":       {claimedPrefix + testSteamID},
		"openid.response_nonce": {time.Now().UTC().Format("2006-01-02T15:04:05Z") + nonceSuffix},
		"openid.assoc_handle":   {"synthetic-handle"},
		"openid.signed":         {strings.Join(mustSign[:], ",")},
		"openid.sig":            {"AAAAAAAAAAAAAAAAAAAAAAAAAAA="},
	}
}

func TestVerifiedSteamLinkAndPrivacyCoverage(t *testing.T) {
	ctx, _, store, alice, bob := testSteamStore(t)
	var verifies, apiReads int
	var valid bool
	var firstRefresh = true
	store.provider.client.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		switch {
		case r.URL.String() == openidEndpoint && r.Method == http.MethodPost:
			verifies++
			if r.Header.Get("x-webapi-key") != "" || r.ParseForm() != nil ||
				r.Form.Get("openid.mode") != "check_authentication" || r.Form.Get("state") != "" {
				t.Error("incorrect direct OpenID verification request")
			}
			if !valid {
				return reply(200, "ns:"+openidNS+"\nis_valid:false\n"), nil
			}
			return reply(200, "ns:"+openidNS+"\nis_valid:true\n"), nil
		case r.URL.Scheme == "https" && r.URL.Host == "api.steampowered.com" && r.Method == http.MethodGet:
			apiReads++
			if r.URL.Query().Get("key") != "" ||
				r.Header.Get("x-webapi-key") != testAPIKey || r.URL.Query().Get("steamid") != testSteamID {
				t.Error("wrong credential placement or SteamID")
			}
			switch r.URL.Path {
			case ownedPath:
				if firstRefresh {
					return reply(200, `{"response":{"game_count":2,"games":[{"appid":11,"name":"None","playtime_forever":0},{"appid":12,"name":"Missing"}]}}`), nil
				}
				return reply(200, `{"response":{}}`), nil
			case recentPath:
				if firstRefresh {
					return reply(200, `{"response":{"total_count":1,"games":[{"appid":11,"name":"None","playtime_2weeks":15}]}}`), nil
				}
				return reply(200, `{"response":{"total_count":0}}`), nil
			case achievePath:
				if r.URL.Query().Get("appid") != "11" {
					t.Error("wrong achievement AppID")
				}
				return reply(200, `{"playerstats":{"success":true,"achievements":[{"name":"First","achieved":1},{"apiname":"Second","achieved":0}]}}`), nil
			}
		}
		t.Error("unexpected network destination")
		return nil, errors.New("unexpected network destination")
	})

	if _, err := store.StartLink(ctx, alice, "http://example.invalid"); !errors.Is(err, ErrInvalid) {
		t.Fatal("accepted a non-loopback HTTP origin")
	}
	target, err := store.StartLink(ctx, alice, testOrigin)
	mustSucceed(t, err)
	assertion := assertionFor(t, target, "-first")
	if err := store.FinishLink(ctx, bob, testOrigin, assertion); !errors.Is(err, ErrVerification) {
		t.Fatal("accepted another owner's pending state")
	}
	bad := assertionFor(t, target, "-bad")
	bad.Set("openid.signed", "op_endpoint,return_to,response_nonce,assoc_handle,identity")
	if err := store.FinishLink(ctx, alice, testOrigin, bad); !errors.Is(err, ErrVerification) {
		t.Fatal("accepted an assertion with an unsigned claimed ID")
	}
	bad = assertionFor(t, target, "-bad")
	bad.Add("openid.claimed_id", claimedPrefix+"76561198000000002")
	if err := store.FinishLink(ctx, alice, testOrigin, bad); !errors.Is(err, ErrVerification) {
		t.Fatal("accepted duplicate identity parameters")
	}
	bad = assertionFor(t, target, "-bad")
	bad.Set("openid.return_to", "https://wrong.example/steam/callback")
	if err := store.FinishLink(ctx, alice, testOrigin, bad); !errors.Is(err, ErrVerification) {
		t.Fatal("accepted an invalid return destination")
	}
	if verifies != 0 {
		t.Fatal("untrusted assertions contacted the provider")
	}
	if err := store.FinishLink(ctx, alice, testOrigin, assertion); !errors.Is(err, ErrVerification) {
		t.Fatal("stored a link without positive direct verification")
	}
	valid = true
	mustSucceed(t, store.FinishLink(ctx, alice, testOrigin, assertion))
	if err := store.FinishLink(ctx, alice, testOrigin, assertion); !errors.Is(err, ErrVerification) || verifies != 2 {
		t.Fatal("verified a repeated callback")
	}
	target, err = store.StartLink(ctx, bob, testOrigin)
	mustSucceed(t, err)
	if err := store.FinishLink(ctx, bob, testOrigin, assertionFor(t, target, "-bob")); !errors.Is(err, ErrAlreadyLinked) {
		t.Fatal("linked the same verified SteamID to another owner")
	}
	link, err := store.Connection(ctx, alice)
	mustSucceed(t, err)
	if link.ID == "" || link.SteamID != testSteamID || link.Demo || link.Library != StatusUnknown || !link.UpdatedAt.IsZero() {
		t.Fatal("incorrect initial live link")
	}
	encoded, err := json.Marshal(link)
	mustSucceed(t, err)
	if strings.Contains(string(encoded), testSteamID) || strings.Contains(string(encoded), testAPIKey) {
		t.Fatal("private provider data entered the serialized connection")
	}
	link, err = store.Refresh(ctx, alice)
	mustSucceed(t, err)
	if len(link.Games) != 2 || link.Library != StatusAvailable || link.Recent != StatusAvailable ||
		link.Games[0].PlaytimeMinutes == nil || *link.Games[0].PlaytimeMinutes != 0 ||
		link.Games[0].RecentMinutes == nil || *link.Games[0].RecentMinutes != 15 ||
		link.Games[1].PlaytimeMinutes != nil || link.UpdatedAt.IsZero() {
		t.Fatalf("incorrect privacy or zero-minute semantics: %+v", link.Games)
	}
	if _, err := store.Refresh(ctx, alice); !errors.Is(err, ErrRateLimited) {
		t.Fatal("allowed an immediate second provider refresh")
	}
	if _, err := store.Achievements(ctx, alice, "stale", 11); !errors.Is(err, ErrChanged) {
		t.Fatal("read through an old link")
	}
	if _, err := store.Achievements(ctx, alice, link.ID, 99); !errors.Is(err, ErrInvalid) {
		t.Fatal("fetched a game outside the link's available data")
	}
	achievements, err := store.Achievements(ctx, alice, link.ID, 11)
	mustSucceed(t, err)
	if achievements.Status != StatusAvailable || len(achievements.Items) != 2 ||
		!achievements.Items[0].Unlocked || achievements.Items[1].Unlocked {
		t.Fatal("incorrect achievement coverage")
	}
	if apiReads != 3 {
		t.Fatalf("got %d provider data reads, want 3", apiReads)
	}

	firstRefresh = false
	_, err = store.pool.Exec(ctx, `UPDATE poketto_steam_links SET refresh_after='epoch' WHERE owner_id=$1`, alice)
	mustSucceed(t, err)
	link, err = store.Refresh(ctx, alice)
	mustSucceed(t, err)
	if link.Library != StatusUnavailable || link.Recent != StatusAvailable || len(link.Games) != 0 {
		t.Fatal("concealed library was mistaken for empty, or stale games were retained")
	}
}

func TestSteamDemoDraftAndRevocation(t *testing.T) {
	ctx, pool, store, alice, bob := testSteamStore(t)
	t.Setenv("POKETTO_STEAM_API_KEY", "")
	demo := func(s *Store, owner string) Connection {
		t.Helper()
		conn, err := s.ConnectDemo(ctx, owner)
		mustSucceed(t, err)
		return conn
	}
	first := demo(store, alice)
	draft, err := store.Draft(ctx, alice)
	mustSucceed(t, err)
	if !first.Demo || len(draft.AppIDs) < 3 || draft.ConnectionID != first.ID || draft.ShowPlaytime {
		t.Fatal("wrong initial private demo draft")
	}
	initial, err := store.Preview(ctx, alice)
	mustSucceed(t, err)
	if !initial.Demo || len(initial.Games) != len(draft.AppIDs) || initial.Games[0].PlaytimeMinutes != nil {
		t.Fatal("default preview exposed playtime")
	}
	other := demo(store, bob)
	if _, err := store.SaveDraft(ctx, bob, draft); !errors.Is(err, ErrChanged) {
		t.Fatal("one owner modified a draft with another owner's connection ID")
	}
	draft.AppIDs = []uint32{4000000005, 4000000006}
	draft.ShowPlaytime = true
	_, err = store.SaveDraft(ctx, alice, draft)
	mustSucceed(t, err)
	var calls int
	publish := func(_ pgx.Tx, s Showcase) error {
		calls++
		if !s.Demo || len(s.Games) != 2 || s.Games[0].PlaytimeMinutes == nil ||
			*s.Games[0].PlaytimeMinutes != 0 || s.Games[1].PlaytimeMinutes != nil {
			t.Fatal("confirmation changed the saved selection or minutes")
		}
		return nil
	}
	if err := store.CommitPreview(ctx, alice, initial.Version, publish); !errors.Is(err, ErrChanged) || calls != 0 {
		t.Fatal("confirmed an outdated draft")
	}
	reopened, err := New(ctx, pool)
	mustSucceed(t, err)
	preview, err := reopened.Preview(ctx, alice)
	mustSucceed(t, err)
	if actual := []uint32{preview.Games[0].AppID, preview.Games[1].AppID}; !slices.Equal(draft.AppIDs, actual) {
		t.Fatal("reopening changed the private draft")
	}
	mustSucceed(t, reopened.CommitPreview(ctx, alice, preview.Version, publish))
	if calls != 1 {
		t.Fatal("confirmation did not write once")
	}
	_, err = reopened.Refresh(ctx, alice)
	mustSucceed(t, err)
	if err := reopened.CommitPreview(ctx, alice, preview.Version, publish); !errors.Is(err, ErrChanged) || calls != 1 {
		t.Fatal("refresh did not invalidate the old confirmation")
	}
	mustSucceed(t, reopened.RevokeExpected(ctx, alice, first.ID))
	if _, err := reopened.Connection(ctx, alice); !errors.Is(err, ErrNotConnected) {
		t.Fatal("revocation left the private connection readable")
	}
	second := demo(reopened, alice)
	if second.ID == first.ID || second.ID == other.ID {
		t.Fatal("a new link reused a previous or foreign ID")
	}
	if err := reopened.RevokeExpected(ctx, alice, first.ID); !errors.Is(err, ErrChanged) {
		t.Fatal("stale revoke removed a newer link")
	}
	if _, err := reopened.SaveDraft(ctx, alice, draft); !errors.Is(err, ErrChanged) {
		t.Fatal("stale draft modified a new link")
	}
}

func TestRevokeDuringVerification(t *testing.T) {
	ctx, _, store, alice, _ := testSteamStore(t)
	started := make(chan struct{})
	release := make(chan struct{})
	var sent atomic.Bool
	store.provider.client.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		if sent.CompareAndSwap(false, true) {
			close(started)
		}
		select {
		case <-release:
			return reply(200, "ns:"+openidNS+"\nis_valid:true\n"), nil
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
	})
	target, err := store.StartLink(ctx, alice, testOrigin)
	mustSucceed(t, err)
	assertion := assertionFor(t, target, "-in-flight")
	result := make(chan error, 1)
	go func() { result <- store.FinishLink(ctx, alice, testOrigin, assertion) }()
	select {
	case <-started:
	case err := <-result:
		t.Fatalf("verification stopped before sending the request: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	err = store.Revoke(ctx, alice)
	close(release)
	mustSucceed(t, err)
	if err := <-result; !errors.Is(err, ErrVerification) {
		t.Fatalf("in-flight verification survived revoke: %v", err)
	}
	if _, err := store.Connection(ctx, alice); !errors.Is(err, ErrNotConnected) {
		t.Fatal("callback recreated a revoked connection")
	}
}

func TestOpenIDRejectsMalformedFields(t *testing.T) {
	state := strings.Repeat("a", 64)
	target := openidEndpoint + "?" + url.Values{
		"openid.mode": {"checkid_setup"}, "openid.realm": {testOrigin + "/"},
		"openid.return_to": {returnTo(testOrigin, state)},
	}.Encode()
	cases := map[string]func(url.Values){
		"short SteamID64": func(values url.Values) {
			values.Set("openid.claimed_id", claimedPrefix+"123")
			values.Set("openid.identity", claimedPrefix+"123")
		},
		"wrong Steam universe": func(values url.Values) {
			values.Set("openid.claimed_id", claimedPrefix+"99000000000000001")
			values.Set("openid.identity", claimedPrefix+"99000000000000001")
		},
		"wrong namespace": func(values url.Values) {
			values.Set("openid.claimed_id", "https://example.invalid/openid/id/"+testSteamID)
			values.Set("openid.identity", "https://example.invalid/openid/id/"+testSteamID)
		},
		"malformed signed name": func(values url.Values) {
			values.Set("openid.signed", strings.Join(mustSign[:], ",")+",op endpoint")
			values.Set("openid.op endpoint", "value")
		},
		"duplicate signed name": func(values url.Values) {
			values.Set("openid.signed", strings.Join(mustSign[:], ",")+",identity")
		},
		"invalid signature length": func(values url.Values) {
			values.Set("openid.sig", "YQ==")
		},
		"noncanonical signature": func(values url.Values) {
			values.Set("openid.sig", "AAAAAAAAAAAAAAAAAAAAAAAAAAA=\r\n")
		},
		"stale nonce": func(values url.Values) {
			values.Set("openid.response_nonce", time.Now().Add(-time.Hour).UTC().Format("2006-01-02T15:04:05Z")+"-stale")
		},
	}
	for name, modify := range cases {
		t.Run(name, func(t *testing.T) {
			query := assertionFor(t, target, "-tamper")
			modify(query)
			if _, _, _, err := parseAssertion(query, returnTo(testOrigin, state), time.Now()); !errors.Is(err, ErrVerification) {
				t.Fatalf("malformed assertion accepted: %v", err)
			}
		})
	}
}
