package account

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/core607/poketto-go/internal/testdb"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestInputValidation(t *testing.T) {
	cases := []struct {
		name     string
		username string
		password string
		valid    bool
	}{
		{"minimum lengths", "A_b", strings.Repeat("p", 10), true},
		{"maximum lengths", strings.Repeat("-", 32), strings.Repeat("p", 128), true},
		{"short username", "ab", strings.Repeat("p", 10), false},
		{"long username", strings.Repeat("a", 33), strings.Repeat("p", 10), false},
		{"whitespace", "abc ", strings.Repeat("p", 10), false},
		{"non-ASCII username", "a你b", strings.Repeat("p", 10), false},
		{"short password", "a-b", strings.Repeat("p", 9), false},
		{"long password", "a-b", strings.Repeat("p", 129), false},
		{"password measured in bytes", "a-b", strings.Repeat("你", 4), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := validCredentials(tc.username, tc.password); got != tc.valid {
				t.Fatalf("validCredentials returned %t, want %t", got, tc.valid)
			}
		})
	}
}

func TestUpgradeAccountBotFlag(t *testing.T) {
	ctx, pool := testdb.Open(t)
	store, err := New(ctx, pool, nil)
	requireDBOK(t, "initialize accounts", err)
	user, token, err := store.Register(ctx, "Alice", "a-long-password")
	requireDBOK(t, "register Alice", err)
	_, err = pool.Exec(ctx, "ALTER TABLE poketto_users DROP COLUMN is_bot")
	requireDBOK(t, "restore the old account schema", err)

	store, err = New(ctx, pool, nil)
	requireDBOK(t, "upgrade existing accounts", err)
	owner, err := store.Session(ctx, token)
	requireDBOK(t, "resolve pre-upgrade session", err)
	if owner != user || owner.IsBot {
		t.Fatal("upgrade changed the existing account")
	}
	_, err = pool.Exec(ctx, "UPDATE poketto_users SET is_bot=true WHERE id=$1", user.ID)
	requireDBOK(t, "mark account", err)
	store, err = New(ctx, pool, nil)
	requireDBOK(t, "restart with a marked account", err)
	owner, err = store.Session(ctx, token)
	requireDBOK(t, "resolve existing session", err)
	loggedIn, _, err := store.Login(ctx, user.Username, "a-long-password")
	requireDBOK(t, "log in again", err)
	if !owner.IsBot || loggedIn != owner {
		t.Fatal("existing session and login must reflect the current bot flag")
	}
}

func TestAccountSessionLifecycle(t *testing.T) {
	ctx, pool := testdb.Open(t)
	store, err := New(ctx, pool, nil)
	requireDBOK(t, "initialize accounts", err)
	// Repeated initialization must work with live rows.
	alice, firstToken, err := store.Register(ctx, "Alice-I_3", "long-password-漢字")
	requireDBOK(t, "register Alice", err)
	store, err = New(ctx, pool, nil)
	requireDBOK(t, "initialize accounts again", err)

	bob, bobToken, err := store.Register(ctx, "Bob", "long-password-漢字")
	requireDBOK(t, "register Bob", err)
	requireHex(t, alice.ID, 16)
	requireHex(t, firstToken, 32)
	if alice.Username != "Alice-I_3" || alice.ID == bob.ID || firstToken == bobToken {
		t.Fatal("registration did not preserve the username and isolate account credentials")
	}

	var aliceSalt, aliceHash, bobSalt, bobHash []byte
	err = pool.QueryRow(ctx, `SELECT password_salt, password_hash FROM poketto_users WHERE id = $1`, alice.ID).
		Scan(&aliceSalt, &aliceHash)
	requireDBOK(t, "inspect Alice's verifier", err)
	err = pool.QueryRow(ctx, `SELECT password_salt, password_hash FROM poketto_users WHERE id = $1`, bob.ID).
		Scan(&bobSalt, &bobHash)
	requireDBOK(t, "inspect Bob's verifier", err)
	if len(aliceSalt) != 16 || len(aliceHash) != 32 || bytes.Equal(aliceSalt, bobSalt) || bytes.Equal(aliceHash, bobHash) {
		t.Fatal("stored verifiers must have independent salts and derived hashes")
	}

	firstDigest := sha256.Sum256([]byte(firstToken))
	var ownerID string
	var expirySet bool
	err = pool.QueryRow(ctx, `
		SELECT user_id,
			expires_at > statement_timestamp() + interval '6 days' AND
			expires_at <= statement_timestamp() + interval '7 days'
		FROM poketto_sessions WHERE token_digest = $1
	`, firstDigest[:]).Scan(&ownerID, &expirySet)
	requireDBOK(t, "look up the stored digest", err)
	if ownerID != alice.ID || !expirySet {
		t.Fatal("session row has an incorrect owner or expiry")
	}

	if _, _, err := store.Login(ctx, "alice-i_3", "wrong-password"); !errors.Is(err, ErrCredentials) {
		t.Fatalf("wrong password returned %T, want ErrCredentials", err)
	}
	if _, _, err := store.Login(ctx, "unknown", "wrong-password"); !errors.Is(err, ErrCredentials) {
		t.Fatalf("unknown username returned %T, want ErrCredentials", err)
	}
	loggedIn, secondToken, err := store.Login(ctx, "ALICE-I_3", "long-password-漢字")
	requireDBOK(t, "log in with a different spelling", err)
	if loggedIn != alice || secondToken == firstToken {
		t.Fatal("login changed the user or reused the earlier session")
	}

	requireSessionUser(t, ctx, store, secondToken, alice)
	requireSessionUser(t, ctx, store, bobToken, bob)
	requireDBOK(t, "log out", store.Logout(ctx, secondToken))
	requireDBOK(t, "repeat logout", store.Logout(ctx, secondToken))
	if _, err := store.Session(ctx, secondToken); !errors.Is(err, ErrSession) {
		t.Fatalf("revoked session returned %T, want ErrSession", err)
	}
	if _, err := store.Session(ctx, "A"+firstToken[1:]); !errors.Is(err, ErrSession) {
		t.Fatalf("noncanonical session returned %T, want ErrSession", err)
	}
	requireSessionUser(t, ctx, store, firstToken, alice)
	requireSessionUser(t, ctx, store, bobToken, bob)

	_, err = pool.Exec(ctx, `
		UPDATE poketto_sessions SET expires_at = statement_timestamp() WHERE token_digest = $1
	`, firstDigest[:])
	requireDBOK(t, "expire the initial session", err)
	if _, err := store.Session(ctx, firstToken); !errors.Is(err, ErrSession) {
		t.Fatalf("expired session returned %T, want ErrSession", err)
	}
	_, freshToken, err := store.Login(ctx, "alice-i_3", "long-password-漢字")
	requireDBOK(t, "log in after expiry", err)
	requireSessionUser(t, ctx, store, freshToken, alice)
	var expiredRowExists bool
	err = pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM poketto_sessions WHERE token_digest = $1)`, firstDigest[:]).
		Scan(&expiredRowExists)
	requireDBOK(t, "check session cleanup", err)
	if expiredRowExists {
		t.Fatal("login did not remove the account's expired session")
	}
}

func TestRegistrationRollsBackOnProvisioningFailure(t *testing.T) {
	ctx, pool := testdb.Open(t)
	provisionErr := errors.New("storage unavailable")
	var failedID string
	store, err := New(ctx, pool, func(_ context.Context, userID string) error {
		if failedID == "" {
			failedID = userID
			return provisionErr
		}
		return nil
	})
	requireDBOK(t, "initialize accounts", err)

	user, token, err := store.Register(ctx, "retry_me", "a-long-password")
	if !errors.Is(err, provisionErr) || user != (User{}) || token != "" {
		t.Fatal("failed provisioning returned an account or lost its error")
	}
	var anyAccount, anySession bool
	err = pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM poketto_users), EXISTS (SELECT 1 FROM poketto_sessions)
	`).Scan(&anyAccount, &anySession)
	requireDBOK(t, "check the rolled-back registration", err)
	if anyAccount || anySession {
		t.Fatal("failed provisioning left account or session rows")
	}
	user, token, err = store.Register(ctx, "retry_me", "a-long-password")
	requireDBOK(t, "retry registration", err)
	if user.ID == failedID {
		t.Fatal("retry reused the interrupted registration ID")
	}
	requireSessionUser(t, ctx, store, token, user)
}

