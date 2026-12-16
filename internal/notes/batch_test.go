package notes

import (
	"errors"
	"testing"
)

func TestAtomicSelection(t *testing.T) {
	ctx := t.Context()
	s, _ := openTestStore(t)
	a := saveTestNote(t, s, alice, Note{Title: "a", Body: "before"}, "")
	keep := saveTestNote(t, s, alice, Note{Title: "keep"}, "")
	batch := []Note{a, {Title: "b", Body: "second"}}
	batch[0].Body = "after"
	result, err := s.SaveBatch(ctx, alice, batch, "two notes", nil)
	if err != nil || len(result) != 2 || result[0].Revision != result[1].Revision || result[0].ID != a.ID || batch[1].ID != "" {
		t.Fatalf("batch: %+v %v", result, err)
	}
	for _, n := range result {
		got, e := s.Get(ctx, alice, n.ID, n.Revision)
		if e != nil || got.Body != n.Body || got.Revision != n.Revision {
			t.Fatalf("fresh read: %v %v", got, e)
		}
	}
	check := func() {
		t.Helper()
		list, err := s.List(ctx, alice)
		if err != nil || len(list) != 3 {
			t.Fatal("unexpected partial creation", list, err)
		}
		for _, n := range append(result, keep) {
			got, e := s.Get(ctx, alice, n.ID, "")
			if e != nil || got.Revision != n.Revision || got.Body != n.Body {
				t.Fatal("unselected or denied change", e)
			}
		}
	}
	check()
	if _, e := s.SaveBatch(ctx, alice, []Note{result[1], {Title: "hidden"}, a}, "stale", nil); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	if _, e := s.SaveBatch(ctx, alice, []Note{keep, keep}, "duplicate", nil); !errors.Is(e, ErrInvalid) {
		t.Fatal(e)
	}
	if _, e := s.SaveBatch(ctx, alice, []Note{keep, {}}, "invalid", nil); !errors.Is(e, ErrInvalid) {
		t.Fatal(e)
	}
	if _, e := s.SaveBatch(ctx, alice, make([]Note, 17), "large", nil); !errors.Is(e, ErrInvalid) {
		t.Fatal(e)
	}
	if _, e := s.SaveBatch(ctx, alice, nil, "empty", nil); !errors.Is(e, ErrInvalid) {
		t.Fatal(e)
	}
	check()
}

func TestBatchRechecksConsentOnRefRetry(t *testing.T) {
	s, _ := openTestStore(t)
	a := saveTestNote(t, s, alice, Note{Title: "A"}, "")
	b := saveTestNote(t, s, alice, Note{Title: "B"}, "")
	denied := errors.New("withdrawn")
	n := 0
	_, err := s.SaveBatch(t.Context(), alice, []Note{a, b}, "must not commit", func() error {
		n++
		if n == 1 {
			saveTestNote(t, s, alice, Note{Title: "C"}, "unrelated")
			return nil
		}
		return denied
	})
	if !errors.Is(err, denied) || n != 2 {
		t.Fatal("expected another consent check", err)
	}
	for _, orig := range []Note{a, b} {
		got, e := s.Get(t.Context(), alice, orig.ID, "")
		if e != nil || got.Revision != orig.Revision {
			t.Fatal("unauthorized publication", e)
		}
	}
}
