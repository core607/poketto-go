package site

import (
	"encoding/json/v2"
	"testing"
)

func TestProfileDraftRequiresMCPFields(t *testing.T) {
	want := profileInput{Name: "Writer", Bio: "", Intro: "Summer", Theme: "sea", Order: "recent"}
	raw, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := decodeProfileDraft(raw); !ok || got != want {
		t.Fatalf("complete draft: %+v, accepted=%t", got, ok)
	}
	for _, invalid := range []string{`null`, `{}`, `{"bio":"partial"}`} {
		if _, ok := decodeProfileDraft([]byte(invalid)); ok {
			t.Fatalf("accepted %s", invalid)
		}
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	reject := func() {
		t.Helper()
		b, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := decodeProfileDraft(b); ok {
			t.Fatalf("accepted %s", b)
		}
	}
	for k, value := range fields {
		delete(fields, k)
		reject()
		fields[k] = nil
		reject()
		fields[k] = 1
		reject()
		fields[k] = value
	}
	fields["publish"] = "true"
	reject()
	delete(fields, "bio")
	reject()
}