func TestConcurrentRegistrationWaitsForProvisioning(t *testing.T) {
	ctx, pool := testdb.Open(t)
	started := make(chan string, 2)
	gate := make(chan struct{})
	release := sync.OnceFunc(func() { close(gate) })
	defer release()

	store, err := New(ctx, pool, func(ctx context.Context, userID string) error {
		started <- userID
		select {
		case <-gate:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	requireDBOK(t, "initialize accounts", err)

	type result struct {
		user  User
		token string
		err   error
	}
	register := func(username string) <-chan result {
		done := make(chan result, 1)
		go func() {
			user, token, err := store.Register(ctx, username, "a-long-password")
			done <- result{user, token, err}
		}()
		return done
	}

	first := register("Owner")
	var provisionedID string
	select {
	case provisionedID = <-started:
	case unexpected := <-first:
		requireDBOK(t, "reserve the username", unexpected.err)
		t.Fatal("registration finished before provisioning")
	case <-ctx.Done():
		t.Fatal("timed out waiting for provisioning")
	}
	duplicate := register("oWNER")
	if _, _, err := store.Login(ctx, "owner", "a-long-password"); !errors.Is(err, ErrCredentials) {
		t.Fatalf("unfinished account returned %T, want ErrCredentials", err)
	}
	release()

	created, taken := <-first, <-duplicate
	requireDBOK(t, "finish the first registration", created.err)
	if created.user.ID != provisionedID {
		t.Fatal("registration published a different ID from the provisioned one")
	}
	if !errors.Is(taken.err, ErrTaken) || taken.user != (User{}) || taken.token != "" {
		t.Fatal("duplicate registration did not return ErrTaken")
	}
	if len(started) != 0 {
		t.Fatal("duplicate registration provisioned another account")
	}
	requireSessionUser(t, ctx, store, created.token, created.user)
}

func requireDBOK(t *testing.T, operation string, err error) {
	t.Helper()
	if err == nil {
		return
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		t.Fatalf("%s failed: SQLSTATE %s (%s)", operation, pgErr.Code, pgErr.Message)
	}
	t.Fatalf("%s failed: %T", operation, err)
}

func requireSessionUser(t *testing.T, ctx context.Context, store *Store, token string, want User) {
	t.Helper()
	got, err := store.Session(ctx, token)
	requireDBOK(t, "resolve session", err)
	if got != want {
		t.Fatal("session resolved to the wrong user")
	}
}

func requireHex(t *testing.T, value string, wantBytes int) {
	t.Helper()
	if len(value) != wantBytes*2 || value != strings.ToLower(value) {
		t.Fatal("identifier is not fixed-width lowercase hex")
	}
	if _, err := hex.DecodeString(value); err != nil {
		t.Fatal("identifier is not hex")
	}
}
