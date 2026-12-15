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
