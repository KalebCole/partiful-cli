package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/KalebCole/partiful-cli/internal/app"
)

func TestExecuteRSVPGetReturnsExplicitNoRSVPAndFailsClosedOnOtherVariants(t *testing.T) {
	cases := []struct {
		name        string
		body        string
		remoteError error
		exitCode    int
		contains    string
	}{
		{
			name:     "explicit null",
			body:     `{"result":{"data":{"currentGuest":null}}}`,
			exitCode: 0,
			contains: `"data":{"eventId":"event-example","status":null}`,
		},
		{
			name:     "missing current guest",
			body:     `{"result":{"data":{}}}`,
			exitCode: 9,
			contains: `"type":"contract.protocol_changed"`,
		},
		{
			name:     "scalar current guest",
			body:     `{"result":{"data":{"currentGuest":"private scalar"}}}`,
			exitCode: 9,
			contains: `"type":"contract.protocol_changed"`,
		},
		{
			name:     "missing private identity",
			body:     `{"result":{"data":{"currentGuest":{"status":"GOING"}}}}`,
			exitCode: 9,
			contains: `"type":"contract.protocol_changed"`,
		},
		{
			name:     "unreviewed status",
			body:     `{"result":{"data":{"currentGuest":{"id":"private-id","status":"UNKNOWN"}}}}`,
			exitCode: 9,
			contains: `"type":"contract.protocol_changed"`,
		},
		{
			name:     "null guest count",
			body:     `{"result":{"data":{"currentGuest":{"id":"private-id","status":"GOING","count":null}}}}`,
			exitCode: 9,
			contains: `"type":"contract.protocol_changed"`,
		},
		{
			name:        "transport unavailable",
			remoteError: errors.New("private transport failure"),
			exitCode:    8,
			contains:    `"type":"remote.unavailable"`,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			dependencies := rsvpTestDependencies(&memoryFilesystem{files: map[string][]byte{
				rsvpCredentialsPath: []byte(rsvpCredentials),
			}})
			dependencies.HTTP = scriptedHTTP{do: func(*http.Request) (*http.Response, error) {
				if testCase.remoteError != nil {
					return nil, testCase.remoteError
				}
				return jsonResponse(http.StatusOK, testCase.body), nil
			}}

			result := executeChecked(t, context.Background(), app.Request{
				Argv: []string{"rsvp", "get", "event-example"},
			}, dependencies)

			if result.ExitCode != testCase.exitCode ||
				!strings.Contains(result.Stdout, testCase.contains) {
				t.Fatalf("result = %#v, want exit %d containing %q", result, testCase.exitCode, testCase.contains)
			}
			for _, privateValue := range []string{
				"private scalar",
				"private-id",
				"private transport failure",
				"private-account",
				"private-access-token",
			} {
				if strings.Contains(result.Stdout+result.Stderr, privateValue) {
					t.Fatalf("output exposed private value %q", privateValue)
				}
			}
		})
	}
}

func TestExecuteEventAndRSVPGetReportMaybeWhenKnown(t *testing.T) {
	for _, testCase := range []struct {
		name        string
		eventFields string
		eventStatus int
		allowed     string
	}{
		{name: "allowed", eventFields: `"disableMaybe":false`, allowed: "true"},
		{name: "disabled", eventFields: `"disableMaybe":true`, allowed: "false"},
		{name: "missing flag"},
		{name: "null flag", eventFields: `"disableMaybe":null`},
		{name: "event read unavailable", eventStatus: http.StatusServiceUnavailable},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			commands := []string{"rsvp"}
			if testCase.eventStatus == 0 {
				commands = append(commands, "events")
			}
			for _, command := range commands {
				dependencies := rsvpTestDependencies(&memoryFilesystem{files: map[string][]byte{
					rsvpCredentialsPath: []byte(rsvpCredentials),
				}})
				dependencies.HTTP = scriptedHTTP{do: func(request *http.Request) (*http.Response, error) {
					switch request.URL.Path {
					case "/getCurrentGuest":
						return jsonResponse(http.StatusOK, `{"result":{"data":{"currentGuest":{
							"id":"fixture-guest","status":"MAYBE"
						}}}}`), nil
					case "/getEventInfo":
						if testCase.eventStatus != 0 {
							return jsonResponse(testCase.eventStatus, `{}`), nil
						}
						return jsonResponse(http.StatusOK,
							`{"result":{"data":{"event":{`+testCase.eventFields+`}}}}`), nil
					default:
						t.Fatalf("unexpected request %s", request.URL)
						return nil, nil
					}
				}}
				result := executeChecked(t, context.Background(), app.Request{
					Argv: []string{command, "get", "event-example"},
				}, dependencies)
				var output struct {
					Data map[string]json.RawMessage `json:"data"`
				}
				if result.ExitCode != 0 || json.Unmarshal([]byte(result.Stdout), &output) != nil ||
					string(output.Data["maybeAllowed"]) != testCase.allowed ||
					command == "rsvp" && string(output.Data["status"]) != `"maybe"` {
					t.Fatalf("%s get: result = %#v, want Maybe availability %q", command, result, testCase.allowed)
				}
			}
		})
	}
}

func TestExecuteRSVPCommandsRequireAuthenticationBeforeRemoteAccess(t *testing.T) {
	for _, argv := range [][]string{
		{"rsvp", "get", "event-example"},
		{"rsvp", "set", "event-example", "--status", "interested"},
	} {
		t.Run(strings.Join(argv[:2], " "), func(t *testing.T) {
			httpCalled := false
			result := executeChecked(t,
				context.Background(),
				app.Request{Argv: argv},
				app.Dependencies{
					Files:           &memoryFilesystem{files: map[string][]byte{}},
					CredentialsPath: rsvpCredentialsPath,
					Now: func() time.Time {
						return time.Date(2026, time.August, 12, 0, 0, 0, 0, time.UTC)
					},
					HTTP: scriptedHTTP{do: func(*http.Request) (*http.Response, error) {
						httpCalled = true
						return nil, errors.New("must not call HTTP")
					}},
				},
			)
			if result.ExitCode != 3 ||
				!strings.Contains(result.Stdout, `"type":"auth.required"`) ||
				httpCalled {
				t.Fatalf("result = %#v, HTTP = %t, want protected command", result, httpCalled)
			}
		})
	}
}

