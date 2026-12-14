package steam

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	openidEndpoint = "https://steamcommunity.com/openid/login"
	openidNS       = "http://specs.openid.net/auth/2.0"
	openidSelect   = openidNS + "/identifier_select"
	claimedPrefix  = "https://steamcommunity.com/openid/id/"
	callbackPath   = "/steam/callback"
	linkTTL        = 10 * time.Minute
)

var mustSign = [...]string{"op_endpoint", "return_to", "response_nonce", "assoc_handle", "claimed_id", "identity"}

// StartLink returns the fixed Steam OpenID endpoint for a single local link attempt.
func (s *Store) StartLink(ctx context.Context, ownerID, origin string) (string, error) {
	if !s.Configured() {
		return "", ErrUnconfigured
	}
	origin, err := normalizeOrigin(origin)
	if err != nil {
		return "", err
	}
	state := randomHex()
	digest := sha256.Sum256([]byte(state))
	err = s.withOwner(ctx, ownerID, func(tx pgx.Tx) error {
		var connected bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM poketto_steam_links WHERE owner_id=$1)`, ownerID).Scan(&connected); err != nil {
			return err
		}
		if connected {
			return ErrAlreadyLinked
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO poketto_steam_attempts (owner_id, state_digest, origin, expires_at)
			VALUES ($1, $2, $3, statement_timestamp() + $4::integer * interval '1 second')
			ON CONFLICT (owner_id) DO UPDATE SET state_digest=EXCLUDED.state_digest,
				origin=EXCLUDED.origin, expires_at=EXCLUDED.expires_at
		`, ownerID, digest[:], origin, int32(linkTTL/time.Second))
		return err
	})
	if err != nil {
		return "", failedOperation("start Steam verification", err)
	}
	query := url.Values{
		"openid.ns":         {openidNS},
		"openid.mode":       {"checkid_setup"},
		"openid.claimed_id": {openidSelect},
		"openid.identity":   {openidSelect},
		"openid.return_to":  {returnTo(origin, state)},
		"openid.realm":      {origin + "/"},
	}
	return openidEndpoint + "?" + query.Encode(), nil
}

// FinishLink verifies a signed callback and links the account in the same
// transaction which consumes its pending state and nonce.
func (s *Store) FinishLink(ctx context.Context, ownerID, origin string, query url.Values) error {
	if !s.Configured() {
		return ErrUnconfigured
	}
	origin, err := normalizeOrigin(origin)
	if err != nil {
		return ErrVerification
	}
	state := query.Get("state")
	_, hexErr := hex.DecodeString(state)
	if len(query["state"]) != 1 || len(state) != 64 || hexErr != nil || strings.ToLower(state) != state {
		return ErrVerification
	}
	steamID, nonce, assertion, err := parseAssertion(query, returnTo(origin, state), time.Now())
	if err != nil {
		return err
	}

	digest := sha256.Sum256([]byte(state))
	var pending bool
	err = s.pool.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM poketto_steam_attempts
			WHERE owner_id=$1 AND state_digest=$2 AND origin=$3 AND expires_at > statement_timestamp())
	`, ownerID, digest[:], origin).Scan(&pending)
	if err != nil {
		return failedOperation("check Steam link attempt", err)
	}
	if !pending {
		return ErrVerification
	}
	if err := s.provider.verify(ctx, assertion); err != nil {
		return err
	}

	return s.withOwner(ctx, ownerID, func(tx pgx.Tx) error {
		result, err := tx.Exec(ctx, `
			DELETE FROM poketto_steam_attempts
			WHERE owner_id=$1 AND state_digest=$2 AND origin=$3 AND expires_at > statement_timestamp()
		`, ownerID, digest[:], origin)
		if err != nil {
			return err
		}
		if result.RowsAffected() != 1 {
			return ErrVerification
		}
		if _, err := tx.Exec(ctx, `DELETE FROM poketto_steam_nonces WHERE expires_at <= statement_timestamp()`); err != nil {
			return err
		}
		nonceDigest := sha256.Sum256([]byte(nonce))
		if _, err := tx.Exec(ctx, `
			INSERT INTO poketto_steam_nonces (digest, expires_at) VALUES ($1, $2)
		`, nonceDigest[:], time.Now().Add(2*linkTTL)); err != nil {
			if uniqueViolation(err) {
				return ErrVerification
			}
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO poketto_steam_links (owner_id, link_id, steam_id, demo)
			VALUES ($1,$2,$3,false)
		`, ownerID, randomHex(), steamID)
		if uniqueViolation(err) {
			return ErrAlreadyLinked
		}
		return err
	})
}

