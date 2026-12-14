package community

import (
	"context"
	"encoding/json"
	"strings"
)

type ProfileSettings struct {
	DisplayName, Bio string
	WorldEnabled     bool
	WorldIntro       string
	WorldTheme       string
	WorldOrder       string
}

type Profile struct {
	ID, Username string
	ProfileSettings
	Followers, Following int
	Followed             bool
}

func normalizeProfile(settings ProfileSettings) (ProfileSettings, error) {
	settings.DisplayName = strings.TrimSpace(settings.DisplayName)
	settings.Bio = strings.TrimSpace(settings.Bio)
	settings.WorldIntro = strings.TrimSpace(settings.WorldIntro)
	if settings.WorldTheme == "" {
		settings.WorldTheme = "fern"
	}
	if settings.WorldOrder == "" {
		settings.WorldOrder = "recent"
	}
	if !shortText(settings.DisplayName, 60) || !textOK(settings.Bio, 400) || !textOK(settings.WorldIntro, 1200) ||
		!in(settings.WorldTheme, "fern", "peach", "night") || !in(settings.WorldOrder, "recent", "writing", "games") {
		return ProfileSettings{}, ErrInvalid
	}
	return settings, nil
}

func (s *Store) Profile(ctx context.Context, viewerID, username string) (Profile, error) {
	if !usernamePattern.MatchString(username) {
		return Profile{}, ErrNotFound
	}
	var p Profile
	err := s.pool.QueryRow(ctx, `
		SELECT u.id,u.username,COALESCE(NULLIF(pr.display_name,''),u.username),COALESCE(pr.bio,''),
		       COALESCE(pr.world_enabled,false),COALESCE(pr.world_intro,''),
		       COALESCE(pr.world_theme,'fern'),COALESCE(pr.world_order,'recent'),
		       (SELECT count(*) FROM poketto_follows f WHERE f.target_id=u.id),
		       (SELECT count(*) FROM poketto_follows f WHERE f.follower_id=u.id),
		       EXISTS(SELECT 1 FROM poketto_follows f WHERE f.follower_id=$1 AND f.target_id=u.id)
		FROM poketto_users u LEFT JOIN poketto_profiles pr ON pr.owner_id=u.id
		WHERE u.username_key=lower($2::text COLLATE "C") AND (
			u.id=$1 OR pr.owner_id IS NOT NULL
			OR EXISTS(SELECT 1 FROM poketto_public_posts p WHERE p.owner_id=u.id AND p.active)
			OR EXISTS(SELECT 1 FROM poketto_reposts r JOIN poketto_public_posts p ON p.id=r.post_id
			          WHERE r.user_id=u.id AND p.active AND p.allow_repost)
			OR EXISTS(SELECT 1 FROM poketto_comments c JOIN poketto_public_posts p ON p.id=c.post_id
			          WHERE c.author_id=u.id AND p.active)
		)`, viewerID, username).Scan(&p.ID, &p.Username, &p.DisplayName, &p.Bio,
		&p.WorldEnabled, &p.WorldIntro, &p.WorldTheme, &p.WorldOrder, &p.Followers, &p.Following, &p.Followed)
	if !p.WorldEnabled && p.ID != viewerID {
		p.WorldIntro, p.WorldTheme, p.WorldOrder = "", "", ""
	}
	return p, rowError(err)
}

// UpdateProfile publishes these settings for the authenticated owner.
func (s *Store) UpdateProfile(ctx context.Context, ownerID string, settings ProfileSettings) error {
	if !isHex(ownerID, 32) {
		return ErrInvalid
	}
	settings, err := normalizeProfile(settings)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO poketto_profiles
			(owner_id,display_name,bio,world_enabled,world_intro,world_theme,world_order)
		VALUES($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT(owner_id) DO UPDATE SET display_name=excluded.display_name,bio=excluded.bio,
			world_enabled=excluded.world_enabled,world_intro=excluded.world_intro,
			world_theme=excluded.world_theme,world_order=excluded.world_order`,
		ownerID, settings.DisplayName, settings.Bio, settings.WorldEnabled, settings.WorldIntro,
		settings.WorldTheme, settings.WorldOrder)
	return err
}

// SaveProfileDraft stores owner-only presentation settings. Publishing requires
// a separate UpdateProfile call from an explicitly confirmed browser action.
func (s *Store) SaveProfileDraft(ctx context.Context, ownerID string, settings ProfileSettings) error {
	if !isHex(ownerID, 32) {
		return ErrInvalid
	}
	settings, err := normalizeProfile(settings)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO poketto_profile_drafts(owner_id,settings) VALUES($1,$2::jsonb)
		ON CONFLICT(owner_id) DO UPDATE SET settings=excluded.settings`, ownerID, raw)
	return err
}

func (s *Store) ProfileDraft(ctx context.Context, ownerID string) (ProfileSettings, error) {
	if !isHex(ownerID, 32) {
		return ProfileSettings{}, ErrInvalid
	}
	var raw []byte
	err := s.pool.QueryRow(ctx, "SELECT settings FROM poketto_profile_drafts WHERE owner_id=$1", ownerID).Scan(&raw)
	if err != nil {
		return ProfileSettings{}, rowError(err)
	}
	var settings ProfileSettings
	err = json.Unmarshal(raw, &settings)
	return settings, err
}

func (s *Store) SetFollow(ctx context.Context, viewerID, target string, enabled bool) error {
	if !isHex(viewerID, 32) {
		return ErrInvalid
	}
	if !enabled {
		if !usernamePattern.MatchString(target) {
			return ErrNotFound
		}
		_, err := s.pool.Exec(ctx, `
			DELETE FROM poketto_follows f USING poketto_users u
			WHERE f.follower_id=$1 AND f.target_id=u.id AND u.username_key=lower($2::text COLLATE "C")`,
			viewerID, target)
		return err
	}
	profile, err := s.Profile(ctx, viewerID, target)
	if err != nil {
		return err
	}
	if profile.ID == viewerID {
		return ErrForbidden
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO poketto_follows(follower_id,target_id) VALUES($1,$2) ON CONFLICT DO NOTHING`,
		viewerID, profile.ID)
	return err
}
