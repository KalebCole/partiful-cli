package app

import (
	"encoding/json"
	"testing"
)

func TestNormalizeRSVPInputInterestedAcceptsQuestionnaireOnly(t *testing.T) {
	document := map[string]json.RawMessage{
		"status":                json.RawMessage(`" INTERESTED "`),
		"questionnaireResponse": json.RawMessage(`{"questionnaireVersion":2,"answers":{"q1":" yes "}}`),
	}

	got, failure := normalizeRSVPInput(document, false)
	if failure != nil {
		t.Fatalf("normalizeRSVPInput() error = %v", failure)
	}
	if got.Intent != "interested" || got.AddGuest != nil {
		t.Fatalf("normalized input = %#v, want interested without guest", got)
	}
	if got.Questionnaire == nil || got.Questionnaire.QuestionnaireVersion != 2 || got.Questionnaire.Answers["q1"] != " yes " {
		t.Fatalf("questionnaire = %#v, want version 2 and preserved answer", got.Questionnaire)
	}
}

func TestNormalizeRSVPInputApplyDefaultsPartySizeAndPlusOnes(t *testing.T) {
	document := map[string]json.RawMessage{
		"displayName": json.RawMessage(`" Guest "`),
	}

	got, failure := normalizeRSVPInput(document, true)
	if failure != nil {
		t.Fatalf("normalizeRSVPInput() error = %v", failure)
	}
	if got.Intent != "apply" || got.AddGuest == nil || got.AddGuest.DisplayName != "Guest" || got.AddGuest.PartySize != 1 {
		t.Fatalf("normalized input = %#v, want trimmed guest with party size 1", got)
	}
	if got.AddGuest.PlusOnes == nil || len(got.AddGuest.PlusOnes) != 0 {
		t.Fatalf("plus ones = %#v, want empty array", got.AddGuest.PlusOnes)
	}
}
