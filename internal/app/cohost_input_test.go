package app

import (
	"encoding/json"
	"testing"
)

func cohostTestDefinition(path string) commandDefinition {
	for _, definition := range commandCatalog {
		if definition.path == path {
			return definition
		}
	}
	panic("missing command definition: " + path)
}

func TestParseCohostActionOptionsTrimsContact(t *testing.T) {
	d := cohostTestDefinition("cohosts.invite")
	got, err := parseCohostActionOptions(d, []string{"cohosts", "invite", "event-1", "--contact", "  fake-contact  "})
	if err != nil || got.EventID != "event-1" || got.Input.Contact != "fake-contact" {
		t.Fatalf("got %#v, error %#v", got, err)
	}
}

func TestParseCohostActionOptionsErrors(t *testing.T) {
	d := cohostTestDefinition("cohosts.invite")
	for _, tc := range []struct {
		name string
		argv []string
		code string
	}{
		{"missing contact", []string{"cohosts", "invite", "event-1"}, "CONTACT_REQUIRED"},
		{"blank contact", []string{"cohosts", "invite", "event-1", "--contact", " "}, "CONTACT_REQUIRED"},
		{"unknown flag", []string{"cohosts", "invite", "event-1", "--other", "x"}, "FLAG_UNKNOWN"},
		{"repeated flag", []string{"cohosts", "invite", "event-1", "--contact", "fake-a", "--contact", "fake-b"}, "FLAG_REPEATED"},
		{"missing value", []string{"cohosts", "invite", "event-1", "--contact"}, "FLAG_VALUE_REQUIRED"},
		{"bad event", []string{"cohosts", "invite", " "}, "EVENT_ID_REQUIRED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseCohostActionOptions(d, tc.argv)
			if err == nil || err.Code != tc.code {
				t.Fatalf("error = %#v, want code %s", err, tc.code)
			}
		})
	}
}

func TestParseCohostLinkOptions(t *testing.T) {
	d := cohostTestDefinition("cohosts.link.create")
	got, err := parseCohostLinkOptions(d, []string{"cohosts", "link", "create", "event-1"})
	if err != nil || got.EventID != "event-1" {
		t.Fatalf("got %#v, error %#v", got, err)
	}
	for _, tc := range []struct {
		argv []string
		code string
	}{{[]string{"cohosts", "link", "create", "event-1", "--bad"}, "FLAG_UNKNOWN"}} {
		_, err := parseCohostLinkOptions(d, tc.argv)
		if err == nil || err.Code != tc.code {
			t.Fatalf("error = %#v, want %s", err, tc.code)
		}
	}
}

func TestParseCohostFlags(t *testing.T) {
	d := cohostTestDefinition("cohosts.invite")
	got, err := parseCohostFlags(d, []string{"cohosts", "invite", "event-1", "--contact", "fake"}, 3)
	if err != nil || got["--contact"] != "fake" {
		t.Fatalf("got %v, error %#v", got, err)
	}
}

func TestCohostContactInputDocument(t *testing.T) {
	got := cohostContactInput{Contact: "fake-contact"}.document()
	var value map[string]string
	if json.Unmarshal(got, &value) != nil || value["contact"] != "fake-contact" {
		t.Fatalf("document = %s", got)
	}
}

func TestCohostSchemasHaveExpectedShapes(t *testing.T) {
	if cohostContactInputSchema().Properties["contact"].Type != "string" {
		t.Fatal("contact schema missing string property")
	}
	for _, schema := range []jsonSchema{cohostInviteSuccessSchema(), cohostRevokeInviteSuccessSchema(), cohostRemoveSuccessSchema(), cohostLinkCreateSuccessSchema(), cohostLinkRevokeSuccessSchema()} {
		if schema.Type != "object" || len(schema.OneOf) != 2 {
			t.Fatalf("unexpected schema shape: %#v", schema)
		}
	}
}
