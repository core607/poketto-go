package steam

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// MaxShowcaseGames is the maximum number of games in the built-in showcase.
const MaxShowcaseGames = 12

type ShowcaseDraft struct {
	Revision     string            `json:"revision,omitempty"`
	Title        string            `json:"title,omitempty"`
	Description  string            `json:"description,omitempty"`
	Reviews      map[uint32]string `json:"reviews,omitempty"`
	Topic        bool              `json:"topic,omitempty"`
	ConnectionID string            `json:"connection_id"`
	AppIDs       []uint32          `json:"app_ids"`
	ShowPlaytime bool              `json:"show_playtime"`
}

type ShowcaseGame struct {
	Review          string `json:"review,omitempty"`
	AppID           uint32 `json:"app_id"`
	Name            string `json:"name"`
	PlaytimeMinutes *int   `json:"playtime_minutes,omitempty"`
}

type Showcase struct {
	Title       string         `json:"title"`
	Description string         `json:"description"`
	Topic       bool           `json:"topic"`
	Demo        bool           `json:"demo"`
	Games       []ShowcaseGame `json:"games"`
	Version     string         `json:"-"`
}

// Draft returns an existing private selection or the initial ranked defaults.
func (s *Store) Draft(ctx context.Context, ownerID string) (ShowcaseDraft, error) {
	state, err := readLink(ctx, s.pool, ownerID, false)
	if err != nil {
		return ShowcaseDraft{}, err
	}
	return draftFor(state), nil
}

func draftFor(state linkState) ShowcaseDraft {
	if state.savedDraft != nil {
		draft := *state.savedDraft
		if draft.Revision == "" {
			// Drafts saved before versioning still need protection on their first edit.
			raw, _ := json.Marshal(draft)
			hash := sha256.Sum256(raw)
			draft.Revision = hex.EncodeToString(hash[:])
		}
		return draft
	}
	draft := ShowcaseDraft{ConnectionID: state.ID, AppIDs: []uint32{}}
	for _, game := range state.Games[:min(6, len(state.Games))] {
		draft.AppIDs = append(draft.AppIDs, game.AppID)
	}
	return draft
}

// SaveDraft changes only the private selection for the expected connection.
func (s *Store) SaveDraft(ctx context.Context, ownerID string, draft ShowcaseDraft) (ShowcaseDraft, error) {
	if draft.ConnectionID == "" || len(draft.AppIDs) > MaxShowcaseGames {
		return ShowcaseDraft{}, ErrInvalid
	}
	validText := func(s string, max int) bool {
		return utf8.ValidString(s) && utf8.RuneCountInString(s) <= max && !strings.ContainsRune(s, 0)
	}
	draft.Title = strings.TrimSpace(draft.Title)
	if !validText(draft.Title, 200) || strings.ContainsAny(draft.Title, "\r\n") || !validText(draft.Description, 1000) || len(draft.Reviews) > len(draft.AppIDs) {
		return ShowcaseDraft{}, ErrInvalid
	}
	if draft.AppIDs == nil {
		draft.AppIDs = []uint32{}
	}
	err := s.withOwner(ctx, ownerID, func(tx pgx.Tx) error {
		state, err := readLink(ctx, tx, ownerID, true)
		if errors.Is(err, ErrNotConnected) || err == nil && state.ID != draft.ConnectionID {
			return ErrChanged
		}
		if err != nil {
			return err
		}
		if draftFor(state).Revision != draft.Revision {
			return ErrChanged
		}
		draft.Revision = rand.Text()
		seen := make(map[uint32]bool, len(draft.AppIDs))
		for _, entry := range draft.AppIDs {
			_, known := gameByID(state.Games, entry)
			if !known || seen[entry] {
				return ErrInvalid
			}
			seen[entry] = true
		}
		for id, review := range draft.Reviews {
			if !seen[id] || !validText(review, 180) {
				return ErrInvalid
			}
		}
		_, err = tx.Exec(ctx, `UPDATE poketto_steam_links SET draft=$2 WHERE owner_id=$1`, ownerID, draft)
		return err
	})
	if err != nil {
		return ShowcaseDraft{}, err
	}
	return draft, nil
}

// Editor returns a coherent owner view even if another client saves mid-request.
func (s *Store) Editor(ctx context.Context, ownerID string) (Connection, ShowcaseDraft, Showcase, error) {
	state, err := readLink(ctx, s.pool, ownerID, false)
	if err != nil {
		return Connection{}, ShowcaseDraft{}, Showcase{}, err
	}
	draft := draftFor(state)
	preview, err := previewFor(state)
	return state.Connection, draft, preview, err
}

// Preview exposes only the data a publication would contain.
func (s *Store) Preview(ctx context.Context, ownerID string) (Showcase, error) {
	state, err := readLink(ctx, s.pool, ownerID, false)
	if err != nil {
		return Showcase{}, err
	}
	return previewFor(state)
}

func previewFor(state linkState) (Showcase, error) {
	draft := draftFor(state)
	showcase := Showcase{Title: draft.Title, Description: draft.Description, Topic: draft.Topic, Demo: state.Demo, Games: make([]ShowcaseGame, 0, len(draft.AppIDs))}
	if showcase.Title == "" {
		showcase.Title = "Steam 游戏展柜"
	}
	for _, id := range draft.AppIDs {
		game, known := gameByID(state.Games, id)
		if !known {
			continue
		}
		entry := ShowcaseGame{AppID: id, Name: game.Name, Review: draft.Reviews[id]}
		if draft.ShowPlaytime {
			entry.PlaytimeMinutes = game.PlaytimeMinutes
		}
		showcase.Games = append(showcase.Games, entry)
	}

	versionData, err := json.Marshal(struct {
		Draft     ShowcaseDraft
		Showcase  Showcase
		UpdatedAt string
	}{draft, showcase, state.UpdatedAt.UTC().Format("2006-01-02T15:04:05.999999999Z")})
	if err != nil {
		return Showcase{}, err
	}
	digest := sha256.Sum256(versionData)
	showcase.Version = hex.EncodeToString(digest[:])
	return showcase, nil
}

// CommitPreview publishes the exact version confirmed by the owner using the
// same database transaction. publish must use the provided transaction.
func (s *Store) CommitPreview(ctx context.Context, ownerID, version string, publish func(pgx.Tx, Showcase) error) error {
	if len(version) != 64 || publish == nil {
		return ErrInvalid
	}
	return s.withOwner(ctx, ownerID, func(tx pgx.Tx) error {
		state, err := readLink(ctx, tx, ownerID, true)
		if errors.Is(err, ErrNotConnected) {
			return ErrChanged
		}
		if err != nil {
			return err
		}
		showcase, err := previewFor(state)
		if err != nil {
			return err
		}
		if subtle.ConstantTimeCompare([]byte(version), []byte(showcase.Version)) != 1 {
			return ErrChanged
		}
		if len(showcase.Games) == 0 {
			return ErrUnavailable
		}
		return publish(tx, showcase)
	})
}
