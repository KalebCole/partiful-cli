package app

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

func TestDecodeRequiredString(t *testing.T) {
	for _, tc := range []struct {
		name, raw, want string
		trim, ok        bool
	}{{"trim", `" x "`, "x", true, true}, {"preserve", `" x "`, " x ", false, true}, {"empty", `""`, "", false, false}, {"spaces", `"  "`, "", true, false}, {"number", `3`, "", false, false}} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := decodeRequiredString(json.RawMessage(tc.raw), tc.trim)
			if got != tc.want || ok != tc.ok {
				t.Fatalf("got %q, %v", got, ok)
			}
		})
	}
}

func TestDecodeNullableString(t *testing.T) {
	for _, tc := range []struct {
		raw            string
		want           *string
		valid, present bool
	}{{`null`, nil, true, true}, {`" x "`, ptr("x"), true, true}, {`""`, nil, false, false}, {`2`, nil, false, false}} {
		got, valid, present := decodeNullableString(json.RawMessage(tc.raw), true)
		if !sameString(got, tc.want) || valid != tc.valid || present != tc.present {
			t.Fatalf("%s: %v %v %v", tc.raw, got, valid, present)
		}
	}
}

func TestDecodeTimes(t *testing.T) {
	wantTime := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	wantText := "2025-01-02T03:04:05Z"
	for _, raw := range []string{`"2025-01-02T03:04:05Z"`, `" 2025-01-02T03:04:05Z "`} {
		gotTime, gotText, ok := decodeRequiredTime(json.RawMessage(raw))
		if !ok || !gotTime.Equal(wantTime) || gotText != wantText {
			t.Errorf("required %s: got %v, %q, %v", raw, gotTime, gotText, ok)
		}
		gotNullableTime, gotNullableText, status := decodeNullableTime(json.RawMessage(raw))
		if status != 1 || gotNullableTime == nil || !gotNullableTime.Equal(wantTime) || gotNullableText == nil || *gotNullableText != wantText {
			t.Errorf("nullable %s: got %v, %v, %d", raw, gotNullableTime, gotNullableText, status)
		}
	}
	for _, raw := range []string{`null`, `"bad"`, `3`} {
		if _, _, ok := decodeRequiredTime(json.RawMessage(raw)); ok {
			t.Errorf("required accepted %s", raw)
		}
	}
	for _, tc := range []struct {
		raw    string
		status int
	}{{`null`, 1}, {`"bad"`, -1}, {`3`, -1}} {
		if _, _, got := decodeNullableTime(json.RawMessage(tc.raw)); got != tc.status {
			t.Errorf("%s: %d", tc.raw, got)
		}
	}
}

func TestDecodeTimezone(t *testing.T) {
	for _, tc := range []struct {
		raw, want string
		ok        bool
	}{{`"UTC"`, "UTC", true}, {`" America/Los_Angeles "`, "America/Los_Angeles", true}, {`""`, "", false}, {`"Local"`, "", false}, {`"No/Such_Zone"`, "", false}, {`1`, "", false}} {
		got, ok := decodeTimezone(json.RawMessage(tc.raw))
		if got != tc.want || ok != tc.ok {
			t.Errorf("%s: %q %v", tc.raw, got, ok)
		}
	}
}

func TestOptionalVisibility(t *testing.T) {
	for _, tc := range []struct {
		raw        string
		exists, ok bool
		want       string
	}{{"", false, true, "private"}, {"null", true, true, "private"}, {`"private"`, true, true, "private"}, {`"public"`, true, true, "public"}, {`" public "`, true, true, "public"}, {`"bad"`, true, false, "bad"}, {`2`, true, false, ""}} {
		d := map[string]json.RawMessage{}
		if tc.exists {
			d["visibility"] = json.RawMessage(tc.raw)
		}
		got, ok := optionalVisibility(d)
		if got != tc.want || ok != tc.ok {
			t.Errorf("%q: %q %v", tc.raw, got, ok)
		}
	}
}

