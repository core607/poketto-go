package steam

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func installLink(t *testing.T, s *Store, owner string) {
	t.Helper()
	_, err := s.pool.Exec(t.Context(), `
		INSERT INTO poketto_steam_links (owner_id,link_id,steam_id,demo)
		VALUES ($1,$2,$3,false)`, owner, randomHex(), testSteamID)
	mustSucceed(t, err)
}

func libraryReply(r *http.Request) (*http.Response, error) {
	if r.URL.Path == ownedPath {
		return reply(200, `{"response":{"game_count":1,"games":[{"appid":1,"name":"Test","playtime_forever":100}]}}`), nil
	}
	return reply(200, `{"response":{"total_count":0}}`), nil
}

func TestScheduledRefreshAcrossStores(t *testing.T) {
	ctx, pool, s, alice, bob := testSteamStore(t)
	installLink(t, s, alice)
	_, err := s.ConnectDemo(ctx, bob)
	mustSucceed(t, err)
	second, err := New(ctx, pool)
	mustSucceed(t, err)
	second.provider.client.Transport = s.provider.client.Transport
	calls := 0
	s.provider.client.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Query().Get("steamid") != testSteamID {
			t.Fatal("wrong target")
		}
		if _, err := second.refresh(ctx, "", true); !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("second worker found a claimed or demo link: %v", err)
		}
		if _, err := second.Refresh(ctx, alice); !errors.Is(err, ErrRateLimited) {
			t.Fatalf("manual request missed scheduled cooldown: %v", err)
		}
		return libraryReply(r)
	})
	_, err = s.refresh(ctx, "", true)
	mustSucceed(t, err)
	link, err := second.Connection(ctx, alice)
	mustSucceed(t, err)
	if calls != 2 || link.UpdatedAt.IsZero() || len(link.Games) != 1 || *link.Games[0].PlaytimeMinutes != 100 {
		t.Fatal("expected both reads and a fresh library")
	}
	var scheduled bool
	mustSucceed(t, pool.QueryRow(ctx, `
		SELECT sync_failures=0 AND sync_after-refresh_after=interval '29 minutes 30 seconds'
		FROM poketto_steam_links WHERE owner_id=$1`, alice).Scan(&scheduled))
	if !scheduled {
		t.Fatal("successful update did not schedule the next check")
	}
	_, err = pool.Exec(ctx, `UPDATE poketto_steam_links SET refresh_after='epoch' WHERE owner_id=$1`, alice)
	mustSucceed(t, err)
	if _, err := second.refresh(ctx, "", true); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("background worker ignored a fresh snapshot")
	}
	second.provider.client.Transport = mockTransport(libraryReply)
	_, err = second.Refresh(ctx, alice)
	mustSucceed(t, err)
}

