package site

import (
	"bytes"
	"html"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/core607/poketto-go/internal/account"
	"github.com/core607/poketto-go/internal/notes"
)

func tempNoteStore(t *testing.T) *notes.Store {
	t.Helper()
	root := t.TempDir()
	// Git writes read-only loose objects; clear read-only bits before t.TempDir removes root on Windows.
	t.Cleanup(func() {
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				_ = os.Chmod(path, 0o700)
			} else {
				_ = os.Chmod(path, 0o600)
			}
			return nil
		})
	})
	store, err := notes.New(root)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestBuildPersonalAlbumGroupingAndOrdering(t *testing.T) {
	t1 := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 11, 14, 30, 0, 0, time.UTC)
	t3 := time.Date(2026, 12, 12, 18, 15, 0, 0, time.UTC)

	dShared := strings.Repeat("a", 64)
	dSecond := strings.Repeat("b", 64)
	dOld := strings.Repeat("c", 64)

	if empty := buildPersonalAlbum(nil); empty.PhotoCount != 0 || empty.NoteCount != 0 || empty.TotalNotes != 0 || len(empty.Photos) != 0 {
		t.Fatalf("empty album = %+v, want all zero", empty)
	}

	textOnly := buildPersonalAlbum([]notes.Note{
		{ID: strings.Repeat("1", 32), Title: "Text one", UpdatedAt: t1},
		{ID: strings.Repeat("2", 32), Title: "Text two", UpdatedAt: t2},
	})
	if textOnly.PhotoCount != 0 || textOnly.NoteCount != 0 || textOnly.TotalNotes != 2 {
		t.Fatalf("text-only album = %+v, want TotalNotes=2 and 0 photos", textOnly)
	}

	// Pass notes out of chronological order and include duplicates and invalid digests.
	input := []notes.Note{
		{
			ID:          strings.Repeat("1", 32),
			Title:       "Older note",
			UpdatedAt:   t1,
			Attachments: []string{dShared, dOld, "not-a-digest", strings.Repeat("A", 64)},
		},
		{
			ID:          strings.Repeat("3", 32),
			Title:       "   ",
			UpdatedAt:   t3,
			Attachments: []string{dSecond, dShared, dShared},
		},
		{
			ID:          strings.Repeat("2", 32),
			Title:       "No images",
			UpdatedAt:   t2,
			Attachments: nil,
		},
		{
			ID:          "",
			Title:       "Missing ID",
			UpdatedAt:   t3,
			Attachments: []string{strings.Repeat("d", 64)},
		},
	}

	got := buildPersonalAlbum(input)
	if got.PhotoCount != 3 || got.NoteCount != 2 || got.TotalNotes != 4 || got.SharedCount != 1 || got.RefCount != 4 {
		t.Fatalf("album summary = %+v, want PhotoCount=3 NoteCount=2 TotalNotes=4 SharedCount=1 RefCount=4", got)
	}

	wantOrder := []string{dSecond, dShared, dOld}
	gotOrder := make([]string, len(got.Photos))
	for i, p := range got.Photos {
		gotOrder[i] = p.Digest
	}
	if !reflect.DeepEqual(gotOrder, wantOrder) {
		t.Fatalf("photo order = %v, want %v", gotOrder, wantOrder)
	}

	shared := got.Photos[1]
	if shared.ShortID != dShared[:8] || !shared.UpdatedAt.Equal(t3) {
		t.Fatalf("shared photo metadata = %+v, want ShortID=%s UpdatedAt=%v", shared, dShared[:8], t3)
	}
	wantNotes := []albumNoteRef{
		{ID: strings.Repeat("3", 32), Title: "未命名笔记", UpdatedAt: t3},
		{ID: strings.Repeat("1", 32), Title: "Older note", UpdatedAt: t1},
	}
	if !reflect.DeepEqual(shared.Notes, wantNotes) {
		t.Fatalf("shared photo notes = %+v, want %+v", shared.Notes, wantNotes)
	}
}