func TestDecodePositiveInteger(t *testing.T) {
	for _, tc := range []struct {
		raw          string
		want, status int
	}{{"null", 0, 1}, {"2", 2, 1}, {"0", 0, -1}, {"-1", 0, -1}, {"1.5", 0, -1}, {`"2"`, 0, -1}, {"{", 0, -1}} {
		got, status := decodeNullablePositiveInteger(json.RawMessage(tc.raw))
		value := 0
		if got != nil {
			value = *got
		}
		if value != tc.want || status != tc.status {
			t.Errorf("%s: %d %d", tc.raw, value, status)
		}
	}
}

func TestLinks(t *testing.T) {
	wantLinks := []eventLink{{Label: "A", URL: "http://x.test"}, {Label: "B", URL: "https://x.test"}}
	for _, tc := range []struct {
		raw    string
		status int
	}{{"null", 1}, {"[]", 1}, {`[{"label":"A","url":"http://x.test"},{"label":"B","url":"https://x.test"}]`, 1}, {`[{"url":"https://x.test"}]`, -1}, {`[{"label":"A"}]`, -1}, {`[{"label":"A","url":"https://x.test","extra":1}]`, -1}, {`[{"label":"A","url":"ftp://x.test"}]`, -1}, {`[{"label":"A","url":"/relative"}]`, -1}, {`{}`, -1}} {
		gotLinks, got := decodeNullableLinks(json.RawMessage(tc.raw))
		if got != tc.status {
			t.Errorf("%s: %d", tc.raw, got)
		}
		if tc.raw == "[]" && (gotLinks == nil || len(gotLinks) != 0) {
			t.Errorf("empty array returned %#v, want non-nil empty slice", gotLinks)
		}
		if tc.raw == `[{"label":"A","url":"http://x.test"},{"label":"B","url":"https://x.test"}]` && !reflect.DeepEqual(gotLinks, wantLinks) {
			t.Errorf("valid links returned %#v, want %#v", gotLinks, wantLinks)
		}
	}
	for _, tc := range []struct {
		url string
		ok  bool
	}{{"http://x.test", true}, {"https://x.test", true}, {"ftp://x.test", false}, {"/x", false}} {
		if validHTTPURL(tc.url) != tc.ok {
			t.Errorf("%s", tc.url)
		}
	}
}

func TestOptionalPosterID(t *testing.T) {
	for _, tc := range []struct {
		raw                 string
		exists, nullDefault bool
		want                string
		ok                  bool
	}{{"", false, false, "Let's Party", true}, {"null", true, true, "Let's Party", true}, {"null", true, false, "", true}, {`" Poster "`, true, false, "Poster", true}, {`2`, true, false, "", false}} {
		d := map[string]json.RawMessage{}
		if tc.exists {
			d["posterId"] = json.RawMessage(tc.raw)
		}
		got, ok := optionalPosterID(d, tc.nullDefault)
		if got != tc.want || ok != tc.ok {
			t.Errorf("%q: %q %v", tc.raw, got, ok)
		}
	}
}

func TestOptionalNullPolicies(t *testing.T) {
	for _, tc := range []struct {
		fn          string
		nullMissing bool
	}{{"integer", false}, {"integer", true}, {"links", false}, {"links", true}} {
		d := map[string]json.RawMessage{"v": json.RawMessage("null"), "links": json.RawMessage("null")}
		if tc.fn == "integer" {
			v, s := optionalPositiveInteger(d, "v", tc.nullMissing)
			want := 1
			if tc.nullMissing {
				want = 0
			}
			if v != nil || s != want {
				t.Errorf("integer %v", tc)
			}
		} else {
			v, s := optionalLinks(d, tc.nullMissing)
			want := 1
			if tc.nullMissing {
				want = 0
			}
			if v != nil || s != want {
				t.Errorf("links %v", tc)
			}
		}
	}
	for _, allowed := range []bool{true, false} {
		v, ok := optionalTrimmedString(map[string]json.RawMessage{"v": json.RawMessage("null")}, "v", allowed)
		if v != nil || ok != allowed {
			t.Errorf("trim null allowed=%v", allowed)
		}
	}
}

func ptr(s string) *string         { return &s }
func sameString(a, b *string) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }
