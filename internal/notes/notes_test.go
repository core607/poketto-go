package notes

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const (
	alice = "11111111111111111111111111111111"
	bob   = "22222222222222222222222222222222"
)

func openTestStore(t *testing.T) (*Store, string) {
	t.Helper()
	root := t.TempDir()
	store, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	return store, root
}

func saveTestNote(t *testing.T, store *Store, account string, note Note, message string) Note {
	t.Helper()
	if err := store.Ensure(t.Context(), account); err != nil {
		t.Fatal(err)
	}
	saved, err := store.Save(t.Context(), account, note, message)
	if err != nil {
		t.Fatal(err)
	}
	return saved
}

func TestVersionsAndAccountIsolation(t *testing.T) {
	store, root := openTestStore(t)
	ctx := t.Context()
	if err := store.Ensure(ctx, alice); err != nil {
		t.Fatal(err)
	}
	initial, err := store.List(ctx, alice)
	if err != nil || len(initial) != 0 {
		t.Fatalf("initial List() = %+v, %v", initial, err)
	}
	if err := store.Ensure(ctx, alice); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "users", alice, "home.git", "HEAD")); err != nil {
		t.Fatal(err)
	}
	body := "# Private note\n\n---\n\n한국어\r\nLine with no final newline"
	digest := strings.Repeat("a", 64)
	original := saveTestNote(t, store, alice, Note{Title: "First", Body: body, Attachments: []string{digest}}, "Start writing")
	another := saveTestNote(t, store, alice, Note{Title: "Another", Body: "Another note"}, "")
	foreign := saveTestNote(t, store, bob, Note{Title: "Bob's note", Body: "Foreign body"}, "")
	if !isHex(original.ID, idLength) || !isHex(original.Revision, revisionLength) || original.UpdatedAt.IsZero() {
		t.Fatalf("invalid note identity: %+v", original)
	}
	originalEdited := original
	originalEdited.Title = "Renamed"
	originalEdited.Body = "Updated"
	originalEdited.Attachments = nil
	edited := saveTestNote(t, store, alice, originalEdited, "-revised")
	if edited.Revision == original.Revision || edited.ID != original.ID {
		t.Fatalf("edited identity: %+v", edited)
	}

	list, err := store.List(ctx, alice)
	if err != nil || len(list) != 2 {
		t.Fatalf("List() = %+v, %v", list, err)
	}
	if historical, err := store.Get(ctx, alice, original.ID, original.Revision); err != nil || !reflect.DeepEqual(historical, original) {
		t.Fatalf("historical Get() = %+v, %v, want %+v", historical, err, original)
	}
	if latest, err := store.Get(ctx, alice, original.ID, ""); err != nil || !reflect.DeepEqual(latest, edited) {
		t.Fatalf("Get() = %+v, %v, want %+v", latest, err, edited)
	}

	for _, access := range []struct{ account, id, revision string }{
		{alice, original.ID, another.Revision},
		{alice, original.ID, foreign.Revision},
		{alice, foreign.ID, ""},
		{bob, original.ID, original.Revision},
	} {
		if got, err := store.Get(ctx, access.account, access.id, access.revision); !errors.Is(err, ErrNotFound) {
			t.Errorf("Get(%+v) = %+v, %v, want ErrNotFound", access, got, err)
		}
	}
	if _, err := store.History(ctx, bob, original.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("foreign History() = %v, want ErrNotFound", err)
	}
	if _, err := store.Save(ctx, alice, originalEdited, "Stale edit"); !errors.Is(err, ErrConflict) {
		t.Errorf("stale Save() error = %v, want ErrConflict", err)
	}
	if _, err := store.Restore(ctx, alice, original.ID, original.Revision, original.Revision); !errors.Is(err, ErrConflict) {
		t.Errorf("stale Restore() error = %v, want ErrConflict", err)
	}
	if _, err := store.Restore(ctx, alice, original.ID, foreign.Revision, edited.Revision); !errors.Is(err, ErrNotFound) {
		t.Errorf("foreign Restore() error = %v, want ErrNotFound", err)
	}

	restored, err := store.Restore(ctx, alice, original.ID, original.Revision, edited.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if restored.ID != original.ID || restored.Body != original.Body || restored.Title != original.Title ||
		!reflect.DeepEqual(restored.Attachments, original.Attachments) ||
		restored.Revision == edited.Revision || restored.Revision == original.Revision {
		t.Fatalf("Restore() = %+v, want original content as a new revision", restored)
	}
	restoredAgain, err := store.Restore(ctx, alice, original.ID, restored.Revision, restored.Revision)
	if err != nil || restoredAgain.Revision == restored.Revision {
		t.Fatalf("restoring current content = %+v, %v, want new revision", restoredAgain, err)
	}
	history, err := store.History(ctx, alice, original.ID)
	if err != nil {
		t.Fatal(err)
	}
	wantHistory := []Version{
		{restoredAgain.Revision, "恢复历史版本", restoredAgain.UpdatedAt},
		{restored.Revision, "恢复历史版本", restored.UpdatedAt},
		{edited.Revision, "-revised", edited.UpdatedAt},
		{original.Revision, "Start writing", original.UpdatedAt},
	}
	if !reflect.DeepEqual(history, wantHistory) {
		t.Fatalf("History() = %+v, want %+v", history, wantHistory)
	}

	reopened, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	if actual, err := reopened.Get(ctx, alice, original.ID, ""); err != nil || !reflect.DeepEqual(actual, restoredAgain) {
		t.Fatalf("reopened Get() = %+v, %v, want %+v", actual, err, restoredAgain)
	}
}

