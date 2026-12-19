package app

import (
	"testing"

	"github.com/KalebCole/partiful-cli/internal/remote"
)

func TestContainsFold(t *testing.T) {
	for _, test := range []struct {
		name, value, query string
		want               bool
	}{
		{"case insensitive value with normalized query", "Summer Poster", "summer", true},
		{"uppercase query does not match", "Summer Poster", "SUMMER", false},
		{"empty query", "anything", "", true},
		{"no match", "Summer Poster", "winter", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := containsFold(test.value, test.query); got != test.want {
				t.Fatalf("containsFold(%q, %q) = %v, want %v", test.value, test.query, got, test.want)
			}
		})
	}
}

func TestContainsAnyFold(t *testing.T) {
	if !containsAnyFold([]string{"one", "SUMMER"}, "summer") {
		t.Fatal("expected case insensitive match")
	}
	if containsAnyFold([]string{}, "x") {
		t.Fatal("empty slice matched")
	}
	if containsAnyFold(nil, "x") {
		t.Fatal("nil slice matched")
	}
}

func TestFilterPosters(t *testing.T) {
	posters := []remote.Poster{
		{ID: "1", Name: "First Summer", Tags: []string{"music"}},
		{ID: "2", Name: "Second", Tags: []string{"SUMMER"}},
		{ID: "3", Name: "Third", Categories: []string{"Summer Events"}},
		{ID: "4", Name: "Other"},
	}
	got := filterPosters(posters, "summer")
	if len(got) != 3 || got[0].ID != "1" || got[1].ID != "2" || got[2].ID != "3" {
		t.Fatalf("unexpected matches or order: %#v", got)
	}
	if got := filterPosters(posters, "absent"); got == nil || len(got) != 0 {
		t.Fatalf("no matches = %#v, want empty non-nil slice", got)
	}
	if got := filterPosters(nil, "summer"); got == nil || len(got) != 0 {
		t.Fatalf("empty input = %#v, want empty non-nil slice", got)
	}
}

func TestNormalizedFilterHash(t *testing.T) {
	base := normalizedFilterHash("posters.search", "summer")
	if base != normalizedFilterHash("posters.search", "summer") {
		t.Fatal("hash is not deterministic")
	}
	if base == normalizedFilterHash("posters.list", "summer") {
		t.Fatal("command did not affect hash")
	}
	if base == normalizedFilterHash("posters.search", "winter") {
		t.Fatal("query did not affect hash")
	}
	if normalizedFilterHash("ab", "c") == normalizedFilterHash("a", "bc") {
		t.Fatal("NUL separator did not distinguish inputs")
	}
}

func TestParsePosterSearchCollectionOptions(t *testing.T) {
	definition, _ := findDefinitionByInvocation([]string{"posters", "search"})
	for _, test := range []struct {
		name string
		argv []string
		code string
	}{
		{"empty query", []string{"posters", "search", "--query", ""}, "QUERY_REQUIRED"},
		{"invalid limit", []string{"posters", "search", "--query", "summer", "--limit", "bad"}, "LIMIT_INVALID"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, failure := parseCollectionOptions(definition, test.argv)
			if failure == nil || failure.Code != test.code {
				t.Fatalf("failure = %#v, want code %s", failure, test.code)
			}
		})
	}
	got, failure := parseCollectionOptions(definition, []string{"posters", "search", "--query", "summer", "--limit", "7"})
	if failure != nil || got.limit != 7 {
		t.Fatalf("options = %#v, failure = %#v; want limit 7", got, failure)
	}
}
