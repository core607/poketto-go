package site

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/core607/poketto-go/internal/sandbox"
	"github.com/core607/poketto-go/internal/steam"
)

func TestSteamGameProjection(t *testing.T) {
	source := []steam.Game{
		{AppID: 1, InLibrary: true, PlaytimeMinutes: new(0)},
		{AppID: 2, RecentlyPlayed: true, RecentMinutes: new(14)},
		{AppID: 3, InLibrary: true, PlaytimeMinutes: new(120), RecentMinutes: new(0)},
	}
	games := make([]gameInfo, len(source))
	for i, game := range source {
		games[i] = projectGame(game)
	}
	raw, err := encodeLibrary(library{Total: len(games), Games: games}, "", new(0))
	if err != nil {
		t.Fatal(err)
	}
	var page struct{ Games []map[string]any }
	if err := json.Unmarshal(raw, &page); err != nil || len(page.Games) != len(games) {
		t.Fatalf("invalid projection: %s, %v", raw, err)
	}
	for i, want := range []struct {
		total, recent any
		status        string
	}{
		{0.0, nil, "zero_recorded"},
		{nil, 14.0, "unknown"},
		{120.0, 0.0, "played"},
	} {
		row := page.Games[i]
		total, hasTotal := row["playtime_minutes"]
		recent, hasRecent := row["recent_minutes"]
		if !hasTotal || !hasRecent || total != want.total || recent != want.recent ||
			row["total_playtime_status"] != want.status || row["purchase_status"] != "unknown" ||
			row["in_library"] != source[i].InLibrary || row["recently_played"] != source[i].RecentlyPlayed {
			t.Fatalf("game %d: %v", i, row)
		}
	}
}

func TestLargeSteamInputs(t *testing.T) {
	lib := library{Total: 25000, Games: make([]gameInfo, 25000)}
	for i := range lib.Games {
		lib.Games[i] = projectGame(steam.Game{AppID: uint32(i + 1), Name: "Game"})
	}
	if _, err := encodeLibrary(lib, "revision", nil); err == nil || !strings.Contains(err.Error(), "steam_offset") {
		t.Fatal(err)
	}
	for start := 0; start < lib.Total; start += 1000 {
		b, err := encodeLibrary(lib, "revision", &start)
		var decoded struct {
			Games         []gameInfo
			Offset, Total int
			Revision      string `json:"draft_revision"`
		}
		if err != nil || len(b) > sandbox.MaxFileBytes || json.Unmarshal(b, &decoded) != nil || len(decoded.Games) != 1000 || decoded.Games[0].ID != uint32(start+1) || decoded.Offset != start || decoded.Total != 25000 || decoded.Revision != "revision" {
			t.Fatal(start, err)
		}
	}
	report := steam.Achievements{Items: make([]steam.Achievement, 10000)}
	for i := range report.Items {
		report.Items[i].Name = strings.Repeat("&", 160)
	}
	if _, err := encodeAchievements(report, nil); err == nil || !strings.Contains(err.Error(), "achievement_offset") {
		t.Fatal(err)
	}
	start := 9999
	data, err := encodeAchievements(report, &start)
	var last struct {
		Items         []steam.Achievement
		Offset, Total int
	}
	if err != nil || json.Unmarshal(data, &last) != nil || len(last.Items) != 1 || last.Total != 10000 || last.Offset != 9999 {
		t.Fatal(err)
	}
}