func TestExecuteRSVPSetDryRunsNormalizedGoingCreateWithoutMutation(t *testing.T) {
	files := &memoryFilesystem{files: map[string][]byte{
		rsvpCredentialsPath: []byte(rsvpCredentials),
	}}
	dependencies := rsvpTestDependencies(files)
	call := 0
	dependencies.HTTP = scriptedHTTP{do: func(request *http.Request) (*http.Response, error) {
		call++
		switch call {
		case 1:
			assertRSVPRequest(
				t,
				request,
				"getEventInfo",
				`{"data":{"params":{"eventId":"event-example"},"amplitudeDeviceId":"MDEyMzQ1Njc4OWFiY2RlZg"}}`,
			)
			return jsonResponse(http.StatusOK, `{"result":{"data":{"event":{
				"rsvpsEnabled":true,
				"disableMaybe":true,
				"atCapacity":false,
				"plusOneNamesRequired":true,
				"questionnaireEnabled":false,
				"questionnaireVersions":null,
				"ticketing":null,
				"guestAction":"RSVP",
				"maxCountPerGuest":4,
				"maxCapacity":50,
				"remainingCapacity":3,
				"enableWaitlist":false
			}}}}`), nil
		case 2:
			assertRSVPRequest(
				t,
				request,
				"getCurrentGuest",
				`{"data":{"params":{"eventId":"event-example"},"amplitudeDeviceId":"MDEyMzQ1Njc4OWFiY2RlZg"}}`,
			)
			return jsonResponse(
				http.StatusOK,
				`{"result":{"data":{"currentGuest":null}}}`,
			), nil
		default:
			t.Fatalf("unexpected mutation request %d: %s", call, request.URL)
			return nil, nil
		}
	}}

	result := executeChecked(t, context.Background(), app.Request{
		Argv: []string{
			"rsvp", "set", "event-example",
			"--status", "going",
			"--display-name", "  Example Attendee  ",
			"--party-size", "2",
			"--plus-one", "  Guest One  ",
			"--message", "  See you there  ",
			"--timezone", "America/Los_Angeles",
			"--dry-run",
		},
	}, dependencies)

	if result.ExitCode != 0 || result.Stderr != "" {
		t.Fatalf("result = %#v, want preview success", result)
	}
	var envelope struct {
		Data struct {
			Operation string `json:"operation"`
			Mode      string `json:"mode"`
			Input     struct {
				Status                string   `json:"status"`
				DisplayName           string   `json:"displayName"`
				PartySize             int      `json:"partySize"`
				PlusOnes              []string `json:"plusOnes"`
				MessageProvided       bool     `json:"messageProvided"`
				Timezone              string   `json:"timezone"`
				QuestionnaireResponse any      `json:"questionnaireResponse"`
			} `json:"input"`
			Request struct {
				EventID string `json:"eventId"`
				RSVP    struct {
					Name             string           `json:"name"`
					Count            int              `json:"count"`
					PlusOnes         []map[string]any `json:"plusOnes"`
					MessageProvided  bool             `json:"messageProvided"`
					Status           string           `json:"status"`
					Timezone         string           `json:"timezone"`
					ShouldFollowOrgs bool             `json:"shouldFollowOrgs"`
					GuestID          any              `json:"guestId"`
				} `json:"rsvp"`
			} `json:"request"`
			Preconditions struct {
				CurrentGuest    string `json:"currentGuest"`
				EventSafeguards string `json:"eventSafeguards"`
			} `json:"preconditions"`
		} `json:"data"`
	}
	if json.Unmarshal([]byte(result.Stdout), &envelope) != nil {
		t.Fatalf("decode result: %s", result.Stdout)
	}
	if envelope.Data.Operation != "addGuest" ||
		envelope.Data.Mode != "create" ||
		envelope.Data.Input.Status != "going" ||
		envelope.Data.Input.DisplayName != "Example Attendee" ||
		envelope.Data.Input.PartySize != 2 ||
		!reflect.DeepEqual(envelope.Data.Input.PlusOnes, []string{"Guest One"}) ||
		!envelope.Data.Input.MessageProvided ||
		envelope.Data.Input.Timezone != "America/Los_Angeles" ||
		envelope.Data.Input.QuestionnaireResponse != nil {
		t.Fatalf("preview input = %#v, want normalized exact input", envelope.Data.Input)
	}
	if envelope.Data.Request.EventID != "event-example" ||
		envelope.Data.Request.RSVP.Name != "Example Attendee" ||
		envelope.Data.Request.RSVP.Count != 2 ||
		!reflect.DeepEqual(
			envelope.Data.Request.RSVP.PlusOnes,
			[]map[string]any{{"name": "Guest One"}},
		) ||
		!envelope.Data.Request.RSVP.MessageProvided ||
		envelope.Data.Request.RSVP.Status != "GOING" ||
		envelope.Data.Request.RSVP.Timezone != "America/Los_Angeles" ||
		envelope.Data.Request.RSVP.ShouldFollowOrgs ||
		envelope.Data.Request.RSVP.GuestID != nil {
		t.Fatalf("preview request = %#v, want exact redacted create request", envelope.Data.Request)
	}
	if envelope.Data.Preconditions.CurrentGuest != "absent" ||
		envelope.Data.Preconditions.EventSafeguards != "bound" {
		t.Fatalf("preview preconditions = %#v, want bound public preconditions", envelope.Data)
	}
	if call != 2 {
		t.Fatalf("request count = %d, want only two pre-reads", call)
	}
	if files.atomicWrites != 0 {
		t.Fatalf("atomic writes = %d, want no writes", files.atomicWrites)
	}
	for _, privateValue := range []string{
		"private-account",
		"private-access-token",
		"private-guest-id",
	} {
		if strings.Contains(result.Stdout+result.Stderr, privateValue) {
			t.Fatalf("output exposed private value %q", privateValue)
		}
	}
	if strings.Contains(result.Stdout+result.Stderr, "See you there") {
		t.Fatal("preview exposed private RSVP message")
	}
}

func TestExecuteRSVPSetDryRunRefreshesInMemoryWithoutPersistingCredentials(t *testing.T) {
	files := &memoryFilesystem{files: map[string][]byte{
		rsvpCredentialsPath: []byte(`{"accessToken":"private-expired-access","refreshToken":"private-refresh-token","expiresAt":"2026-08-11T23:59:00Z"}`),
	}}
	dependencies := rsvpTestDependencies(files)
	call := 0
	dependencies.HTTP = scriptedHTTP{do: func(request *http.Request) (*http.Response, error) {
		call++
		switch call {
		case 1:
			return jsonResponse(http.StatusOK, `{"access_token":"private-access-alias","id_token":"private-new-access","refresh_token":"private-new-refresh","expires_in":"3600","token_type":"Bearer"}`), nil
		case 2:
			return jsonResponse(http.StatusOK, compatibleRSVPEventResponse), nil
		case 3:
			return jsonResponse(http.StatusOK, maybeInviteResponse), nil
		default:
			t.Fatalf("unexpected request %d: %s", call, request.URL)
			return nil, nil
		}
	}}

	result := executeChecked(t, context.Background(), app.Request{Argv: []string{
		"rsvp", "set", "event-example", "--status", "interested", "--dry-run",
	}}, dependencies)
	if result.ExitCode != 0 || call != 3 {
		t.Fatalf("result = %#v, calls = %d, want refreshed dry-run preview", result, call)
	}
	if files.atomicWrites != 0 {
		t.Fatalf("credential writes = %d, want zero during dry-run", files.atomicWrites)
	}
	for _, privateValue := range []string{"private-refresh-token", "private-new-refresh", "private-new-access"} {
		if strings.Contains(result.Stdout+result.Stderr, privateValue) {
			t.Fatalf("output exposed private value %q", privateValue)
		}
	}
}

func TestExecuteRSVPSetUpdatesReviewedGuestOnceAndReturnsOnlySubmittedIntent(t *testing.T) {
	const privateGuestID = "private-existing-guest"
	files := &memoryFilesystem{files: map[string][]byte{
		rsvpCredentialsPath: []byte(rsvpCredentials),
	}}
	dependencies := rsvpTestDependencies(files)
	call := 0
	dependencies.HTTP = scriptedHTTP{do: func(request *http.Request) (*http.Response, error) {
		call++
		switch call {
		case 1, 3:
			assertRSVPRequest(
				t,
				request,
				"getEventInfo",
				`{"data":{"params":{"eventId":"event-example"},"amplitudeDeviceId":"MDEyMzQ1Njc4OWFiY2RlZg"}}`,
			)
			return jsonResponse(http.StatusOK, `{"result":{"data":{"event":{
				"rsvpsEnabled":true,
				"atCapacity":false,
				"plusOneNamesRequired":true,
				"questionnaireEnabled":true,
				"questionnaireVersions":[{},{}],
				"ticketing":null,
				"maxCountPerGuest":3,
				"maxCapacity":20,
				"remainingCapacity":1,
				"enableWaitlist":null
			}}}}`), nil
		case 2, 4:
			assertRSVPRequest(
				t,
				request,
				"getCurrentGuest",
				`{"data":{"params":{"eventId":"event-example"},"amplitudeDeviceId":"MDEyMzQ1Njc4OWFiY2RlZg"}}`,
			)
			return jsonResponse(
				http.StatusOK,
				`{"result":{"data":{"currentGuest":{"id":"`+privateGuestID+`","status":"GOING","count":1}}}}`,
			), nil
		case 5:
			assertRSVPRequest(
				t,
				request,
				"addGuest",
				webAddGuestBody("event-example", webRSVPFields{
					name: "Example Attendee", count: 2, plusOnes: `[{"name":"Guest One"}]`,
					status: "GOING", guestID: privateGuestID, timezone: "America/Los_Angeles",
					questionnaire: `{"questionnaireVersion":1,"answers":{"question-example":"Answer"}}`,
				}),
			)
			return jsonResponse(
				http.StatusOK,
				addGuestCompletion(privateGuestID, "GOING", `"privateUnclaimed":"must-not-be-returned"`),
			), nil
		default:
			t.Fatalf("unexpected post-write request %d: %s", call, request.URL)
			return nil, nil
		}
	}}
	argv := []string{
		"rsvp", "set", "event-example",
		"--status", "going",
		"--display-name", "Example Attendee",
		"--party-size", "2",
		"--plus-one", "Guest One",
		"--timezone", "America/Los_Angeles",
		"--questionnaire-response",
		`{"questionnaireVersion":1,"answers":{"question-example":"Answer"}}`,
	}

	preview := executeChecked(t,
		context.Background(),
		app.Request{Argv: append(append([]string{}, argv...), "--dry-run")},
		dependencies,
	)
	if preview.ExitCode != 0 ||
		!strings.Contains(preview.Stdout, `"mode":"update"`) ||
		!strings.Contains(preview.Stdout, `"guestId":"\u003credacted\u003e"`) {
		t.Fatalf("preview = %#v, want redacted update preview", preview)
	}
	if strings.Contains(preview.Stdout+preview.Stderr, privateGuestID) {
		t.Fatal("public preview exposed the private guest ID")
	}
	applied := executeChecked(t,
		context.Background(),
		app.Request{Argv: argv},
		dependencies,
	)

	if applied.ExitCode != 0 ||
		!strings.Contains(
			applied.Stdout,
			`"data":{"eventId":"event-example","intent":"going","submitted":true}`,
		) ||
		applied.Stderr != "" {
		t.Fatalf("applied = %#v, want minimal submitted result", applied)
	}
	if call != 5 {
		t.Fatalf("request count = %d, want four pre-reads and one mutation", call)
	}
	if files.atomicWrites != 0 {
		t.Fatalf("atomic writes = %d, want no local mutation state", files.atomicWrites)
	}
	for _, privateValue := range []string{
		privateGuestID,
		"private-account",
		"private-access-token",
		"privateUnclaimed",
		"Example Attendee",
		"Guest One",
		"question-example",
		"Answer",
	} {
		if strings.Contains(applied.Stdout+applied.Stderr, privateValue) {
			t.Fatalf("applied output exposed private submitted value %q", privateValue)
		}
	}
}

