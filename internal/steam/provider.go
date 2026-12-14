package steam

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const (
	apiHost      = "https://api.steampowered.com"
	ownedPath    = "/IPlayerService/GetOwnedGames/v1/"
	recentPath   = "/IPlayerService/GetRecentlyPlayedGames/v1/"
	achievePath  = "/ISteamUserStats/GetPlayerAchievements/v1/"
	maxReplySize = 8 << 20
)

type provider struct {
	client *http.Client
	key    string
	slots  chan struct{}
}

func (p provider) request(ctx context.Context, req *http.Request, limit int64) ([]byte, int, error) {
	select {
	case p.slots <- struct{}{}:
		defer func() { <-p.slots }()
	case <-ctx.Done():
		return nil, 0, ctx.Err()
	default:
		return nil, 0, ErrRateLimited
	}
	res, err := p.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, 0, ctx.Err()
		}
		// Transport errors can include URLs and identifying request parameters.
		return nil, 0, ErrProvider
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusTooManyRequests {
		return nil, res.StatusCode, ErrRateLimited
	}
	if res.StatusCode != http.StatusOK {
		return nil, res.StatusCode, nil
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || int64(len(body)) > limit {
		return nil, res.StatusCode, ErrProvider
	}
	return body, res.StatusCode, nil
}

func (p provider) api(ctx context.Context, path string, params url.Values, result any) (int, error) {
	if p.key == "" {
		return 0, ErrUnconfigured
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiHost+path+"?"+params.Encode(), nil)
	if err != nil {
		return 0, ErrProvider
	}
	req.Header.Set("x-webapi-key", p.key)
	req.Header.Set("Accept", "application/json")
	body, status, err := p.request(ctx, req, maxReplySize)
	if err != nil {
		return status, err
	}
	if status == http.StatusOK && json.Unmarshal(body, result) != nil {
		return status, ErrProvider
	}
	return status, nil
}

type reportedGame struct {
	AppID   uint32 `json:"appid"`
	Name    string `json:"name"`
	Minutes *int   `json:"playtime_forever"`
	Recent  *int   `json:"playtime_2weeks"`
}

type reportedGames struct {
	GameCount  *int            `json:"game_count"`
	TotalCount *int            `json:"total_count"`
	Games      *[]reportedGame `json:"games"`
}

func (p provider) games(ctx context.Context, steamID string, owned bool) (Status, []reportedGame, error) {
	path := recentPath
	params := url.Values{"steamid": {steamID}}
	if owned {
		path = ownedPath
		params.Set("include_appinfo", "1")
		params.Set("include_played_free_games", "1")
	}
	var result struct {
		Response *reportedGames `json:"response"`
	}
	status, err := p.api(ctx, path, params, &result)
	if err != nil {
		return StatusUnknown, nil, err
	}
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return StatusUnavailable, nil, nil
	case http.StatusOK:
		if result.Response == nil {
			return StatusUnknown, nil, ErrProvider
		}
		count := result.Response.TotalCount
		if owned {
			count = result.Response.GameCount
		}
		if result.Response.Games != nil {
			games := *result.Response.Games
			if len(games) > 25000 || count != nil && (*count < 0 || *count != len(games)) {
				return StatusUnknown, nil, ErrProvider
			}
			return StatusAvailable, games, nil
		}
		if count != nil && *count == 0 {
			return StatusAvailable, nil, nil
		}
		return StatusUnavailable, nil, nil
	default:
		return StatusUnknown, nil, ErrProvider
	}
}