func TestOptimisticConcurrencyAcrossStoreInstances(t *testing.T) {
	first, root := openTestStore(t)
	if err := first.Ensure(t.Context(), alice); err != nil {
		t.Fatal(err)
	}
	second, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	saveBoth := func(a, b Note) [2]error {
		t.Helper()
		start := make(chan struct{})
		finished := make(chan error, 2)
		go func() {
			<-start
			_, err := first.Save(t.Context(), alice, a, "Writer one")
			finished <- err
		}()
		go func() {
			<-start
			_, err := second.Save(t.Context(), alice, b, "Writer two")
			finished <- err
		}()
		close(start)
		return [2]error{<-finished, <-finished}
	}

	for _, err := range saveBoth(Note{Title: "One"}, Note{Title: "Two"}) {
		if err != nil {
			t.Fatal(err)
		}
	}
	list, err := first.List(t.Context(), alice)
	if err != nil || len(list) != 2 {
		t.Fatalf("concurrent creates List() = %+v, %v", list, err)
	}

	left, right := list[0], list[1]
	left.Body, right.Body = "Edited left", "Edited right"
	for _, err := range saveBoth(left, right) {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range []Note{left, right} {
		actual, err := first.Get(t.Context(), alice, want.ID, "")
		if err != nil || actual.Body != want.Body || actual.Revision == want.Revision {
			t.Fatalf("concurrent editing Get(%s) = %+v, %v", want.ID, actual, err)
		}
	}
	latest, err := first.Get(t.Context(), alice, left.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	a, b := latest, latest
	a.Body, b.Body = "Competing A", "Competing B"
	successes, conflicts := 0, 0
	for _, err := range saveBoth(a, b) {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, ErrConflict):
			conflicts++
		default:
			t.Fatalf("simultaneous update failed unexpectedly: %v", err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("simultaneous updates had %d successes and %d conflicts", successes, conflicts)
	}
}

func TestInputValidation(t *testing.T) {
	store, root := openTestStore(t)
	ctx := t.Context()
	digest := strings.Repeat("e", 64)
	for _, tc := range []struct {
		name    string
		note    Note
		message string
	}{
		{"invalid id", Note{ID: "../note", Title: "Note"}, ""},
		{"missing expected revision", Note{ID: alice, Title: "Note"}, ""},
		{"revision for create", Note{Title: "Note", Revision: strings.Repeat("d", 40)}, ""},
		{"blank title", Note{Title: " \t "}, ""},
		{"long title", Note{Title: strings.Repeat("界", 201)}, ""},
		{"invalid UTF-8", Note{Title: "Note", Body: "\xff"}, ""},
		{"long body", Note{Title: "Note", Body: strings.Repeat("a", MaxBodyBytes+1)}, ""},
		{"duplicate digest", Note{Title: "Note", Attachments: []string{digest, digest}}, ""},
		{"uppercase digest", Note{Title: "Note", Attachments: []string{strings.ToUpper(digest)}}, ""},
		{"non-digest", Note{Title: "Note", Attachments: []string{"../" + digest}}, ""},
		{"too many", Note{Title: "Note", Attachments: make([]string, 9)}, ""},
		{"long message", Note{Title: "Note"}, strings.Repeat("界", 201)},
		{"multiline message", Note{Title: "Note"}, "Title\nCo-authored-by: another"},
		{"line separator", Note{Title: "Note"}, "Title\u2028Another line"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := store.Save(ctx, alice, tc.note, tc.message); !errors.Is(err, ErrInvalid) {
				t.Fatalf("Save() error = %v, want ErrInvalid", err)
			}
		})
	}
	if err := store.Ensure(ctx, "../outside"); !errors.Is(err, ErrInvalid) {
		t.Errorf("Ensure() error = %v, want ErrInvalid", err)
	}
	if _, err := store.Get(ctx, alice, strings.Repeat("f", 32), "HEAD~1"); !errors.Is(err, ErrInvalid) {
		t.Errorf("Get() error = %v, want ErrInvalid", err)
	}
	if _, err := store.History(ctx, "../outside", strings.Repeat("f", 32)); !errors.Is(err, ErrInvalid) {
		t.Errorf("History() error = %v, want ErrInvalid", err)
	}
	if _, err := store.Restore(ctx, alice, "../outside", strings.Repeat("a", 40), strings.Repeat("a", 40)); !errors.Is(err, ErrInvalid) {
		t.Errorf("Restore() error = %v, want ErrInvalid", err)
	}
	if _, err := os.Stat(filepath.Join(root, "users", alice)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("invalid inputs created an account directory: %v", err)
	}

	title := strings.Repeat("界", 200)
	body := strings.Repeat("x", MaxBodyBytes)
	valid := saveTestNote(t, store, alice, Note{Title: title, Body: body}, strings.Repeat("界", 200))
	if actual, err := store.Get(ctx, alice, valid.ID, ""); err != nil || actual.Title != title || actual.Body != body {
		t.Fatalf("boundary values failed: title %d bytes, body %d bytes, err %v", len(actual.Title), len(actual.Body), err)
	}
	attachment := strings.Repeat("f", 64)
	small := saveTestNote(t, store, alice, Note{Title: "Smaller note", Body: "Visible in Get", Attachments: []string{attachment}}, "")
	list, err := store.List(ctx, alice)
	if err != nil || len(list) != 2 {
		t.Fatalf("List() has %d notes, error %v", len(list), err)
	}
	if list[0].ID != small.ID {
		t.Errorf("newest note in List() = %s, want %s", list[0].ID, small.ID)
	}
	want := map[string]Note{valid.ID: valid, small.ID: small}
	for _, summary := range list {
		match := want[summary.ID]
		match.Body = ""
		if !reflect.DeepEqual(summary, match) {
			t.Errorf("incomplete summary for %s: title %d bytes, body %d bytes, attachments %v", summary.ID, len(summary.Title), len(summary.Body), summary.Attachments)
		}
	}
}

func TestGitIgnoresAmbientConfigAndHooks(t *testing.T) {
	store, root := openTestStore(t)
	ctx := t.Context()
	foreign := saveTestNote(t, store, bob, Note{Title: "Foreign"}, "")
	foreignHome := filepath.Join(root, "users", bob, "home.git")
	config := filepath.Join(root, "host-config")
	if err := os.WriteFile(config, []byte("[init]\n\tdefaultObjectFormat = sha256\n[core]\n\tbare = false\n[user]\n\tname = Ambient user\n"), 0600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("GIT_DIR", foreignHome)
	t.Setenv("GIT_COMMON_DIR", foreignHome)
	t.Setenv("GIT_OBJECT_DIRECTORY", filepath.Join(foreignHome, "objects"))
	t.Setenv("GIT_ALTERNATE_OBJECT_DIRECTORIES", filepath.Join(foreignHome, "objects"))
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "commit.gpgSign")
	t.Setenv("GIT_CONFIG_VALUE_0", "true")
	t.Setenv("GIT_AUTHOR_NAME", "Ambient user")
	t.Setenv("GIT_AUTHOR_EMAIL", "person@example.com")

	if err := store.Ensure(ctx, alice); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "users", alice, "home.git")
	hooks := filepath.Join(home, "hooks")
	if err := os.MkdirAll(hooks, 0700); err != nil {
		t.Fatal(err)
	}
	hook := filepath.Join(hooks, "reference-transaction")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	// A local promisor remote must never make a revision available to this account.
	for key, value := range map[string]string{"remote.origin.url": foreignHome, "remote.origin.promisor": "true"} {
		if _, err := store.run(ctx, home, nil, "config", key, value); err != nil {
			t.Fatal(err)
		}
	}

	own := saveTestNote(t, store, alice, Note{Title: "Own"}, "")
	if _, err := store.Get(ctx, alice, own.ID, foreign.Revision); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign revision Get() error = %v, want ErrNotFound", err)
	}
	raw, err := store.run(ctx, home, nil, "cat-file", "commit", own.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "author Poketto <notes@poketto.invalid>") ||
		!strings.Contains(string(raw), "committer Poketto <notes@poketto.invalid>") ||
		strings.Contains(string(raw), "Ambient user") {
		t.Fatalf("unexpected Git attribution:\n%s", raw)
	}
	foreignList, err := store.List(ctx, bob)
	if err != nil || len(foreignList) != 1 || foreignList[0].ID != foreign.ID {
		t.Fatalf("ambient repository was affected: %+v, %v", foreignList, err)
	}
}