func TestPersonalAlbumStoreLifecycle(t *testing.T) {
	store := tempNoteStore(t)
	ctx := t.Context()
	alice := strings.Repeat("1", 32)
	bob := strings.Repeat("2", 32)
	for _, id := range []string{alice, bob} {
		if err := store.Ensure(ctx, id); err != nil {
			t.Fatal(err)
		}
	}

	dShared := strings.Repeat("a", 64)
	dUnique := strings.Repeat("b", 64)
	dBob := strings.Repeat("c", 64)

	note1, err := store.Save(ctx, alice, notes.Note{
		Title:       "First photo note",
		Attachments: []string{dShared, dUnique},
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	note2, err := store.Save(ctx, alice, notes.Note{
		Title:       "Second photo note",
		Attachments: []string{dShared},
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Save(ctx, bob, notes.Note{
		Title:       "Bob private photo",
		Attachments: []string{dBob},
	}, ""); err != nil {
		t.Fatal(err)
	}

	list, err := store.List(ctx, alice)
	if err != nil {
		t.Fatal(err)
	}
	album := buildPersonalAlbum(list)
	if album.PhotoCount != 2 || album.SharedCount != 1 || album.NoteCount != 2 {
		t.Fatalf("alice album = %+v, want PhotoCount=2 SharedCount=1 NoteCount=2", album)
	}
	for _, photo := range album.Photos {
		if photo.Digest == dBob {
			t.Fatal("alice album leaked bob's attachment")
		}
		if photo.Digest == dShared {
			if len(photo.Notes) != 2 || photo.Notes[0].ID != note2.ID || photo.Notes[1].ID != note1.ID {
				t.Fatalf("shared digest notes = %+v, want [%s, %s]", photo.Notes, note2.ID, note1.ID)
			}
		}
	}

	// Removing dShared from note2 leaves it linked only to note1.
	edited2 := note2
	edited2.Attachments = nil
	if _, err := store.Save(ctx, alice, edited2, "remove shared photo"); err != nil {
		t.Fatal(err)
	}
	list, err = store.List(ctx, alice)
	if err != nil {
		t.Fatal(err)
	}
	album = buildPersonalAlbum(list)
	if album.PhotoCount != 2 || album.SharedCount != 0 || album.NoteCount != 1 {
		t.Fatalf("after removing from note2: %+v, want PhotoCount=2 SharedCount=0 NoteCount=1", album)
	}

	// Removing both images from note1 hides them from the current album while preserving history.
	edited1 := note1
	edited1.Attachments = nil
	if _, err := store.Save(ctx, alice, edited1, "clear note1 images"); err != nil {
		t.Fatal(err)
	}
	list, err = store.List(ctx, alice)
	if err != nil {
		t.Fatal(err)
	}
	album = buildPersonalAlbum(list)
	if album.PhotoCount != 0 || album.TotalNotes != 2 {
		t.Fatalf("after removing all current attachments: %+v, want PhotoCount=0 TotalNotes=2", album)
	}
	historical, err := store.Get(ctx, alice, note1.ID, note1.Revision)
	if err != nil || !reflect.DeepEqual(historical.Attachments, []string{dShared, dUnique}) {
		t.Fatalf("historical revision lost attachments: %+v, %v", historical, err)
	}

	// Restoring the earlier revision brings the photos back into the current album.
	current1, err := store.Get(ctx, alice, note1.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Restore(ctx, alice, note1.ID, note1.Revision, current1.Revision); err != nil {
		t.Fatal(err)
	}
	list, err = store.List(ctx, alice)
	if err != nil {
		t.Fatal(err)
	}
	album = buildPersonalAlbum(list)
	if album.PhotoCount != 2 || album.NoteCount != 1 {
		t.Fatalf("after restore: %+v, want PhotoCount=2 NoteCount=1", album)
	}
}

func TestRegisterPersonalRoute(t *testing.T) {
	s := &site{}
	mux := http.NewServeMux()
	s.registerPersonal(mux)

	_, pattern := mux.Handler(httptest.NewRequest(http.MethodGet, "/album", nil))
	if pattern != "GET /album" {
		t.Fatalf("GET /album matched pattern %q, want %q", pattern, "GET /album")
	}
	_, postPattern := mux.Handler(httptest.NewRequest(http.MethodPost, "/album", nil))
	if postPattern == "GET /album" || postPattern == "POST /album" {
		t.Fatalf("POST /album unexpectedly matched %q", postPattern)
	}
}

func TestPersonalTemplateRenderingAndCSP(t *testing.T) {
	tmpl := template.Must(template.New("page.html").Funcs(template.FuncMap{
		"number": func(total, index int) int { return total - index },
		"date":   func(t time.Time) string { return t.Local().Format("2006年1月2日") },
		"stamp":  func(t time.Time) string { return t.Local().Format("2006年1月2日 15:04") },
	}).ParseFS(views, "views/page.html", "views/personal.html"))

	t.Run("empty state with no notes", func(t *testing.T) {
		var buf bytes.Buffer
		p := page{
			Page:     "personal",
			Username: "Alice",
			CSRF:     "csrf-empty-token",
			Personal: buildPersonalAlbum(nil),
		}
		if err := tmpl.ExecuteTemplate(&buf, "personal", p); err != nil {
			t.Fatalf("render empty personal template: %v", err)
		}
		body := buf.String()
		for _, want := range []string{
			"把第一张照片夹进册页",
			`action="/save"`,
			`enctype="multipart/form-data"`,
			`name="csrf" value="csrf-empty-token"`,
			`name="title"`,
			`name="images"`,
			`multiple`,
			`name="body"`,
			"私人照片笔记",
			"旧版本中的记录与原图仍会完整保留",
		} {
			if !strings.Contains(body, want) {
				t.Fatalf("empty album template omitted %q", want)
			}
		}
		assertNoScriptsOrInlineStyles(t, body)
	})

	t.Run("empty state with existing text notes", func(t *testing.T) {
		var buf bytes.Buffer
		p := page{
			Page:     "personal",
			Username: "Alice",
			CSRF:     "csrf-text-only",
			Personal: buildPersonalAlbum([]notes.Note{{ID: strings.Repeat("1", 32), Title: "Diary"}}),
		}
		if err := tmpl.ExecuteTemplate(&buf, "personal", p); err != nil {
			t.Fatalf("render text-only empty personal template: %v", err)
		}
		body := buf.String()
		if !strings.Contains(body, "当前笔记里还没有附图") || !strings.Contains(body, "去全部笔记加图") {
			t.Fatalf("expected existing-notes empty state guidance")
		}
		assertNoScriptsOrInlineStyles(t, body)
	})

	t.Run("grouped photos with links, enlarge and escaping", func(t *testing.T) {
		dShared := strings.Repeat("e", 64)
		unsafeTitle := `<script>alert("xss")</script> & 秋游`
		otherTitle := "窗边记事"
		album := buildPersonalAlbum([]notes.Note{
			{
				ID:          strings.Repeat("1", 32),
				Title:       unsafeTitle,
				UpdatedAt:   time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC),
				Attachments: []string{dShared},
			},
			{
				ID:          strings.Repeat("2", 32),
				Title:       otherTitle,
				UpdatedAt:   time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC),
				Attachments: []string{dShared},
			},
		})
		var buf bytes.Buffer
		p := page{
			Page:     "personal",
			Username: "Alice",
			CSRF:     "csrf-populated",
			Personal: album,
		}
		if err := tmpl.ExecuteTemplate(&buf, "personal", p); err != nil {
			t.Fatalf("render populated personal template: %v", err)
		}
		body := buf.String()
		if count := strings.Count(body, `id="card-`+dShared+`"`); count != 1 {
			t.Fatalf("expected grouped digest to render exactly 1 card, got %d", count)
		}
		for _, want := range []string{
			"2 篇共用",
			`/notes/` + strings.Repeat("1", 32),
			`/notes/` + strings.Repeat("2", 32),
			html.EscapeString(unsafeTitle),
			otherTitle,
			`href="#photo-` + dShared + `"`,
			`id="photo-` + dShared + `"`,
			`href="/media/` + dShared + `"`,
			`src="/media/` + dShared + `"`,
			`name="csrf" value="csrf-populated"`,
		} {
			if !strings.Contains(body, want) {
				t.Fatalf("populated album template omitted %q", want)
			}
		}
		if strings.Contains(body, unsafeTitle) {
			t.Fatal("populated album template rendered unescaped note title")
		}
		assertNoScriptsOrInlineStyles(t, body)
	})
}

func TestPersonalAlbumHandler(t *testing.T) {
	store := tempNoteStore(t)
	ctx := t.Context()
	alice := strings.Repeat("a", 32)
	if err := store.Ensure(ctx, alice); err != nil {
		t.Fatal(err)
	}
	digest := strings.Repeat("f", 64)
	n1, err := store.Save(ctx, alice, notes.Note{Title: "Morning light", Attachments: []string{digest}}, "")
	if err != nil {
		t.Fatal(err)
	}
	n2, err := store.Save(ctx, alice, notes.Note{Title: "Evening walk", Attachments: []string{digest}}, "")
	if err != nil {
		t.Fatal(err)
	}

	s := &site{notes: store}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/album", nil)
	s.album(rec, req, account.User{ID: alice, Username: "Alice"}, page{Username: "Alice", CSRF: "handler-csrf"})

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /album status = %d, want %d", rec.Code, http.StatusOK)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("Content-Type = %q, want text/html", ct)
	}
	body := rec.Body.String()
	for _, want := range []string{"/media/" + digest, "/notes/" + n1.ID, "/notes/" + n2.ID, "handler-csrf"} {
		if !strings.Contains(body, want) {
			t.Fatalf("handler output omitted %q", want)
		}
	}

	// Missing account storage returns 500 without panicking.
	errRec := httptest.NewRecorder()
	s.album(errRec, req, account.User{ID: strings.Repeat("9", 32), Username: "Ghost"}, page{})
	if errRec.Code != http.StatusInternalServerError {
		t.Fatalf("missing repo status = %d, want %d", errRec.Code, http.StatusInternalServerError)
	}
}

func TestPersonalCSSScopedAndSelfContained(t *testing.T) {
	raw, err := fs.ReadFile(views, "views/personal.css")
	if err != nil {
		t.Fatalf("read views/personal.css: %v", err)
	}
	css := string(raw)
	if !strings.Contains(css, ".personal-album") {
		t.Fatal("personal.css must be scoped under .personal-album")
	}
	for _, forbidden := range []string{"http://", "https://", "@import"} {
		if strings.Contains(strings.ToLower(css), forbidden) {
			t.Fatalf("personal.css contains external reference %q", forbidden)
		}
	}
}

func assertNoScriptsOrInlineStyles(t *testing.T, body string) {
	t.Helper()
	lower := strings.ToLower(body)
	if strings.Contains(lower, "<script") {
		t.Fatal("personal template must not contain <script>")
	}
	if strings.Contains(lower, " style=") {
		t.Fatal("personal template must not use inline style attributes")
	}
}
