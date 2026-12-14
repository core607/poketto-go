package steam

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
)

// MaxShowcaseGames is the maximum number of games in the built-in showcase.
const MaxShowcaseGames = 12

type ShowcaseDraft struct {
	ConnectionID string   `json:"connection_id"`
	AppIDs       []uint32 `json:"app_ids"`
	ShowPlaytime bool     `json:"show_playtime"`
}

type ShowcaseGame struct {
	AppID           uint32 `json:"app_id"`
	Name            string `json:"name"`
	PlaytimeMinutes *int   `json:"playtime_minutes,omitempty"`
}

type Showcase struct {
	Demo    bool           `json:"demo"`
	Games   []ShowcaseGame `json:"games"`
	Version string         `json:"-"`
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
		return *state.savedDraft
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
		seen := make(map[uint32]bool, len(draft.AppIDs))
		for _, entry := range draft.AppIDs {
			_, known := gameByID(state.Games, entry)
			if !known || seen[entry] {
				return ErrInvalid
			}
			seen[entry] = true
		}
		_, err = tx.Exec(ctx, `UPDATE poketto_steam_links SET draft=$2 WHERE owner_id=$1`, ownerID, draft)
		return err
	})
	if err != nil {
		return ShowcaseDraft{}, err
	}
	return draft, nil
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
	showcase := Showcase{Demo: state.Demo, Games: make([]ShowcaseGame, 0, len(draft.AppIDs))}
	for _, id := range draft.AppIDs {
		game, known := gameByID(state.Games, id)
		if !known {
			continue
		}
		entry := ShowcaseGame{AppID: id, Name: game.Name}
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