func TestExecuteRSVPSetSubmitsMaybeForExistingInvite(t *testing.T) {
	dependencies := rsvpTestDependencies(&memoryFilesystem{files: map[string][]byte{
		rsvpCredentialsPath: []byte(rsvpCredentials),
	}})
	event := compatibleRSVPEvent()
	event["disableMaybe"] = false
	event["timezone"] = "America/Los_Angeles"
	call := 0
	dependencies.HTTP = scriptedHTTP{do: func(request *http.Request) (*http.Response, error) {
		call++
		switch call {
		case 1, 4:
			return jsonResponse(http.StatusOK, rsvpEventResponse(t, event)), nil
		case 2, 5:
			return jsonResponse(http.StatusOK, maybeInviteResponse), nil
		case 3:
			if request.URL.Path == "/markEventInterest" {
				return jsonResponse(http.StatusNotFound, `{"error":{"status":"NOT_FOUND"}}`), nil
			}
			assertRSVPRequest(t, request, "addGuest",
				webAddGuestBody("event-example", webRSVPFields{
					name: "Fixture Attendee", count: 1, status: "MAYBE",
					guestID: "fixture-guest", timezone: "America/Los_Angeles",
				}))
			return jsonResponse(http.StatusOK, `{"result":{"data":{
				"isNew":false,"previousStatus":"SENT","invitedCommunityCount":0,
				"id":"fixture-guest","name":"Fixture Attendee","status":"MAYBE","count":1,
				"plusOnes":[],"linkedPlusOneFailures":[]
			}}}`), nil
		default:
			t.Fatalf("unexpected request %d: %s", call, request.URL)
			return nil, nil
		}
	}}
	argv := []string{"rsvp", "set", "event-example", "--status", "interested"}
	applied := executeChecked(t, context.Background(), app.Request{Argv: argv}, dependencies)
	if applied.ExitCode != 0 ||
		!strings.Contains(applied.Stdout, `"data":{"eventId":"event-example","intent":"interested","submitted":true}`) ||
		call != 3 {
		t.Fatalf("applied = %#v, calls = %d, want one accepted Maybe submission", applied, call)
	}

	preview := executeChecked(t, context.Background(), app.Request{Argv: append(argv, "--dry-run")}, dependencies)
	if preview.ExitCode != 0 || call != 5 ||
		!strings.Contains(preview.Stdout, `"operation":"addGuest","mode":"update","input":{"status":"interested"}`) ||
		!strings.Contains(preview.Stdout, `"status":"MAYBE"`) ||
		!strings.Contains(preview.Stdout, `"guestId":"\u003credacted\u003e"`) {
		t.Fatalf("preview = %#v, calls = %d, want redacted Maybe update with no write", preview, call)
	}
	for _, result := range []app.Result{applied, preview} {
		for _, private := range []string{"Fixture Attendee", "fixture-guest", "private-account", "private-access-token"} {
			if strings.Contains(result.Stdout+result.Stderr, private) {
				t.Fatalf("Maybe output exposed fixture data %q", private)
			}
		}
	}
}

func TestExecuteRSVPSetRejectsMaybeDisabledByHost(t *testing.T) {
	for _, dryRun := range []bool{false, true} {
		argv := []string{"rsvp", "set", "event-example", "--status", "interested"}
		if dryRun {
			argv = append(argv, "--dry-run")
		}
		dependencies := rsvpTestDependencies(&memoryFilesystem{files: map[string][]byte{
			rsvpCredentialsPath: []byte(rsvpCredentials),
		}})
		calls := 0
		dependencies.HTTP = scriptedHTTP{do: func(request *http.Request) (*http.Response, error) {
			calls++
			switch request.URL.Path {
			case "/getEventInfo":
				return jsonResponse(http.StatusOK, rsvpEventResponse(t, rsvpEventWith("disableMaybe", true))), nil
			case "/getCurrentGuest":
				return jsonResponse(http.StatusOK, maybeInviteResponse), nil
			default:
				return jsonResponse(http.StatusBadRequest, `{"error":{"status":"FAILED_PRECONDITION"}}`), nil
			}
		}}
		result := executeChecked(t, context.Background(), app.Request{Argv: argv}, dependencies)
		if result.ExitCode != 6 || calls != 1 ||
			!strings.Contains(result.Stdout, `"code":"MAYBE_NOT_ALLOWED"`) ||
			!strings.Contains(result.Stdout, `"retryable":false`) ||
			!strings.Contains(result.Stdout, "host has disabled Maybe") {
			t.Fatalf("dry run %t: result = %#v, calls = %d, want disabled Maybe failure before guest read or mutation", dryRun, result, calls)
		}
	}
}

const maybeInviteResponse = `{"result":{"data":{"currentGuest":{
	"id":"fixture-guest","name":"Fixture Attendee","status":"SENT","count":1
}}}}`

func TestExecuteRSVPSetRequiresExistingGuestBeforeHostQuestions(t *testing.T) {
	event := compatibleRSVPEvent()
	event["questionnaireEnabled"] = true
	event["questionnaireVersions"] = []any{map[string]any{"questions": []any{map[string]any{
		"id": "meal", "text": "Meal", "required": true, "type": "select",
		"options": []any{"Vegetarian"},
	}}}}
	dependencies := rsvpTestDependencies(&memoryFilesystem{files: map[string][]byte{
		rsvpCredentialsPath: []byte(rsvpCredentials),
	}})
	dependencies.HTTP = scriptedHTTP{do: func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/getEventInfo":
			return jsonResponse(http.StatusOK, rsvpEventResponse(t, event)), nil
		case "/getCurrentGuest":
			return jsonResponse(http.StatusOK, `{"result":{"data":{"currentGuest":null}}}`), nil
		default:
			t.Fatalf("unexpected mutation: %s", request.URL)
			return nil, nil
		}
	}}
	result := executeChecked(t, context.Background(), app.Request{Argv: []string{
		"rsvp", "set", "event-example", "--status", "interested",
		"--questionnaire-response", `{"questionnaireVersion":0,"answers":{"meal":"Vegetarian"}}`,
	}}, dependencies)
	if result.ExitCode != 6 ||
		!strings.Contains(result.Stdout, `"code":"MAYBE_INVITE_REQUIRED"`) ||
		strings.Contains(result.Stdout, "RSVP_HOST_QUESTIONS_REQUIRED") {
		t.Fatalf("result = %#v, want invite requirement before host questions", result)
	}
}

