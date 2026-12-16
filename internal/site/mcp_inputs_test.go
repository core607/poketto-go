package site

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/core607/poketto-go/internal/sandbox"
	"github.com/core607/poketto-go/internal/steam"
)

func TestLargeSteamInputs(t *testing.T) {
	lib := library{Total: 25000, Games: make([]gameInfo, 25000)}
	for i := range lib.Games {
		lib.Games[i] = gameInfo{ID: uint32(i + 1), Name: "Game"}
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
