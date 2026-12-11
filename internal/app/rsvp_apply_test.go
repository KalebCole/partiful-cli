package app_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/KalebCole/partiful-cli/internal/app"
)

const applicationAnswers = `{"questionnaireVersion":6,"answers":{"choice":"More","reason":"private-application-answer"}}`

func applicationEventWithoutQuestions() map[string]any {
	event := rsvpEventWith("guestAction", "APPLY")
	event["status"] = "PUBLISHED"
	return event
}

func applicationEvent() map[string]any {
	event := applicationEventWithoutQuestions()
	event["timezone"] = "America/Los_Angeles"
	event["questionnaireEnabled"] = true
	versions := make([]any, 7)
	versions[6] = map[string]any{"questions": []any{
		map[string]any{"id": "reason", "text": "Why would you like to attend?", "type": "text", "required": true},
		map[string]any{"id": "choice", "text": "More or less?", "type": "select", "required": true, "options": []string{"More", "Less"}},
	}}
	event["questionnaireVersions"] = versions
	return event
}

func TestRSVPApplyVersionSix(t *testing.T) {
	for _, tc := range []struct {
		name, guest, mode string
		dryRun, stdin     bool
	}{
		{name: "create", mode: "create"},
		{name: "update invite from stdin", guest: "SENT", mode: "update", stdin: true},
		{name: "preview", guest: "WITHDRAWN", mode: "update", dryRun: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			event := applicationEvent()
			// A pending application doesn't occupy a spot or join the RSVP waitlist.
			event["atCapacity"] = true
			event["enableWaitlist"] = true
			event["remainingCapacity"] = 0
			deps := rsvpTestDependencies(&memoryFilesystem{files: map[string][]byte{rsvpCredentialsPath: []byte(rsvpCredentials)}})
			var calls []string
			deps.HTTP = scriptedHTTP{do: func(request *http.Request) (*http.Response, error) {
				calls = append(calls, request.URL.Path)
				switch request.URL.Path {
				case "/getEventInfo":
					return jsonResponse(200, rsvpEventResponse(t, event)), nil
				case "/getCurrentGuest":
					if tc.guest == "" {
						return jsonResponse(200, `{"result":{"data":{"currentGuest":null}}}`), nil
					}
					return jsonResponse(200, `{"result":{"data":{"currentGuest":{"id":"fixture-private-guest","status":"`+tc.guest+`"}}}}`), nil
				case "/addGuest":
					if tc.dryRun {
						t.Fatal("dry run dispatched a write")
					}
					fields := webRSVPFields{
						name: "Fixture Applicant", count: 1, status: "PENDING_APPROVAL",
						timezone: "America/Los_Angeles", questionnaire: applicationAnswers,
					}
					if tc.guest != "" {
						fields.guestID = "fixture-private-guest"
					}
					assertRSVPRequest(t, request, "addGuest", webAddGuestBody("event-example", fields))
					return jsonResponse(200, addGuestCompletion("fixture-private-guest", "PENDING_APPROVAL")), nil
				default:
					t.Fatalf("unexpected request %s", request.URL.Path)
					return nil, nil
				}
			}}
			req := app.Request{Argv: []string{"rsvp", "apply", "event-example"}}
			if tc.stdin {
				req.Argv = append(req.Argv, "--input", "-")
				req.Stdin = strings.NewReader(`{"displayName":"Fixture Applicant","questionnaireResponse":` + applicationAnswers + `}`)
			} else {
				req.Argv = append(req.Argv, "--display-name", "Fixture Applicant", "--questionnaire-response", applicationAnswers)
			}
			wantCalls := []string{"/getEventInfo", "/getCurrentGuest"}
			if tc.dryRun {
				req.Argv = append(req.Argv, "--dry-run", "--party-size", "2", "--plus-one", "Fixture Companion", "--message", "Fixture Message")
			} else {
				wantCalls = append(wantCalls, "/addGuest")
			}
			result := executeChecked(t, context.Background(), req, deps)
			if result.ExitCode != 0 || !slices.Equal(calls, wantCalls) {
				t.Fatalf("application result = %s; calls = %v, want %v", result.Stdout, calls, wantCalls)
			}
			for _, private := range []string{"Fixture Applicant", "Fixture Companion", "Fixture Message", "fixture-private-guest", "private-application-answer", "More"} {
				if strings.Contains(result.Stdout+result.Stderr, private) {
					t.Fatalf("application exposed %q", private)
				}
			}
			if tc.dryRun {
				for _, field := range []string{`"operation":"addGuest"`, `"mode":"` + tc.mode + `"`, `"status":"PENDING_APPROVAL"`, `"count":2`, `"guestId":"\u003credacted\u003e"`, `"messageProvided":true`, `"questionnaireVersion":6`, `"answers":{"choice":"\u003credacted\u003e","reason":"\u003credacted\u003e"}`} {
					if !strings.Contains(result.Stdout, field) {
						t.Fatalf("missing %s in preview: %s", field, result.Stdout)
					}
				}
			} else if !strings.Contains(result.Stdout, `"data":{"eventId":"event-example","intent":"apply","submitted":true}`) {
				t.Fatalf("unexpected submission output: %s", result.Stdout)
			}
		})
	}
}