func TestExecuteRSVPSetRequiresExistingGuestForMaybe(t *testing.T) {
	dependencies := rsvpTestDependencies(&memoryFilesystem{files: map[string][]byte{
		rsvpCredentialsPath: []byte(rsvpCredentials),
	}})
	dependencies.HTTP = scriptedHTTP{do: func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/getEventInfo":
			return jsonResponse(http.StatusOK, compatibleRSVPEventResponse), nil
		case "/getCurrentGuest":
			return jsonResponse(http.StatusOK, `{"result":{"data":{"currentGuest":null}}}`), nil
		default:
			t.Fatalf("unexpected mutation: %s", request.URL)
			return nil, nil
		}
	}}
	result := executeChecked(t, context.Background(), app.Request{
		Argv: []string{"rsvp", "set", "event-example", "--status", "interested"},
	}, dependencies)
	if result.ExitCode != 6 || !strings.Contains(result.Stdout, `"code":"MAYBE_INVITE_REQUIRED"`) {
		t.Fatalf("result = %#v, want existing guest requirement", result)
	}
}

func TestExecuteRSVPSetAcceptsStructuredDeclineAndRequiresNoCompletionFields(t *testing.T) {
	const input = `{
		"status":"not-going",
		"displayName":"  Example  ",
		"partySize":1,
		"plusOnes":[],
		"message":"   ",
		"timezone":"America/Los_Angeles",
		"questionnaireResponse":null
	}`
	files := &memoryFilesystem{files: map[string][]byte{
		rsvpCredentialsPath: []byte(rsvpCredentials),
	}}
	dependencies := rsvpTestDependencies(files)
	call := 0
	dependencies.HTTP = scriptedHTTP{do: func(request *http.Request) (*http.Response, error) {
		call++
		switch call {
		case 1, 3:
			return jsonResponse(http.StatusOK, compatibleRSVPEventResponse), nil
		case 2, 4:
			return jsonResponse(
				http.StatusOK,
				`{"result":{"data":{"currentGuest":null}}}`,
			), nil
		case 5:
			assertRSVPRequest(
				t,
				request,
				"addGuest",
				webAddGuestBody("event-example", webRSVPFields{
					name: "Example", count: 1, status: "DECLINED", timezone: "America/Los_Angeles",
				}),
			)
			return jsonResponse(http.StatusOK, addGuestCompletion("created-guest", "DECLINED")), nil
		default:
			t.Fatalf("unexpected request %d: %s", call, request.URL)
			return nil, nil
		}
	}}
	argv := []string{"rsvp", "set", "event-example", "--input", "-"}

	preview := executeChecked(t, context.Background(), app.Request{
		Argv:  append(append([]string{}, argv...), "--dry-run"),
		Stdin: strings.NewReader(input),
	}, dependencies)
	if preview.ExitCode != 0 ||
		!strings.Contains(preview.Stdout, `"status":"not-going"`) ||
		!strings.Contains(preview.Stdout, `"messageProvided":false`) ||
		strings.Contains(preview.Stdout, `"message":`) ||
		strings.Contains(preview.Stdout, "questionnaireVersion") {
		t.Fatalf("preview = %#v, want normalized decline", preview)
	}
	applied := executeChecked(t, context.Background(), app.Request{
		Argv:  argv,
		Stdin: strings.NewReader(input),
	}, dependencies)
	if applied.ExitCode != 0 ||
		!strings.Contains(
			applied.Stdout,
			`"data":{"eventId":"event-example","intent":"not-going","submitted":true}`,
		) ||
		call != 5 {
		t.Fatalf("applied = %#v, want field-free accepted completion", applied)
	}
}

func TestExecuteRSVPSetRejectsInvalidNormalizedInputBeforeAuthenticationOrReads(t *testing.T) {
	valid := []string{
		"rsvp", "set", "event-example",
		"--status", "going",
		"--display-name", "Example",
		"--party-size", "1",
		"--timezone", "America/Los_Angeles",
	}
	cases := []struct {
		name  string
		argv  []string
		stdin string
		code  string
	}{
		{
			name: "display name required",
			argv: []string{
				"rsvp", "set", "event-example", "--status", "going",
				"--party-size", "1", "--timezone", "America/Los_Angeles",
			},
			code: "DISPLAY_NAME_INVALID",
		},
		{
			name: "display name length",
			argv: []string{
				"rsvp", "set", "event-example", "--status", "going",
				"--display-name", strings.Repeat("n", 51),
				"--party-size", "1", "--timezone", "America/Los_Angeles",
			},
			code: "DISPLAY_NAME_INVALID",
		},
		{
			name: "party count consistency",
			argv: append(append([]string{}, valid...), "--plus-one", "Guest"),
			code: "PARTY_SIZE_MISMATCH",
		},
		{
			name: "empty named plus one",
			argv: []string{
				"rsvp", "set", "event-example", "--status", "going",
				"--display-name", "Example", "--party-size", "2",
				"--plus-one", "  ", "--timezone", "America/Los_Angeles",
			},
			code: "PLUS_ONES_INVALID",
		},
		{
			name: "timezone is exact IANA value",
			argv: []string{
				"rsvp", "set", "event-example", "--status", "going",
				"--display-name", "Example", "--party-size", "1",
				"--timezone", " America/Los_Angeles ",
			},
			code: "TIMEZONE_INVALID",
		},
		{
			name: "local timezone alias is not IANA",
			argv: []string{
				"rsvp", "set", "event-example", "--status", "going",
				"--display-name", "Example", "--party-size", "1",
				"--timezone", "Local",
			},
			code: "TIMEZONE_INVALID",
		},
		{
			name: "party size rejects trailing JSON",
			argv: []string{
				"rsvp", "set", "event-example", "--status", "going",
				"--display-name", "Example", "--party-size", "1 true",
				"--timezone", "America/Los_Angeles",
			},
			code: "PARTY_SIZE_INVALID",
		},
		{
			name: "message length",
			argv: append(
				append([]string{}, valid...),
				"--message",
				strings.Repeat("m", 401),
			),
			code: "MESSAGE_INVALID",
		},
		{
			name: "declined questionnaire omission",
			argv: []string{
				"rsvp", "set", "event-example", "--status", "not-going",
				"--display-name", "Example", "--party-size", "1",
				"--timezone", "America/Los_Angeles",
				"--questionnaire-response",
				`{"questionnaireVersion":0,"answers":{}}`,
			},
			code: "QUESTIONNAIRE_RESPONSE_INVALID",
		},
		{
			name: "interest accepts no profile input",
			argv: []string{
				"rsvp", "set", "event-example", "--status", "interested",
				"--display-name", "Example",
			},
			code: "INTEREST_INPUT_INVALID",
		},
		{
			name:  "unknown structured field",
			argv:  []string{"rsvp", "set", "event-example", "--input", "-"},
			stdin: `{"status":"interested","privateUnknown":"value"}`,
			code:  "INPUT_FIELD_UNKNOWN",
		},
		{
			name: "input source conflict",
			argv: []string{
				"rsvp", "set", "event-example", "--input", "-",
				"--status", "interested",
			},
			stdin: `{"status":"interested"}`,
			code:  "INPUT_SOURCE_CONFLICT",
		},
		{
			name: "questionnaire answer type",
			argv: append(
				append([]string{}, valid...),
				"--questionnaire-response",
				`{"questionnaireVersion":0,"answers":{"question":7}}`,
			),
			code: "QUESTIONNAIRE_RESPONSE_INVALID",
		},
		{
			name: "apply flag removed",
			argv: append(append([]string{}, valid...), "--apply"),
			code: "FLAG_UNKNOWN",
		},
		{
			name: "plan flag removed",
			argv: append(append([]string{}, valid...), "--plan", "opaque"),
			code: "FLAG_UNKNOWN",
		},
		{
			name: "repeated scalar",
			argv: append(append([]string{}, valid...), "--status", "going"),
			code: "FLAG_REPEATED",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			httpCalled := false
			result := executeChecked(t, context.Background(), app.Request{
				Argv:  testCase.argv,
				Stdin: strings.NewReader(testCase.stdin),
			}, app.Dependencies{
				HTTP: scriptedHTTP{do: func(*http.Request) (*http.Response, error) {
					httpCalled = true
					return nil, errors.New("must not call HTTP")
				}},
			})
			if result.ExitCode != 2 ||
				!strings.Contains(result.Stdout, `"type":"input.invalid"`) ||
				!strings.Contains(result.Stdout, `"code":"`+testCase.code+`"`) {
				t.Fatalf("result = %#v, want input failure %s", result, testCase.code)
			}
			if httpCalled {
				t.Fatal("invalid RSVP input caused a remote read")
			}
		})
	}
}

