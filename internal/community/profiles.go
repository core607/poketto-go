package community

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

type ProfileSettings struct {
	DisplayName, Bio string
	WorldIntro       string
	WorldTheme       string
	WorldOrder       string
}

type Profile struct {
	ID, Username, PublicTheme string
	ProfileSettings
	WorldEnabled, IsBot         bool
	Revision                    int64
	Manual                      bool
	Followers, Following, Works int
	Followed                    bool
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
		!in(settings.WorldTheme, "fern", "peach", "night", "sea", "tools", "print") || !in(settings.WorldOrder, "recent", "writing", "games") {
		return ProfileSettings{}, ErrInvalid
	}
	return settings, nil
}

const authorCounts = `(SELECT count(*) FROM poketto_follows f WHERE f.target_id=u.id) AS followers,
		       (SELECT count(*) FROM poketto_follows f WHERE f.follower_id=u.id),
		       EXISTS(SELECT 1 FROM poketto_follows f WHERE f.follower_id=$1 AND f.target_id=u.id),
		       (SELECT count(*) FROM poketto_public_posts w WHERE w.owner_id=u.id AND w.active) AS works`

func (s *Store) Profile(ctx context.Context, viewerID, username string) (Profile, error) {
	if !usernamePattern.MatchString(username) {
		return Profile{}, ErrNotFound
	}
	var p Profile
	err := s.pool.QueryRow(ctx, `
		SELECT u.id,u.username,COALESCE(NULLIF(pr.display_name,''),u.username),u.is_bot,COALESCE(pr.bio,''),
		       COALESCE(pr.public_theme,'sea'),COALESCE(pr.revision,0), pr.card_picks IS NOT NULL, COALESCE(pr.world_enabled,false),COALESCE(pr.world_intro,''),
		       COALESCE(pr.world_theme,'fern'),COALESCE(pr.world_order,'recent'),
		       `+authorCounts+`
		FROM poketto_users u LEFT JOIN poketto_profiles pr ON pr.owner_id=u.id
		WHERE u.username_key=lower($2::text COLLATE "C") AND (
			u.id=$1 OR pr.owner_id IS NOT NULL
			OR EXISTS(SELECT FROM poketto_follows f WHERE f.follower_id=$1 AND f.target_id=u.id)
			OR EXISTS(SELECT FROM poketto_follows f WHERE f.follower_id=u.id AND f.target_id=$1)
			OR EXISTS(SELECT 1 FROM poketto_public_posts p WHERE p.owner_id=u.id AND p.active)
			OR EXISTS(SELECT 1 FROM poketto_reposts r JOIN poketto_public_posts p ON p.id=r.post_id
			          WHERE r.user_id=u.id AND p.active AND p.allow_repost)
			OR EXISTS(SELECT 1 FROM poketto_comments c JOIN poketto_public_posts p ON p.id=c.post_id
			          WHERE c.author_id=u.id AND p.active)
		)`, viewerID, username).Scan(&p.ID, &p.Username, &p.DisplayName, &p.IsBot, &p.Bio,
		&p.PublicTheme, &p.Revision, &p.Manual, &p.WorldEnabled, &p.WorldIntro, &p.WorldTheme, &p.WorldOrder, &p.Followers, &p.Following, &p.Followed, &p.Works)
	if !p.WorldEnabled && p.ID != viewerID {
		p.WorldIntro, p.WorldTheme, p.WorldOrder = "", "", ""
	}
	return p, rowError(err)
}

// CardChoice is an active original publication. The source note ID never
// enters a card selection. Previously selected items come first, in order.
type CardChoice struct {
	ID, Title string
	Selected  bool
}