func TestRSVPApplyRejectsMissingOrInvalidAnswers(t *testing.T) {
	for _, tc := range []struct {
		name, answers, code, missing string
		exit                         int
	}{
		{"omitted response", "", "RSVP_HOST_QUESTIONS_REQUIRED", `["reason","choice"]`, 6},
		{"missing choice", `{"questionnaireVersion":6,"answers":{"reason":"private-application-answer"}}`, "RSVP_HOST_QUESTIONS_REQUIRED", `["choice"]`, 6},
		{"blank text", `{"questionnaireVersion":6,"answers":{"reason":"  ","choice":"Less"}}`, "RSVP_HOST_QUESTIONS_REQUIRED", `["reason"]`, 6},
		{"old version", `{"questionnaireVersion":5,"answers":{"reason":"Example","choice":"More"}}`, "QUESTIONNAIRE_RESPONSE_INVALID", "", 2},
		{"unknown choice", `{"questionnaireVersion":6,"answers":{"reason":"Example","choice":"Neither"}}`, "QUESTIONNAIRE_RESPONSE_INVALID", "", 2},
		{"unknown question", `{"questionnaireVersion":6,"answers":{"reason":"Example","choice":"Less","extra":"Example"}}`, "QUESTIONNAIRE_RESPONSE_INVALID", "", 2},
		{"version omitted", `{"answers":{}}`, "QUESTIONNAIRE_RESPONSE_INVALID", "", 2},
		{"null answer", `{"questionnaireVersion":6,"answers":{"reason":null}}`, "QUESTIONNAIRE_RESPONSE_INVALID", "", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			deps := rsvpTestDependencies(&memoryFilesystem{files: map[string][]byte{rsvpCredentialsPath: []byte(rsvpCredentials)}})
			deps.HTTP = scriptedHTTP{do: func(request *http.Request) (*http.Response, error) {
				switch request.URL.Path {
				case "/getEventInfo":
					return jsonResponse(200, rsvpEventResponse(t, applicationEvent())), nil
				case "/getCurrentGuest":
					return jsonResponse(200, `{"result":{"data":{"currentGuest":null}}}`), nil
				default:
					t.Fatalf("invalid answers dispatched %s", request.URL.Path)
					return nil, nil
				}
			}}
			argv := []string{"rsvp", "apply", "event-example", "--display-name", "Fixture Applicant"}
			if tc.answers != "" {
				argv = append(argv, "--questionnaire-response", tc.answers)
			}
			result := executeChecked(t, context.Background(), app.Request{Argv: argv}, deps)
			if result.ExitCode != tc.exit || !strings.Contains(result.Stdout, `"code":"`+tc.code+`"`) {
				t.Fatalf("unexpected application failure: %s", result.Stdout)
			}
			if strings.Contains(result.Stdout+result.Stderr, "private-application-answer") {
				t.Fatal("application failure exposed an answer")
			}
			if tc.missing != "" {
				for _, field := range []string{`"missingQuestionIds":` + tc.missing, `"questionnaireVersion":6`, `"options":["More","Less"]`} {
					if !strings.Contains(result.Stdout, field) {
						t.Fatalf("missing %s in validation error: %s", field, result.Stdout)
					}
				}
			}
		})
	}
}