func returnTo(origin, state string) string {
	return origin + callbackPath + "?" + url.Values{"state": {state}}.Encode()
}

func normalizeOrigin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		u.ForceQuery || (u.Path != "" && u.Path != "/") || u.RawPath != "" {
		return "", ErrInvalid
	}
	if u.Scheme != "https" && (u.Scheme != "http" ||
		u.Hostname() != "localhost" && !net.ParseIP(u.Hostname()).IsLoopback()) {
		return "", ErrInvalid
	}
	return u.Scheme + "://" + u.Host, nil
}

func parseAssertion(query url.Values, expected string, now time.Time) (string, string, url.Values, error) {
	assertion := make(url.Values)
	for key, values := range query {
		if strings.HasPrefix(key, "openid.") {
			if len(values) != 1 || !openidKey(key) || len(values[0]) > 4096 || !asciiOpenIDValue(values[0]) || len(assertion) >= 32 {
				return "", "", nil, ErrVerification
			}
			assertion[key] = values
		}
	}
	if assertion.Get("openid.ns") != openidNS || assertion.Get("openid.mode") != "id_res" ||
		assertion.Get("openid.op_endpoint") != openidEndpoint || assertion.Get("openid.return_to") != expected ||
		len(assertion.Get("openid.assoc_handle")) > 255 {
		return "", "", nil, ErrVerification
	}

	signature, err := base64.StdEncoding.Strict().DecodeString(assertion.Get("openid.sig"))
	if err != nil || len(signature) != 20 && len(signature) != 32 {
		return "", "", nil, ErrVerification
	}
	signed := make(map[string]bool)
	for _, key := range strings.Split(assertion.Get("openid.signed"), ",") {
		if !openidKey(key) || signed[key] || assertion.Get("openid."+key) == "" {
			return "", "", nil, ErrVerification
		}
		signed[key] = true
	}
	for _, key := range mustSign {
		if !signed[key] {
			return "", "", nil, ErrVerification
		}
	}

	// Steam publishes this namespace as authoritative for its SteamID
	// assertions. Pin the namespace and endpoint instead of fetching URLs
	// received in the callback for discovery.
	claimedID := assertion.Get("openid.claimed_id")
	id, found := strings.CutPrefix(claimedID, claimedPrefix)
	numericID, err := strconv.ParseUint(id, 10, 64)
	if !found || assertion.Get("openid.identity") != claimedID || err != nil ||
		len(id) != 17 || numericID>>56 != 1 || numericID>>52&15 != 1 || uint32(numericID) == 0 ||
		strconv.FormatUint(numericID, 10) != id {
		return "", "", nil, ErrVerification
	}

	nonce := assertion.Get("openid.response_nonce")
	const utcSecond = "2006-01-02T15:04:05Z"
	if len(nonce) < len(utcSecond) || len(nonce) > 255 {
		return "", "", nil, ErrVerification
	}
	when, err := time.Parse(utcSecond, nonce[:len(utcSecond)])
	if err != nil || when.Before(now.Add(-linkTTL)) || when.After(now.Add(linkTTL)) {
		return "", "", nil, ErrVerification
	}
	for i := range len(nonce) {
		if nonce[i] < 33 || nonce[i] > 126 {
			return "", "", nil, ErrVerification
		}
	}
	assertion.Set("openid.mode", "check_authentication")
	return id, nonce, assertion, nil
}

func openidKey(key string) bool {
	if len(key) == 0 || len(key) > 64 {
		return false
	}
	for i := range len(key) {
		b := key[i]
		if !(b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' || b >= '0' && b <= '9' ||
			b == '_' || b == '-' || b == '.') {
			return false
		}
	}
	return true
}

func asciiOpenIDValue(value string) bool {
	for i := range len(value) {
		if value[i] < 32 || value[i] > 126 {
			return false
		}
	}
	return true
}

func (p provider) verify(ctx context.Context, assertion url.Values) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, openidEndpoint, strings.NewReader(assertion.Encode()))
	if err != nil {
		return ErrVerification
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	body, status, err := p.request(ctx, req, 4096)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return ErrProvider
	}
	fields := make(map[string]string)
	for _, line := range strings.Split(strings.TrimRight(string(body), "\r\n"), "\n") {
		key, value, ok := strings.Cut(strings.TrimSuffix(line, "\r"), ":")
		if _, duplicate := fields[key]; !ok || duplicate {
			return ErrVerification
		}
		fields[key] = value
	}
	if fields["ns"] != openidNS || fields["is_valid"] != "true" {
		return ErrVerification
	}
	return nil
}