func TestExecuteRSVPSetEnforcesReviewedEventAndGuestCompatibility(t *testing.T) {
	going := []string{
		"rsvp", "set", "event-example",
		"--status", "going",
		"--display-name", "Example",
		"--party-size", "1",
		"--timezone", "America/Los_Angeles",
	}
	withQuestionnaire := append(
		append([]string{}, going...),
		"--questionnaire-response",
		`{"questionnaireVersion":0,"answers":{}}`,
	)
	partyTwo := []string{
		"rsvp", "set", "event-example",
		"--status", "going",
		"--display-name", "Example",
		"--party-size", "2",
		"--plus-one", "Guest",
		"--timezone", "America/Los_Angeles",
	}
	notGoing := []string{
		"rsvp", "set", "event-example",
		"--status", "not-going",
		"--display-name", "Example",
		"--party-size", "1",
		"--timezone", "America/Los_Angeles",
	}
	interested := []string{"rsvp", "set", "event-example", "--status", "interested"}
	cases := []struct {
		name        string
		change      func(map[string]any)
		current     string
		argv        []string
		failureType string
		code        string
		message     string
		property    string
	}{
		{
			name: "RSVP disabled",
			change: func(event map[string]any) {
				event["rsvpsEnabled"] = false
			},
			failureType: "state.conflict",
			code:        "RSVP_EVENT_UNSUPPORTED",
			message:     "The event has rsvpsEnabled turned off.",
			property:    "rsvpsEnabled",
		},
		{
			name: "required capacity flag missing",
			change: func(event map[string]any) {
				delete(event, "atCapacity")
			},
			failureType: "contract.protocol_changed",
			code:        "RSVP_PROTOCOL_CHANGED",
		},
		{
			name: "application event",
			change: func(event map[string]any) {
				event["guestAction"] = "APPLY"
			},
			failureType: "state.conflict",
			code:        "RSVP_EVENT_UNSUPPORTED",
			message:     "The event guestAction does not support a direct RSVP. Use rsvp apply.",
			property:    "guestAction",
		},
		{
			name: "ticketed event",
			change: func(event map[string]any) {
				event["ticketing"] = map[string]any{"private": "unprojected"}
			},
			failureType: "state.conflict",
			code:        "RSVP_EVENT_UNSUPPORTED",
			message:     "The event uses ticketing.",
			property:    "ticketing",
		},
		{
			name: "standard ticket sale",
			change: func(event map[string]any) {
				event["ticketing"] = map[string]any{
					"type":     "standard",
					"mode":     "optional",
					"price":    5,
					"currency": "USD",
				}
			},
			failureType: "state.conflict",
			code:        "RSVP_EVENT_UNSUPPORTED",
			message:     "The event uses ticketing.",
			property:    "ticketing",
		},
		{
			name: "required chip-in",
			change: func(event map[string]any) {
				event["ticketing"] = map[string]any{
					"type":     "chip_in",
					"mode":     "required",
					"price":    5,
					"currency": "USD",
					"payment":  map[string]any{"venmoUsername": "private-venmo-handle"},
				}
			},
			failureType: "state.conflict",
			code:        "RSVP_EVENT_UNSUPPORTED",
			message:     "The event requires a chip-in payment.",
			property:    "ticketing",
		},
		{
			name: "unobserved null password",
			change: func(event map[string]any) {
				event["password"] = nil
			},
			failureType: "contract.protocol_changed",
			code:        "RSVP_PROTOCOL_CHANGED",
		},
		{
			name: "protected event",
			change: func(event map[string]any) {
				event["passwordProtected"] = true
			},
			failureType: "state.conflict",
			code:        "RSVP_EVENT_UNSUPPORTED",
			message:     "The event is password protected.",
			property:    "passwordProtected",
		},
		{
			name: "full waitlist does not accept going",
			change: func(event map[string]any) {
				event["atCapacity"] = true
				event["enableWaitlist"] = true
			},
			failureType: "state.conflict",
			code:        "RSVP_WAITLIST_ONLY",
			message:     "This event is full and only offers a waitlist. Going and declining are not available.",
		},
		{
			name: "waitlist blocks maybe",
			change: func(event map[string]any) {
				event["atCapacity"] = true
				event["enableWaitlist"] = true
			},
			argv:        interested,
			failureType: "state.conflict",
			code:        "RSVP_WAITLIST_ONLY",
			message:     "This event is full and only offers a waitlist. Going and declining are not available.",
		},
		{
			name: "waitlist blocks decline",
			change: func(event map[string]any) {
				event["atCapacity"] = true
				event["enableWaitlist"] = true
			},
			argv:        notGoing,
			failureType: "state.conflict",
			code:        "RSVP_WAITLIST_ONLY",
			message:     "This event is full and only offers a waitlist. Going and declining are not available.",
		},
		{
			name: "waitlist count blocks before capacity",
			change: func(event map[string]any) {
				event["enableWaitlist"] = true
				event["waitlistGuestCount"] = 2
			},
			failureType: "state.conflict",
			code:        "RSVP_WAITLIST_ONLY",
			message:     "This event is full and only offers a waitlist. Going and declining are not available.",
		},
		{
			name: "at capacity without waitlist",
			change: func(event map[string]any) {
				event["atCapacity"] = true
				event["enableWaitlist"] = false
			},
			failureType: "state.conflict",
			code:        "RSVP_EVENT_UNSUPPORTED",
			message:     "The event is at capacity.",
			property:    "atCapacity",
		},
		{
			name: "party maximum",
			change: func(event map[string]any) {
				event["maxCountPerGuest"] = 1
			},
			argv:        partyTwo,
			failureType: "state.conflict",
			code:        "RSVP_EVENT_UNSUPPORTED",
			message:     "The party is larger than maxCountPerGuest.",
			property:    "maxCountPerGuest",
		},
		{
			name: "invalid party maximum evidence",
			change: func(event map[string]any) {
				event["maxCountPerGuest"] = 0
			},
			failureType: "contract.protocol_changed",
			code:        "RSVP_PROTOCOL_CHANGED",
		},
		{
			name: "capacity snapshot incomplete",
			change: func(event map[string]any) {
				event["maxCapacity"] = 20
			},
			failureType: "state.conflict",
			code:        "RSVP_EVENT_UNSUPPORTED",
			message:     "The event has maxCapacity without remainingCapacity.",
			property:    "remainingCapacity",
		},
		{
			name: "insufficient capacity",
			change: func(event map[string]any) {
				event["remainingCapacity"] = 0
			},
			failureType: "state.conflict",
			code:        "RSVP_EVENT_UNSUPPORTED",
			message:     "The event does not have enough remainingCapacity.",
			property:    "remainingCapacity",
		},
		{
			name: "declined current guest does not reduce going capacity delta",
			change: func(event map[string]any) {
				event["remainingCapacity"] = 1
			},
			current: `{"result":{"data":{"currentGuest":{
				"id":"private-guest","status":"DECLINED","count":1
			}}}}`,
			argv:        partyTwo,
			failureType: "state.conflict",
			code:        "RSVP_EVENT_UNSUPPORTED",
			message:     "The event does not have enough remainingCapacity.",
			property:    "remainingCapacity",
		},
		{
			name: "questionnaire required",
			change: func(event map[string]any) {
				event["questionnaireEnabled"] = true
				event["questionnaireVersions"] = []any{map[string]any{}}
			},
			failureType: "state.conflict",
			code:        "RSVP_HOST_QUESTIONS_REQUIRED",
			message:     "The host requires answers before this RSVP.",
		},
		{
			name: "optional chip-in does not hide a missing questionnaire",
			change: func(event map[string]any) {
				event["questionnaireEnabled"] = true
				event["questionnaireVersions"] = []any{map[string]any{}}
				event["ticketing"] = map[string]any{
					"type":  "chip_in",
					"mode":  "optional",
					"price": 5,
				}
			},
			failureType: "state.conflict",
			code:        "RSVP_HOST_QUESTIONS_REQUIRED",
			message:     "The host requires answers before this RSVP.",
		},
		{
			name: "questionnaire versions unavailable",
			change: func(event map[string]any) {
				event["questionnaireEnabled"] = true
				event["questionnaireVersions"] = nil
			},
			argv:        withQuestionnaire,
			failureType: "state.conflict",
			code:        "RSVP_EVENT_UNSUPPORTED",
			message:     "The event questionnaireVersions are unavailable.",
			property:    "questionnaireVersions",
		},
		{
			name: "questionnaire latest version",
			change: func(event map[string]any) {
				event["questionnaireEnabled"] = true
				event["questionnaireVersions"] = []any{
					map[string]any{},
					map[string]any{},
				}
			},
			argv:        withQuestionnaire,
			failureType: "input.invalid",
			code:        "QUESTIONNAIRE_RESPONSE_INVALID",
		},
		{
			name: "questionnaire omitted when disabled",
			change: func(event map[string]any) {
				event["questionnaireEnabled"] = false
			},
			argv:        withQuestionnaire,
			failureType: "input.invalid",
			code:        "QUESTIONNAIRE_RESPONSE_INVALID",
		},
		{
			name: "existing guest count required",
			current: `{"result":{"data":{"currentGuest":{
				"id":"private-guest","status":"GOING"
			}}}}`,
			failureType: "contract.protocol_changed",
			code:        "RSVP_PROTOCOL_CHANGED",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			event := compatibleRSVPEvent()
			if testCase.change != nil {
				testCase.change(event)
			}
			current := testCase.current
			if current == "" {
				current = `{"result":{"data":{"currentGuest":null}}}`
			}
			files := &memoryFilesystem{files: map[string][]byte{
				rsvpCredentialsPath: []byte(rsvpCredentials),
			}}
			dependencies := rsvpTestDependencies(files)
			call := 0
			dependencies.HTTP = scriptedHTTP{do: func(request *http.Request) (*http.Response, error) {
				call++
				switch call {
				case 1:
					return jsonResponse(
						http.StatusOK,
						rsvpEventResponse(t, event),
					), nil
				case 2:
					return jsonResponse(http.StatusOK, current), nil
				default:
					t.Fatalf("unexpected mutation request %d: %s", call, request.URL)
					return nil, nil
				}
			}}
			argv := testCase.argv
			if argv == nil {
				argv = going
			}

			result := executeChecked(t,
				context.Background(),
				app.Request{Argv: argv},
				dependencies,
			)

			if result.ExitCode == 0 ||
				!strings.Contains(result.Stdout, `"type":"`+testCase.failureType+`"`) ||
				!strings.Contains(result.Stdout, `"code":"`+testCase.code+`"`) ||
				testCase.message != "" && !strings.Contains(result.Stdout, `"message":"`+testCase.message+`"`) ||
				testCase.property != "" && !strings.Contains(result.Stdout, `"property":"`+testCase.property+`"`) {
				t.Fatalf(
					"result = %#v, want %s/%s %s",
					result,
					testCase.failureType,
					testCase.code,
					testCase.message,
				)
			}
			if strings.Contains(result.Stdout+result.Stderr, "private-venmo-handle") {
				t.Fatal("output exposed a payment handle")
			}
			if files.atomicWrites != 0 {
				t.Fatalf("atomic writes = %d, want no writes for incompatible event", files.atomicWrites)
			}
		})
	}
}