func TestCancelledSave(t *testing.T) {
	store, root := openTestStore(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := store.Save(ctx, alice, Note{Title: "do not save"}, ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("Save() error = %v, want context.Canceled", err)
	}
	if _, err := os.Stat(filepath.Join(root, "users", alice)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cancelled Save created an account directory: %v", err)
	}
}

func TestMissingStorageNeverStartsAnotherHistory(t *testing.T) {
	store, root := openTestStore(t)
	saveTestNote(t, store, alice, Note{Title: "Keep my history"}, "")
	home := filepath.Join(root, "users", alice, "home.git")
	if err := os.Rename(home, home+".offline"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.List(t.Context(), alice); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing history appeared empty: %v", err)
	}
	if _, err := store.Save(t.Context(), alice, Note{Title: "New note"}, ""); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected save with missing storage: %v", err)
	}
	if _, err := os.Lstat(home); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("save recreated an offline repository: %v", err)
	}
}

func TestAmbiguousPublicationChecksReachableHistory(t *testing.T) {
	store, root := openTestStore(t)
	first := saveTestNote(t, store, alice, Note{Title: "First"}, "")
	saveTestNote(t, store, alice, Note{Title: "Second"}, "")
	home := filepath.Join(root, "users", alice, "home.git")
	expired, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	if err := store.publish(expired, home, "", first.Revision); err != nil {
		t.Fatalf("missed an already published revision: %v", err)
	}
	if err := store.publish(expired, home, "", strings.Repeat("b", 40)); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("unknown publication: %v", err)
	}
}