func (s *Store) CardChoices(ctx context.Context, ownerID string) ([]CardChoice, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT p.id,p.title,array_position(pr.card_picks,p.id) IS NOT NULL
		FROM poketto_public_posts p LEFT JOIN poketto_profiles pr ON pr.owner_id=p.owner_id
		WHERE p.active AND p.owner_id=$1
		ORDER BY array_position(pr.card_picks,p.id) NULLS LAST, p.published_at DESC, p.id`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var choices []CardChoice
	for rows.Next() {
		var c CardChoice
		if err := rows.Scan(&c.ID, &c.Title, &c.Selected); err != nil {
			return nil, err
		}
		choices = append(choices, c)
	}
	return choices, rows.Err()
}

// UpdateProfile never enables a link. A nil selection follows public posts.
// An explicit empty selection keeps even future public posts off the card.
func (s *Store) UpdateProfile(ctx context.Context, ownerID string, settings ProfileSettings, expected int64, picks []string) error {
	return s.updateProfile(ctx, ownerID, settings, expected, picks, false)
}

// UpdatePublicProfile applies the confirmed theme to both public presentations.
// Older clients edit only the card theme.
func (s *Store) UpdatePublicProfile(ctx context.Context, ownerID string, settings ProfileSettings, expected int64, picks []string) error {
	return s.updateProfile(ctx, ownerID, settings, expected, picks, true)
}

func (s *Store) updateProfile(ctx context.Context, ownerID string, settings ProfileSettings, expected int64, picks []string, applyTheme bool) error {
	if !isHex(ownerID, 32) || expected < 0 {
		return ErrInvalid
	}
	settings, err := normalizeProfile(settings)
	if err != nil {
		return err
	}
	if picks != nil {
		var n int
		err := s.pool.QueryRow(ctx, `
			SELECT count(*) FROM poketto_public_posts
			WHERE owner_id=$1 AND active AND id=ANY($2::text[])`, ownerID, picks).Scan(&n)
		if err != nil {
			return err
		}
		if n != len(picks) {
			return ErrInvalid
		}
	}
	if expected == 0 {
		return profileChange(s.pool.Exec(ctx, `
			INSERT INTO poketto_profiles
				(owner_id,display_name,bio,world_enabled,world_intro,world_theme,world_order,card_picks,public_theme)
			VALUES($1,$2,$3,false,$4,$5,$6,$7,CASE WHEN $8 THEN $5 END) ON CONFLICT DO NOTHING`,
			ownerID, settings.DisplayName, settings.Bio, settings.WorldIntro, settings.WorldTheme, settings.WorldOrder, picks, applyTheme))
	}
	return profileChange(s.pool.Exec(ctx, `
		UPDATE poketto_profiles SET display_name=$2,bio=$3,world_intro=$4,world_theme=$5,
		       world_order=$6,card_picks=$7,public_theme=CASE WHEN $9 THEN $5 ELSE public_theme END,revision=revision+1
		WHERE owner_id=$1 AND revision=$8`,
		ownerID, settings.DisplayName, settings.Bio, settings.WorldIntro, settings.WorldTheme, settings.WorldOrder, picks, expected, applyTheme))
}

// SetCardSharing binds the decision to the profile shown in the preview.
// Sharing before the first edit uses the standard theme and public identity.
func (s *Store) SetCardSharing(ctx context.Context, ownerID string, expected int64, share bool) error {
	if !isHex(ownerID, 32) || expected < 0 {
		return ErrInvalid
	}
	if expected == 0 {
		if !share {
			return ErrConflict
		}
		return profileChange(s.pool.Exec(ctx, `
			INSERT INTO poketto_profiles
				(owner_id,display_name,bio,world_enabled,world_intro,world_theme,world_order)
			VALUES($1,'','',true,'','fern','recent') ON CONFLICT DO NOTHING`, ownerID))
	}
	return profileChange(s.pool.Exec(ctx, `
		UPDATE poketto_profiles SET world_enabled=$3,revision=revision+1
		WHERE owner_id=$1 AND revision=$2 AND world_enabled<>$3`, ownerID, expected, share))
}

func profileChange(tag pgconn.CommandTag, err error) error {
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrConflict
	}
	return nil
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
