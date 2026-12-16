package site

import (
	"encoding/json"
	"errors"

	"github.com/core607/poketto-go/internal/sandbox"
	"github.com/core607/poketto-go/internal/steam"
)

// A complete snapshot remains the default. Never silently truncate one
// and let an agent mistake the first page for a collection-wide ranking.
func steamInputPage[T any](rows []T, offset *int) ([]T, int, error) {
	if offset == nil {
		return rows, 0, nil
	}
	start := *offset
	if start < 0 || start > len(rows) {
		return nil, 0, errors.New("invalid Steam page offset")
	}
	return rows[start:min(len(rows), start+1000)], start, nil
}

func encodeLibrary(lib library, revision string, offset *int) ([]byte, error) {
	page, start, err := steamInputPage(lib.Games, offset)
	if err != nil {
		return nil, err
	}
	lib.Games = page
	raw, err := json.Marshal(struct {
		library
		Offset        int    `json:"offset"`
		DraftRevision string `json:"draft_revision,omitempty"`
	}{lib, start, revision})
	if err != nil || len(raw) > sandbox.MaxFileBytes {
		return nil, errors.New("library exceeds 2 MiB; use steam_offset starting at 0 in steps of 1000")
	}
	return raw, nil
}

func encodeAchievements(report steam.Achievements, offset *int) ([]byte, error) {
	total := len(report.Items)
	page, start, err := steamInputPage(report.Items, offset)
	if err != nil {
		return nil, err
	}
	report.Items = page
	raw, err := json.Marshal(struct {
		steam.Achievements
		Offset int `json:"offset"`
		Total  int `json:"total"`
	}{report, start, total})
	if err != nil || len(raw) > sandbox.MaxFileBytes {
		return nil, errors.New("achievements exceed 2 MiB; use achievement_offset starting at 0 in steps of 1000")
	}
	return raw, nil
}