func TestExecuteRSVPSetAllowsOptionalChipInWithoutPaymentOrTickets(t *testing.T) {
	const privateHandle = "private-venmo-handle"
	going := []string{
		"rsvp", "set", "event-example",
		"--status", "going",
		"--display-name", "Example",
		"--party-size", "1",
		"--timezone", "America/Los_Angeles",
		"--dry-run",
	}
	notGoing := []string{
		"rsvp", "set", "event-example",
		"--status", "not-going",
		"--display-name", "Example",
		"--party-size", "1",
		"--timezone", "America/Los_Angeles",
		"--dry-run",
	}
	cases := []struct {
		name   string
		event  map[string]any
		argv   []string
		status string
	}{
		{
			name: "typed optional chip-in",
			event: rsvpEventWith("ticketing", map[string]any{
				"type":     "chip_in",
				"mode":     "optional",
				"price":    5,
				"currency": "USD",
				"payment":  map[string]any{"venmoUsername": privateHandle},
			}),
			argv:   going,
			status: "GOING",
		},
		{
			name: "untyped suggested donation",
			event: rsvpEventWith("ticketing", map[string]any{
				"mode":     "optional",
				"price":    5,
				"currency": "USD",
				"payment":  map[string]any{"venmoUsername": privateHandle},
			}),
			argv:   going,
			status: "GOING",
		},
		{
			name: "optional chip-in decline omits ticketPaid",
			event: rsvpEventWith("ticketing", map[string]any{
				"type":     "chip_in",
				"mode":     "optional",
				"price":    5,
				"currency": "USD",
				"payment":  map[string]any{"venmoUsername": privateHandle},
			}),
			argv:   notGoing,
			status: "DECLINED",
		},
		{
			name: "required chip-in still allows a decline",
			event: rsvpEventWith("ticketing", map[string]any{
				"type":    "chip_in",
				"mode":    "required",
				"price":   10,
				"payment": map[string]any{"venmoUsername": privateHandle},
			}),
			argv:   notGoing,
			status: "DECLINED",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			files := &memoryFilesystem{files: map[string][]byte{
				rsvpCredentialsPath: []byte(rsvpCredentials),
			}}
			dependencies := rsvpTestDependencies(files)
			calls := 0
			dependencies.HTTP = scriptedHTTP{do: func(request *http.Request) (*http.Response, error) {
				calls++
				switch calls {
				case 1:
					return jsonResponse(http.StatusOK, rsvpEventResponse(t, testCase.event)), nil
				case 2:
					return jsonResponse(http.StatusOK, `{"result":{"data":{"currentGuest":{"id":"private-guest","status":"SENT","count":1,"name":"Example"}}}}`), nil
				default:
					t.Fatalf("dry-run dispatched %s", request.URL)
					return nil, nil
				}
			}}
			result := executeChecked(t, context.Background(), app.Request{Argv: testCase.argv}, dependencies)
			if result.ExitCode != 0 || calls != 2 {
				t.Fatalf("result = %#v, calls = %d, want optional chip-in preview", result, calls)
			}
			decoder := json.NewDecoder(strings.NewReader(result.Stdout))
			var envelope map[string]any
			if err := decoder.Decode(&envelope); err != nil {
				t.Fatalf("decode stdout: %v\n%s", err, result.Stdout)
			}
			var extra any
			if err := decoder.Decode(&extra); err != io.EOF {
				t.Fatalf("stdout has extra JSON data: %v %v", err, extra)
			}
			ticketPaid := strings.Contains(result.Stdout, `"ticketPaid":true`)
			if !strings.Contains(result.Stdout, `"operation":"addGuest"`) ||
				!strings.Contains(result.Stdout, `"status":"`+testCase.status+`"`) ||
				strings.Contains(result.Stdout+result.Stderr, privateHandle) ||
				strings.Contains(result.Stdout, "venmo") ||
				strings.Contains(result.Stdout, "private-guest") ||
				ticketPaid != (testCase.status == "GOING") {
				t.Fatalf("preview = %s, want honor-system ticketPaid only on going", result.Stdout)
			}
			wire := ""
			intent := ""
			switch testCase.name {
			case "typed optional chip-in":
				intent = "going"
				wire = webAddGuestBody("event-example", webRSVPFields{
					name: "Example", count: 1, status: "GOING", guestID: "private-guest",
					timezone: "America/Los_Angeles", ticketPaid: true,
				})
			case "optional chip-in decline omits ticketPaid", "required chip-in still allows a decline":
				intent = "not-going"
				wire = webAddGuestBody("event-example", webRSVPFields{
					name: "Example", count: 1, status: "DECLINED", guestID: "private-guest",
					timezone: "America/Los_Angeles",
				})
			default:
				return
			}
			appliedCalls := 0
			dependencies.HTTP = scriptedHTTP{do: func(request *http.Request) (*http.Response, error) {
				appliedCalls++
				switch appliedCalls {
				case 1:
					return jsonResponse(http.StatusOK, rsvpEventResponse(t, testCase.event)), nil
				case 2:
					return jsonResponse(http.StatusOK, `{"result":{"data":{"currentGuest":{"id":"private-guest","status":"SENT","count":1,"name":"Example"}}}}`), nil
				case 3:
					assertRSVPRequest(t, request, "addGuest", wire)
					status := "DECLINED"
					if intent == "going" {
						status = "GOING"
					}
					return jsonResponse(http.StatusOK, addGuestCompletion("private-guest", status)), nil
				default:
					t.Fatalf("unexpected request %d", appliedCalls)
					return nil, nil
				}
			}}
			appliedArgv := append([]string{}, testCase.argv...)
			appliedArgv = appliedArgv[:len(appliedArgv)-1]
			applied := executeChecked(t, context.Background(), app.Request{Argv: appliedArgv}, dependencies)
			if applied.ExitCode != 0 || appliedCalls != 3 ||
				!strings.Contains(applied.Stdout, `"data":{"eventId":"event-example","intent":"`+intent+`","submitted":true}`) ||
				strings.Contains(applied.Stdout+applied.Stderr, privateHandle) ||
				strings.Contains(applied.Stdout, "ticketPaid") {
				t.Fatalf("applied = %#v, calls = %d, want one submission without payment data", applied, appliedCalls)
			}
			appliedDecoder := json.NewDecoder(strings.NewReader(applied.Stdout))
			if err := appliedDecoder.Decode(&envelope); err != nil {
				t.Fatalf("decode applied stdout: %v\n%s", err, applied.Stdout)
			}
			if err := appliedDecoder.Decode(&extra); err != io.EOF {
				t.Fatalf("applied stdout has extra JSON data: %v", err)
			}
		})
	}
}