func TestScheduledRefreshBackoffAndCoverage(t *testing.T) {
	ctx, pool, s, owner, _ := testSteamStore(t)
	installLink(t, s, owner)
	s.provider.client.Transport = mockTransport(libraryReply)
	old, err := s.Refresh(ctx, owner)
	mustSucceed(t, err)
	_, err = pool.Exec(ctx, `UPDATE poketto_steam_links SET refresh_after='epoch',sync_after=NULL`)
	mustSucceed(t, err)
	if _, err = s.refresh(ctx, "", true); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("fresh link predating migration should wait")
	}
	for i, minutes := range []int{5, 10, 20, 40, 80, 80} {
		_, err = pool.Exec(ctx, `UPDATE poketto_steam_links SET refresh_after='epoch', sync_after='epoch'`)
		mustSucceed(t, err)
		s.provider.client.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
			if i == 0 {
				return reply(503, ""), nil
			}
			if i == 1 {
				return reply(403, ""), nil
			}
			if r.URL.Path == recentPath {
				return reply(429, ""), nil
			}
			return reply(200, `{"response":{"game_count":0}}`), nil
		})
		want := ErrRateLimited
		if i < 2 {
			want = ErrProvider
		}
		if _, err = s.refresh(ctx, "", true); !errors.Is(err, want) {
			t.Fatalf("expected failure %v, got %v", want, err)
		}
		kept, err := s.Connection(ctx, owner)
		mustSucceed(t, err)
		if len(kept.Games) != 1 || !old.UpdatedAt.Equal(kept.UpdatedAt) {
			t.Fatal("partial or failed read changed a previous snapshot")
		}
		var delay int
		mustSucceed(t, pool.QueryRow(ctx, `
			SELECT extract(epoch FROM sync_after-refresh_after)::int+30 FROM poketto_steam_links`).Scan(&delay))
		if delay != minutes*60 {
			t.Fatalf("retry delay %d, want %d minutes", delay, minutes)
		}
	}
	_, err = pool.Exec(ctx, `UPDATE poketto_steam_links SET refresh_after='epoch'`)
	mustSucceed(t, err)
	s.provider.client.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == ownedPath {
			return reply(200, `{"response":{}}`), nil
		}
		return libraryReply(r)
	})
	private, err := s.Refresh(ctx, owner)
	mustSucceed(t, err)
	if private.Library != StatusUnavailable || private.Recent != StatusAvailable || len(private.Games) != 0 {
		t.Fatal("concealed data and a known empty list need distinct coverage")
	}
}

func TestLateSteamResponse(t *testing.T) {
	for _, action := range []string{"disconnect", "relink", "newer refresh"} {
		t.Run(action, func(t *testing.T) {
			ctx, pool, s, owner, _ := testSteamStore(t)
			installLink(t, s, owner)
			other, err := New(ctx, pool)
			mustSucceed(t, err)
			other.provider.client.Transport = mockTransport(libraryReply)
			s.provider.client.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
				if action == "disconnect" {
					if r.URL.Path != ownedPath {
						t.Fatal("sent a second provider request after disconnect")
					}
					mustSucceed(t, s.Revoke(ctx, owner))
				} else if r.URL.Path == recentPath {
					if action == "relink" {
						mustSucceed(t, s.Revoke(ctx, owner))
						installLink(t, s, owner)
					} else {
						_, err := pool.Exec(ctx, `UPDATE poketto_steam_links SET refresh_after='epoch'`)
						mustSucceed(t, err)
						_, err = other.Refresh(ctx, owner)
						mustSucceed(t, err)
					}
				}
				return reply(200, `{"response":{"games":[]}}`), nil
			})
			if _, err := s.refresh(ctx, "", true); !errors.Is(err, ErrChanged) {
				t.Fatalf("expected a stale response, got %v", err)
			}
			link, err := s.Connection(ctx, owner)
			switch action {
			case "disconnect":
				if !errors.Is(err, ErrNotConnected) {
					t.Fatal("a revoked account was restored")
				}
			case "relink":
				if err != nil || !link.UpdatedAt.IsZero() {
					t.Fatal("the new link inherited a stale read")
				}
			default:
				if err != nil || len(link.Games) != 1 {
					t.Fatal("an older response undid a manual refresh")
				}
			}
		})
	}
}

func TestSyncLibrariesShutdown(t *testing.T) {
	ctx, pool, s, owner, _ := testSteamStore(t)
	installLink(t, s, owner)
	t.Setenv("POKETTO_STEAM_API_KEY", "")
	disabled, err := New(ctx, pool)
	mustSucceed(t, err)
	disabled.SyncLibraries(ctx)
	started := make(chan struct{})
	s.provider.client.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		close(started)
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	run, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.SyncLibraries(run)
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not claim an unsynced live link")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown did not stop the in-flight read")
	}
	link, err := s.Connection(ctx, owner)
	mustSucceed(t, err)
	if !link.UpdatedAt.IsZero() {
		t.Fatal("cancelled read installed a snapshot")
	}
}
