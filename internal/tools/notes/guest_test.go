package notes

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestNotesOffsetsStayWithinLoadedIndex(t *testing.T) {
	t.Chdir(t.TempDir())
	fixture := `{"notes":[` + strings.Repeat(`{"id":"x"},`, 49) + `{"id":"last"}],"offset":50,"total":101,"more":true}`
	if err := os.WriteFile("index.json", []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	for _, want := range []struct {
		offset  int
		entries string
		more    bool
		next    int
	}{
		{0, `[{"id":"x"}]`, true, 0},
		{49, `[{"id":"last"}]`, false, 100},
		{50, `[]`, false, 100},
	} {
		raw, err := notes(t.Context(), page{Offset: want.offset, Limit: 1})
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			Notes         json.RawMessage
			Offset, Total int
			More          bool
			IndexOffset   int `json:"index_offset"`
			IndexTotal    int `json:"index_total"`
			Next          int `json:"next_index_offset"`
		}
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		if got.Offset != want.offset || got.Total != 50 || got.More != want.more || string(got.Notes) != want.entries ||
			got.IndexOffset != 50 || got.IndexTotal != 101 || got.Next != want.next {
			t.Fatalf("offset %d: %s", want.offset, raw)
		}
	}
	for _, invalid := range []page{{Limit: 1, Offset: -1}, {Limit: 0}} {
		if _, err := notes(t.Context(), invalid); err == nil {
			t.Fatalf("accepted %+v", invalid)
		}
	}
}
