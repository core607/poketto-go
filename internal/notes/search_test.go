package notes

import (
	"reflect"
	"strings"
	"testing"
)

func TestSearchCurrentPrivateSummaries(t *testing.T) {
	store, _ := openTestStore(t)
	old := saveTestNote(t, store, alice, Note{Title: "First", Body: "forgotten phrase"}, "")
	old.Body = "Town by the sea"
	current := saveTestNote(t, store, alice, old, "")
	saveTestNote(t, store, bob, Note{Title: "Another town", Body: "foreign text"}, "")

	// Escaped front matter exceeds the default buffered reader. A title match
	// must still drain the entire blob before reading the next summary.
	const tail = "最后一站 Café"
	large := Note{
		Title:       strings.Repeat("<", 196) + "Town",
		Description: strings.Repeat("&", 296) + "Pier",
		Credit:      strings.Repeat(">", 256),
		Body:        strings.Repeat("x", MaxBodyBytes-len(tail)) + tail,
		Format:      "note",
	}
	for _, digit := range "01234567" {
		large.Attachments = append(large.Attachments, strings.Repeat(string(digit), 64))
	}
	large = saveTestNote(t, store, alice, large, "")
	full, err := store.Get(t.Context(), alice, large.ID, "")
	if err != nil || !reflect.DeepEqual(full, large) {
		t.Fatal("large note did not round trip", err)
	}

	large.Body, current.Body = "", ""
	for _, tc := range []struct {
		query string
		want  []Note
	}{
		{"  TOWN ", []Note{large, current}},
		{"&piER", []Note{large}},
		{"一站 CAFÉ", []Note{large}},
		{"by the SEA", []Note{current}},
		{"forgotten phrase", []Note{}},
		{"foreign text", []Note{}},
		{"   ", []Note{large, current}},
	} {
		got, err := store.Search(t.Context(), alice, tc.query)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("query %q returned %d summaries, expected %d matching current metadata: %v", tc.query, len(got), len(tc.want), err)
		}
	}
}

func TestPreloadPrefix(t *testing.T) {
	store, _ := openTestStore(t)
	saveTestNote(t, store, bob, Note{Title: "Foreign"}, "")
	saveTestNote(t, store, alice, Note{Title: "Tail", Body: "x"}, "")
	large := saveTestNote(t, store, alice, Note{Title: "Large", Credit: "original", Body: strings.Repeat("a", MaxBodyBytes)}, "")
	saveTestNote(t, store, alice, Note{Title: "Empty"}, "")
	want, err := store.List(t.Context(), alice)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ count, budget, loaded int }{
		{0, MaxBodyBytes, 0}, {3, 0, 1}, {3, MaxBodyBytes - 1, 1}, {3, MaxBodyBytes, 2}, {2, MaxBodyBytes + 1, 2}, {3, MaxBodyBytes + 1, 3},
	} {
		list, bodies, err := store.Preload(t.Context(), alice, tc.count, tc.budget)
		if err != nil || !reflect.DeepEqual(list, want) || len(bodies) != tc.loaded {
			t.Fatalf("limits %+v: %d bodies, %v", tc, len(bodies), err)
		}
		for i, b := range bodies {
			if string(b) != []string{"", large.Body, "x"}[i] {
				t.Fatalf("body %d mismatch", i)
			}
		}
	}
}