func TestRSVPApplyChecksEventAndGuestBeforeDispatch(t *testing.T) {
	for _, tc := range []struct {
		field, guest string
		value        any
	}{
		{field: "guestAction", value: "RSVP"},
		{field: "status", value: "CANCELED"},
		{field: "rsvpsEnabled", value: false},
		{field: "passwordProtected", value: true},
		{field: "ticketing", value: map[string]any{"type": "standard"}},
		{field: "questionnaireVersions", value: []any{map[string]any{}}},
		{field: "currentGuest", guest: "APPROVED"},
		{field: "currentGuest", guest: "PENDING_APPROVAL"},
	} {
		t.Run(tc.field+tc.guest, func(t *testing.T) {
			event := applicationEvent()
			if tc.guest == "" {
				event[tc.field] = tc.value
			}
			deps := rsvpTestDependencies(&memoryFilesystem{files: map[string][]byte{rsvpCredentialsPath: []byte(rsvpCredentials)}})
			deps.HTTP = scriptedHTTP{do: func(request *http.Request) (*http.Response, error) {
				switch request.URL.Path {
				case "/getEventInfo":
					return jsonResponse(200, rsvpEventResponse(t, event)), nil
				case "/getCurrentGuest":
					if tc.guest == "" {
						return jsonResponse(200, `{"result":{"data":{"currentGuest":null}}}`), nil
					}
					return jsonResponse(200, `{"result":{"data":{"currentGuest":{"id":"fixture-private-guest","status":"`+tc.guest+`"}}}}`), nil
				default:
					t.Fatalf("unsupported apply dispatched %s", request.URL.Path)
					return nil, nil
				}
			}}
			result := executeChecked(t, context.Background(), app.Request{Argv: []string{"rsvp", "apply", "event-example", "--display-name", "Fixture Applicant", "--questionnaire-response", applicationAnswers}}, deps)
			if result.ExitCode != 6 || !strings.Contains(result.Stdout, `"property":"`+tc.field+`"`) {
				t.Fatalf("expected a conflict on %s, got %s", tc.field, result.Stdout)
			}
		})
	}
}

func TestRSVPApplyRequiresPublishedStatus(t *testing.T) {
	for _, status := range []string{"missing", "UNSAVED"} {
		t.Run(status, func(t *testing.T) {
			event := applicationEventWithoutQuestions()
			if status == "missing" {
				delete(event, "status")
			} else {
				event["status"] = status
			}
			deps := rsvpTestDependencies(&memoryFilesystem{files: map[string][]byte{rsvpCredentialsPath: []byte(rsvpCredentials)}})
			deps.HTTP = scriptedHTTP{do: func(request *http.Request) (*http.Response, error) {
				if request.URL.Path != "/getEventInfo" {
					t.Fatalf("unexpected request after reading event status: %s", request.URL.Path)
				}
				return jsonResponse(200, rsvpEventResponse(t, event)), nil
			}}
			result := executeChecked(t, context.Background(), app.Request{Argv: []string{"rsvp", "apply", "event-example", "--display-name", "Fixture Applicant"}}, deps)
			if result.ExitCode != 6 || !strings.Contains(result.Stdout, `"code":"RSVP_EVENT_UNSUPPORTED"`) ||
				!strings.Contains(result.Stdout, `"property":"status"`) {
				t.Fatalf("expected a status conflict, got %s", result.Stdout)
			}
		})
	}
}

func TestRSVPApplyDispatchesOnceAndRequiresMatchingCompletion(t *testing.T) {
	for _, tc := range []struct {
		name, completion, code string
		exit                   int
	}{
		{"without questionnaire", addGuestCompletion("fixture-guest", "PENDING_APPROVAL"), "", 0},
		{"wrong status", addGuestCompletion("fixture-guest", "GOING"), "RSVP_PROTOCOL_CHANGED", 9},
		{"missing id or status", `{"result":{"data":{}}}`, "RSVP_PROTOCOL_CHANGED", 9},
		{"uncertain transport", "", "RSVP_SUBMISSION_UNCERTAIN", 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			deps := rsvpTestDependencies(&memoryFilesystem{files: map[string][]byte{rsvpCredentialsPath: []byte(rsvpCredentials)}})
			writes := 0
			deps.HTTP = scriptedHTTP{do: func(request *http.Request) (*http.Response, error) {
				switch request.URL.Path {
				case "/getEventInfo":
					return jsonResponse(200, rsvpEventResponse(t, applicationEventWithoutQuestions())), nil
				case "/getCurrentGuest":
					return jsonResponse(200, `{"result":{"data":{"currentGuest":null}}}`), nil
				case "/addGuest":
					writes++
					assertRSVPRequest(t, request, "addGuest", webAddGuestBody("event-example", webRSVPFields{
						name: "Fixture Applicant", count: 1, status: "PENDING_APPROVAL", timezone: "UTC",
					}))
					if tc.completion == "" {
						return nil, errors.New("connection dropped")
					}
					return jsonResponse(200, tc.completion), nil
				default:
					t.Fatalf("unexpected request %s", request.URL.Path)
					return nil, nil
				}
			}}
			result := executeChecked(t, context.Background(), app.Request{Argv: []string{"rsvp", "apply", "event-example", "--display-name", "Fixture Applicant"}}, deps)
			if result.ExitCode != tc.exit || writes != 1 ||
				tc.code != "" && (!strings.Contains(result.Stdout, `"code":"`+tc.code+`"`) || !strings.Contains(result.Stdout, `"retryable":false`)) {
				t.Fatalf("expected one write and exit %d: writes=%d result=%s", tc.exit, writes, result.Stdout)
			}
		})
	}
}