func TestExecuteRSVPSetMakesOneAttemptOnUncertainOrMalformedCompletion(t *testing.T) {
	cases := []struct {
		name        string
		response    string
		remoteError error
		failureType string
		code        string
	}{
		{
			name:        "ambiguous transport",
			remoteError: errors.New("private connection lost"),
			failureType: "remote.unavailable",
			code:        "RSVP_SUBMISSION_UNCERTAIN",
		},
		{
			name:        "unexpected Maybe completion status",
			response:    `{"result":{"data":{"id":"fixture-guest","status":"DECLINED"}}}`,
			failureType: "contract.protocol_changed",
			code:        "RSVP_PROTOCOL_CHANGED",
		},
		{
			name:        "unexpected Maybe guest identity",
			response:    `{"result":{"data":{"id":"different-fixture-guest","status":"MAYBE"}}}`,
			failureType: "contract.protocol_changed",
			code:        "RSVP_PROTOCOL_CHANGED",
		},
	}
	argv := []string{
		"rsvp", "set", "event-example",
		"--status", "interested",
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			files := &memoryFilesystem{files: map[string][]byte{
				rsvpCredentialsPath: []byte(rsvpCredentials),
			}}
			dependencies := rsvpTestDependencies(files)
			call := 0
			mutationAttempts := 0
			dependencies.HTTP = scriptedHTTP{do: func(request *http.Request) (*http.Response, error) {
				call++
				switch call {
				case 1:
					return jsonResponse(http.StatusOK, compatibleRSVPEventResponse), nil
				case 2:
					return jsonResponse(http.StatusOK, maybeInviteResponse), nil
				case 3:
					mutationAttempts++
					if testCase.remoteError != nil {
						return nil, testCase.remoteError
					}
					return jsonResponse(http.StatusOK, testCase.response), nil
				default:
					t.Fatalf("automatic retry or post-read %d: %s", call, request.URL)
					return nil, nil
				}
			}}
			applied := executeChecked(t,
				context.Background(),
				app.Request{Argv: argv},
				dependencies,
			)

			if applied.ExitCode == 0 ||
				!strings.Contains(applied.Stdout, `"type":"`+testCase.failureType+`"`) ||
				!strings.Contains(applied.Stdout, `"code":"`+testCase.code+`"`) ||
				mutationAttempts != 1 ||
				call != 3 {
				t.Fatalf(
					"applied = %#v, attempts = %d, calls = %d",
					applied,
					mutationAttempts,
					call,
				)
			}
			if strings.Contains(applied.Stdout+applied.Stderr, "private connection lost") {
				t.Fatal("uncertain result exposed private transport details")
			}
		})
	}
}

func TestExecuteRSVPSetSurfacesHostQuestionsAndKeepsDeclineOffWaitlist(t *testing.T) {
	questions := []any{map[string]any{
		"id": "meal", "text": "Meal", "required": true, "type": "select",
		"options": []any{"Vegetarian", "Chicken"},
	}}
	event := compatibleRSVPEvent()
	event["questionnaireEnabled"] = true
	event["questionnaireVersions"] = []any{map[string]any{"questions": questions}}
	dependencies := rsvpTestDependencies(&memoryFilesystem{files: map[string][]byte{
		rsvpCredentialsPath: []byte(rsvpCredentials),
	}})
	dependencies.HTTP = scriptedHTTP{do: func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/getEventInfo":
			return jsonResponse(http.StatusOK, rsvpEventResponse(t, event)), nil
		case "/getCurrentGuest":
			return jsonResponse(http.StatusOK, maybeInviteResponse), nil
		default:
			t.Fatalf("host questions dispatched %s", request.URL)
			return nil, nil
		}
	}}
	missing := executeChecked(t, context.Background(), app.Request{Argv: []string{
		"rsvp", "set", "event-example", "--status", "interested",
	}}, dependencies)
	if missing.ExitCode != 6 ||
		!strings.Contains(missing.Stdout, `"code":"RSVP_HOST_QUESTIONS_REQUIRED"`) ||
		!strings.Contains(missing.Stdout, `"prompt":"Meal"`) ||
		!strings.Contains(missing.Stdout, `"options":["Vegetarian","Chicken"]`) ||
		!strings.Contains(missing.Stdout, `"required":true`) {
		t.Fatalf("missing answers = %#v, want listed host questions", missing)
	}

	answered := executeChecked(t, context.Background(), app.Request{Argv: []string{
		"rsvp", "set", "event-example", "--status", "interested",
		"--questionnaire-response",
		`{"questionnaireVersion":0,"answers":{"meal":"Vegetarian"}}`,
		"--dry-run",
	}}, dependencies)
	if answered.ExitCode != 0 ||
		!strings.Contains(answered.Stdout, `"status":"MAYBE"`) ||
		!strings.Contains(answered.Stdout, `"questionnaireVersion":0`) ||
		!strings.Contains(answered.Stdout, `"meal":"Vegetarian"`) {
		t.Fatalf("answered preview = %#v, want Maybe preview with caller-supplied answers", answered)
	}

	full := compatibleRSVPEvent()
	full["atCapacity"] = true
	full["enableWaitlist"] = true
	dependencies.HTTP = scriptedHTTP{do: func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/getEventInfo":
			return jsonResponse(http.StatusOK, rsvpEventResponse(t, full)), nil
		case "/getCurrentGuest":
			return jsonResponse(http.StatusOK, `{"result":{"data":{"currentGuest":{"id":"fixture-guest","name":"Fixture Attendee","status":"GOING","count":1}}}}`), nil
		case "/addGuest":
			assertRSVPRequest(t, request, "addGuest", webAddGuestBody("event-example", webRSVPFields{
				name: "Example", count: 1, status: "DECLINED", guestID: "fixture-guest",
				timezone: "America/Los_Angeles",
			}))
			return jsonResponse(http.StatusOK, addGuestCompletion("fixture-guest", "DECLINED")), nil
		default:
			t.Fatalf("unexpected %s", request.URL)
			return nil, nil
		}
	}}
	declined := executeChecked(t, context.Background(), app.Request{Argv: []string{
		"rsvp", "set", "event-example", "--status", "not-going",
		"--display-name", "Example", "--party-size", "1", "--timezone", "America/Los_Angeles",
	}}, dependencies)
	if declined.ExitCode != 0 ||
		!strings.Contains(declined.Stdout, `"intent":"not-going"`) {
		t.Fatalf("going guest decline = %#v, want DECLINED distinct from waitlist removal", declined)
	}
}