func (p provider) snapshot(ctx context.Context, steamID string) (snapshot, error) {
	if p.key == "" {
		return snapshot{}, ErrUnconfigured
	}
	libraryStatus, library, libraryErr := p.games(ctx, steamID, true)
	if ctx.Err() != nil {
		return snapshot{}, ctx.Err()
	}
	if errors.Is(libraryErr, ErrRateLimited) {
		return snapshot{}, libraryErr
	}
	recentStatus, recent, recentErr := p.games(ctx, steamID, false)
	if ctx.Err() != nil {
		return snapshot{}, ctx.Err()
	}
	if libraryErr != nil && recentErr != nil {
		return snapshot{}, recentErr
	}

	games := make([]Game, 0, len(library)+len(recent))
	index := make(map[uint32]int, cap(games))
	for _, entry := range recent {
		if entry.AppID == 0 {
			continue
		}
		if _, duplicate := index[entry.AppID]; duplicate {
			continue
		}
		index[entry.AppID] = len(games)
		games = append(games, Game{
			AppID: entry.AppID, Name: cleanTitle(entry.Name), RecentlyPlayed: true,
			PlaytimeMinutes: nonnegative(entry.Minutes), RecentMinutes: nonnegative(entry.Recent),
		})
	}
	for _, entry := range library {
		if entry.AppID == 0 {
			continue
		}
		if i, found := index[entry.AppID]; found {
			game := &games[i]
			game.InLibrary = true
			if name := cleanTitle(entry.Name); name != "" {
				game.Name = name
			}
			if minutes := nonnegative(entry.Minutes); minutes != nil {
				game.PlaytimeMinutes = minutes
			}
			continue
		}
		index[entry.AppID] = len(games)
		games = append(games, Game{
			AppID: entry.AppID, Name: cleanTitle(entry.Name), InLibrary: true,
			PlaytimeMinutes: nonnegative(entry.Minutes),
		})
	}
	for i := range games {
		if games[i].Name == "" {
			games[i].Name = "Steam 应用 " + strconv.FormatUint(uint64(games[i].AppID), 10)
		}
	}
	rankGames(games)
	return snapshot{Library: libraryStatus, Recent: recentStatus, Games: games}, nil
}

func (p provider) achievements(ctx context.Context, steamID string, appID uint32) (Achievements, error) {
	params := url.Values{
		"steamid": {steamID},
		"appid":   {strconv.FormatUint(uint64(appID), 10)},
		"l":       {"schinese"},
	}
	var result struct {
		PlayerStats *struct {
			Success      bool   `json:"success"`
			SteamID      string `json:"steamID"`
			Achievements *[]struct {
				APIName  string `json:"apiname"`
				Name     string `json:"name"`
				Achieved *int   `json:"achieved"`
			} `json:"achievements"`
		} `json:"playerstats"`
	}
	state := Achievements{AppID: appID, Status: StatusUnavailable}
	status, err := p.api(ctx, achievePath, params, &result)
	if err != nil {
		return state, err
	}
	if status == http.StatusBadRequest || status == http.StatusUnauthorized || status == http.StatusForbidden {
		return state, nil
	}
	if status != http.StatusOK || result.PlayerStats == nil {
		return state, ErrProvider
	}
	stats := result.PlayerStats
	if stats.SteamID != "" && stats.SteamID != steamID {
		return state, ErrProvider
	}
	if !stats.Success || stats.Achievements == nil {
		return state, nil
	}
	if len(*stats.Achievements) > 10000 {
		return state, ErrProvider
	}
	state.Status = StatusAvailable
	state.Items = make([]Achievement, 0, len(*stats.Achievements))
	for _, entry := range *stats.Achievements {
		name := cleanTitle(entry.Name)
		if name == "" {
			name = cleanTitle(entry.APIName)
		}
		if name == "" || entry.Achieved == nil || *entry.Achieved < 0 || *entry.Achieved > 1 {
			return Achievements{}, ErrProvider
		}
		state.Items = append(state.Items, Achievement{Name: name, Unlocked: *entry.Achieved == 1})
	}
	return state, nil
}

func nonnegative(v *int) *int {
	if v == nil || *v < 0 {
		return nil
	}
	return v
}

func cleanTitle(name string) string {
	name = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return ' '
		}
		return r
	}, name)), " ")
	// The publication model has a shorter bound than the provider.
	characters := []rune(name)
	if len(characters) > 160 {
		return string(characters[:160])
	}
	return name
}

func failedOperation(what string, err error) error {
	return fmt.Errorf("%s: %w", what, err)
}
