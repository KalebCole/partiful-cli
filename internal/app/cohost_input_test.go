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
	contact := cohostContactInputSchema()
	contactProperty := contact.Properties["contact"]
	if !cohostSchemaContains(contact.Required, "contact") || contactProperty.Type != "string" || contactProperty.MinLength == nil || *contactProperty.MinLength != 1 {
		t.Fatalf("contact schema = %#v, want required string contact with minLength 1", contact)
	}

	for _, tc := range []struct {
		name          string
		schema        jsonSchema
		operation     string
		resultKey     string
		resultName    string
		resultValue   string
		urlType       []string
		previewFields []string
		resultFields  []string
	}{
		{"invite", cohostInviteSuccessSchema(), "createCohostRequest", "cohost", "status", "invited", nil, []string{"operation", "eventId", "contact", "request", "effects", "preconditions"}, []string{"eventId", "cohost"}},
		{"revoke invite", cohostRevokeInviteSuccessSchema(), "deleteCohostRequest", "cohost", "status", "revoked", nil, []string{"operation", "eventId", "contact", "request", "effects", "preconditions"}, []string{"eventId", "cohost"}},
		{"remove", cohostRemoveSuccessSchema(), "removeCohost", "cohost", "status", "removed", nil, []string{"operation", "eventId", "contact", "request", "effects", "preconditions"}, []string{"eventId", "cohost"}},
		{"link create", cohostLinkCreateSuccessSchema(), "generateEventCohostLink", "link", "state", "active", []string{"string"}, []string{"operation", "eventId", "request", "effects", "preconditions"}, []string{"eventId", "link"}},
		{"link revoke", cohostLinkRevokeSuccessSchema(), "revokeEventCohostLink", "link", "state", "revoked", []string{"null"}, []string{"operation", "eventId", "request", "effects", "preconditions"}, []string{"eventId", "link"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.schema.Type != "object" || len(tc.schema.OneOf) != 2 {
				t.Fatalf("schema shape = %#v", tc.schema)
			}
			preview, success := tc.schema.OneOf[0], tc.schema.OneOf[1]
			if !sameStrings(preview.Required, tc.previewFields) || !sameStrings(success.Required, tc.resultFields) {
				t.Fatalf("required fields = %v and %v", preview.Required, success.Required)
			}
			if !sameStrings(preview.Properties["operation"].Enum, []string{tc.operation}) {
				t.Fatalf("preview operation enum = %v", preview.Properties["operation"].Enum)
			}
			result := success.Properties[tc.resultKey]
			if !cohostSchemaContains(result.Required, tc.resultName) || !sameStrings(result.Properties[tc.resultName].Enum, []string{tc.resultValue}) {
				t.Fatalf("%s schema = %#v", tc.resultKey, result)
			}
			if tc.resultKey == "link" && (!cohostSchemaContains(result.Required, "url") || !sameStrings(result.Properties["url"].Type.([]string), tc.urlType)) {
				t.Fatalf("link url schema = %#v", result.Properties["url"])
			}
		})
	}
}

func cohostSchemaContains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func sameStrings(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}