func TestExecuteSchemaPublishesCompleteRSVPSurfaceAndSafety(t *testing.T) {
	type schemaEnvelope struct {
		Data struct {
			Command     string `json:"command"`
			Positionals []struct {
				Name     string `json:"name"`
				Required bool   `json:"required"`
			} `json:"positionals"`
			Flags []struct {
				Name string `json:"name"`
			} `json:"flags"`
			InputSchema struct {
				OneOf []struct {
					Required   []string `json:"required"`
					Properties map[string]struct {
						Enum      []string `json:"enum"`
						MaxLength *int     `json:"maxLength"`
					} `json:"properties"`
				} `json:"oneOf"`
			} `json:"inputSchema"`
			SuccessSchema struct {
				OneOf []json.RawMessage `json:"oneOf"`
			} `json:"successSchema"`
			FailureTypes []string `json:"failureTypes"`
			Safety       struct {
				Kind        string `json:"kind"`
				Destructive bool   `json:"destructive"`
			} `json:"safety"`
		} `json:"data"`
	}
	getResult := executeChecked(t, context.Background(), app.Request{
		Argv: []string{"schema", "rsvp.get"},
	}, app.Dependencies{})
	if getResult.ExitCode != 0 ||
		!strings.Contains(getResult.Stdout, `"command":"rsvp.get"`) ||
		!strings.Contains(getResult.Stdout, `"enum":["ready-to-send"`) ||
		!strings.Contains(getResult.Stdout, `"maybeAllowed":{"type":"boolean"}`) ||
		strings.Contains(getResult.Stdout, "guestId") ||
		strings.Contains(getResult.Stdout, "userId") {
		t.Fatalf("get schema = %#v, want private-ID-free reviewed RSVP read", getResult)
	}

	setResult := executeChecked(t, context.Background(), app.Request{
		Argv: []string{"schema", "rsvp.set"},
	}, app.Dependencies{})
	var set schemaEnvelope
	if setResult.ExitCode != 0 ||
		json.Unmarshal([]byte(setResult.Stdout), &set) != nil {
		t.Fatalf("set schema = %#v, want decodable schema", setResult)
	}
	if set.Data.Command != "rsvp.set" ||
		len(set.Data.Positionals) != 1 ||
		set.Data.Positionals[0].Name != "event-id" ||
		!set.Data.Positionals[0].Required {
		t.Fatalf("set positionals = %#v, want required event ID", set.Data.Positionals)
	}
	var flags []string
	for _, flag := range set.Data.Flags {
		flags = append(flags, flag.Name)
	}
	if !reflect.DeepEqual(flags, []string{
		"--input",
		"--status",
		"--display-name",
		"--party-size",
		"--plus-one",
		"--message",
		"--timezone",
		"--questionnaire-response",
		"--dry-run",
		"--force",
		"--no-input",
		"--pretty",
		"--non-interactive",
	}) {
		t.Fatalf("set flags = %v, want complete RSVP invocation", flags)
	}
	if len(set.Data.InputSchema.OneOf) != 3 ||
		!reflect.DeepEqual(
			set.Data.InputSchema.OneOf[0].Properties["status"].Enum,
			[]string{"going"},
		) ||
		!reflect.DeepEqual(
			set.Data.InputSchema.OneOf[1].Properties["status"].Enum,
			[]string{"not-going"},
		) ||
		!reflect.DeepEqual(
			set.Data.InputSchema.OneOf[2].Properties["status"].Enum,
			[]string{"interested"},
		) ||
		set.Data.InputSchema.OneOf[0].Properties["displayName"].MaxLength == nil ||
		*set.Data.InputSchema.OneOf[0].Properties["displayName"].MaxLength != 50 {
		t.Fatalf("set input schema = %#v, want exact three-intent input", set.Data.InputSchema)
	}
	if len(set.Data.SuccessSchema.OneOf) != 2 ||
		!strings.Contains(string(set.Data.SuccessSchema.OneOf[0]), `"MAYBE"`) ||
		strings.Contains(string(set.Data.SuccessSchema.OneOf[0]), `"markEventInterest"`) ||
		set.Data.Safety.Kind != "standard-mutation" ||
		set.Data.Safety.Destructive {
		t.Fatalf("set success/safety = %#v, want preview-or-submitted standard mutation", set.Data)
	}
	if !strings.Contains(setResult.Stdout, `"ticketPaid":{"type":"boolean"}`) ||
		strings.Contains(setResult.Stdout, `"shouldFollowOrgs","ticketPaid"`) {
		t.Fatalf("success schema = %s, want optional ticketPaid", setResult.Stdout)
	}
	for _, failureType := range []string{
		"input.invalid",
		"auth.required",
		"state.conflict",
		"remote.unavailable",
		"contract.protocol_changed",
	} {
		if !slices.Contains(set.Data.FailureTypes, failureType) {
			t.Fatalf("failure types = %v, missing %s", set.Data.FailureTypes, failureType)
		}
	}
}

const (
	rsvpCredentialsPath         = "/config/partiful/credentials.json"
	rsvpCredentials             = `{"accessToken":"private-access-token","userId":"private-account","expiresAt":"2026-08-12T02:00:00Z"}`
	compatibleRSVPEventResponse = `{"result":{"data":{"event":{
		"rsvpsEnabled":true,
		"atCapacity":false,
		"plusOneNamesRequired":false,
		"questionnaireVersions":null
	}}}}`
)

func compatibleRSVPEvent() map[string]any {
	return map[string]any{
		"rsvpsEnabled":          true,
		"atCapacity":            false,
		"plusOneNamesRequired":  false,
		"questionnaireVersions": nil,
	}
}

func rsvpEventWith(name string, value any) map[string]any {
	event := compatibleRSVPEvent()
	event[name] = value
	return event
}

func rsvpEventResponse(t *testing.T, event map[string]any) string {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"result": map[string]any{
			"data": map[string]any{
				"event": event,
			},
		},
	})
	if err != nil {
		t.Fatalf("encode event response: %v", err)
	}
	return string(body)
}

func rsvpTestDependencies(files *memoryFilesystem) app.Dependencies {
	return app.Dependencies{
		Files:           files,
		CredentialsPath: rsvpCredentialsPath,
		Now: func() time.Time {
			return time.Date(2026, time.August, 12, 0, 0, 0, 0, time.UTC)
		},
		AuthRandom: strings.NewReader(strings.Repeat("0123456789abcdef", 8)),
	}
}

type webRSVPFields struct {
	name          string
	count         int
	plusOnes      string
	status        string
	guestID       string
	timezone      string
	questionnaire string
	ticketPaid    bool
}

func webAddGuestBody(eventID string, fields webRSVPFields) string {
	plusOnes := fields.plusOnes
	if plusOnes == "" {
		plusOnes = "[]"
	}
	guest := ""
	if fields.guestID != "" {
		guest = `,"guestId":"` + fields.guestID + `"`
	}
	extra := ""
	if fields.questionnaire != "" {
		extra += `,"questionnaireResponse":` + fields.questionnaire
	}
	if fields.ticketPaid {
		extra += `,"ticketPaid":true`
	}
	return `{"data":{"params":{"eventId":"` + eventID + `","rsvp":{"_discoverSource":null,"name":"` + fields.name + `","count":` + strconv.Itoa(fields.count) + `,"plusOnes":` + plusOnes + `,"message":null,"emailInvitationId":null,"shouldFollowOrgs":false,"status":"` + fields.status + `"` + guest + `,"timezone":"` + fields.timezone + `","password":null` + extra + `}},"client":"web","amplitudeDeviceId":"MDEyMzQ1Njc4OWFiY2RlZg","amplitudeSessionId":1786492800000,"userId":"private-account"}}`
}

func addGuestCompletion(id, status string, extra ...string) string {
	tail := ""
	if len(extra) > 0 && extra[0] != "" {
		tail = "," + extra[0]
	}
	return `{"result":{"data":{"isNew":false,"id":"` + id + `","status":"` + status + `"` + tail + `}}}`
}

func assertRSVPRequest(t *testing.T, request *http.Request, operation, body string) {
	t.Helper()
	if request.Method != http.MethodPost ||
		request.URL.String() != "https://api.partiful.com/"+operation {
		t.Fatalf("request = %s %s, want %s", request.Method, request.URL, operation)
	}
	document, err := io.ReadAll(request.Body)
	if err != nil {
		t.Fatalf("read request body: %v", err)
	}
	if string(document) != body {
		t.Fatalf("request body = %s, want %s", document, body)
	}
}
