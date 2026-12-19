package remote

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

type loopbackTransport struct {
	target    *url.URL
	transport http.RoundTripper
}

func (transport loopbackTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	local := request.Clone(request.Context())
	local.URL.Scheme, local.URL.Host = transport.target.Scheme, transport.target.Host
	local.Host = ""
	query := local.URL.Query()
	query.Del("key")
	local.URL.RawQuery = query.Encode()
	return transport.transport.RoundTrip(local)
}

type httpFixture struct {
	method, path string
	status       int
	body         string
	check        func(*http.Request)
	contentType  string
	truncated    bool
}

func loopbackClient(t *testing.T, fixtures ...httpFixture) Client {
	t.Helper()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		index := int(calls.Add(1)) - 1
		if index >= len(fixtures) {
			t.Error("unexpected extra HTTP dispatch")
			writer.WriteHeader(http.StatusInternalServerError)
			return
		}
		fixture := fixtures[index]
		if request.Method != fixture.method || request.URL.Path != fixture.path {
			t.Error("unexpected HTTP method or path")
		}
		if fixture.check != nil {
			fixture.check(request)
		}
		contentType := fixture.contentType
		if contentType == "" {
			contentType = "application/json; charset=utf-8"
		}
		writer.Header().Set("Content-Type", contentType)
		if fixture.truncated {
			writer.Header().Set("Content-Length", "100")
		}
		if fixture.status == http.StatusTemporaryRedirect {
			writer.Header().Set("Location", "/unexpected-redirect")
		}
		status := fixture.status
		if status == 0 {
			status = http.StatusOK
		}
		writer.WriteHeader(status)
		_, _ = io.WriteString(writer, fixture.body)
	}))
	t.Cleanup(func() {
		server.Close()
		if got := int(calls.Load()); got != len(fixtures) {
			t.Errorf("HTTP dispatch count = %d, want %d", got, len(fixtures))
		}
	})
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal("could not parse loopback fixture URL")
	}
	return Client{HTTP: NewHTTPClient(loopbackTransport{target, server.Client().Transport})}
}

func checkRemoteError(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Errorf("unexpected error category; want %v", want)
	}
}

func TestEventCatalog(t *testing.T) {
	for _, test := range []struct {
		name, path string
		call       func(Client, context.Context, string, string) (EventCatalog, error)
	}{
		{"upcomingEvents", "/getMyUpcomingEventsForHomePage", Client.GetUpcomingEvents},
		{"pastEvents", "/getMyPastEventsForHomePage", Client.GetPastEvents},
	} {
		t.Run(test.name, func(t *testing.T) {
			body := `{"result":{"data":{"` + test.name + `":[{"id":"event-example","title":"Fixture","status":"PUBLISHED","endDate":null,"ownerIds":["fixture-subject"],"guest":{"status":"GOING"}}]}}}`
			client := loopbackClient(t, httpFixture{method: http.MethodPost, path: test.path, body: body})
			catalog, err := test.call(client, context.Background(), "fixture-access", "fixture-device")
			if err != nil || len(catalog.Events) != 1 || catalog.PayloadSHA256 != sha256.Sum256([]byte(body)) {
				t.Fatal("catalog did not decode exactly one event and its payload digest")
			}
			event := catalog.Events[0]
			if event.ID != "event-example" || event.Title == nil || *event.Title != "Fixture" || event.End != nil || !event.OwnerIDsPresent || len(event.OwnerIDs) != 1 || !event.GuestPresent || event.GuestStatus == nil || *event.GuestStatus != "GOING" {
				t.Fatal("unexpected event projection")
			}
		})
	}
}

func TestEventCatalogFailsClosed(t *testing.T) {
	for _, test := range []struct {
		name, body, contentType string
		status                  int
		want                    error
	}{
		{name: "server error", status: 503, want: ErrProtocolChanged},
		{name: "non-JSON", contentType: "text/plain", body: `{}`, want: ErrProtocolChanged},
		{name: "invalid UTF-8", body: "\xff", want: ErrProtocolChanged},
		{name: "trailing JSON", body: `{} {}`, want: ErrProtocolChanged},
		{name: "missing data", body: `{"result":{}}`, want: ErrProtocolChanged},
		{name: "null event list", body: `{"result":{"data":{"upcomingEvents":null}}}`, want: ErrProtocolChanged},
		{name: "unknown guest status", body: `{"result":{"data":{"upcomingEvents":[{"id":"event-example","guest":{"status":"NEW"}}]}}}`, want: ErrProtocolChanged},
		{name: "body limit", body: strings.Repeat(" ", maximumEventListBytes+1), want: ErrEventListBoundExceeded},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := loopbackClient(t, httpFixture{method: http.MethodPost, path: "/getMyUpcomingEventsForHomePage", status: test.status, body: test.body, contentType: test.contentType})
			result, err := client.GetUpcomingEvents(context.Background(), "fixture-access", "fixture-device")
			checkRemoteError(t, err, test.want)
			if len(result.Events) != 0 {
				t.Error("returned a partial event catalog")
			}
		})
	}
}

func TestEventInfo(t *testing.T) {
	const body = `{"result":{"data":{"event":{"id":"event-example","title":"Fixture","status":"PUBLISHED","startDate":"2026-01-02T03:04:05Z","image":null,"displaySettings":{},"guestCount":2,"hasGuests":true,"guestAction":"APPLY","rsvpsEnabled":true,"questionnaireEnabled":true,"ticketing":{"type":"chip_in","mode":"optional","price":7,"currency":"USD","payment":{}},"ownerIds":["fixture-subject"],"maxCapacity":null,"remainingCapacity":3,"waitlistGuestCount":0,"enableWaitlist":null,"password":null,"questionnaireVersions":[{"questions":[{"id":"question-example","text":"Pick one","required":true,"type":"select","options":["First",{"label":"Second"}]}]}]}}}}`
	client := loopbackClient(t, httpFixture{method: http.MethodPost, path: "/getEventInfo", body: body})
	event, err := client.GetEventInfo(context.Background(), "fixture-access", "fixture-device", "event-example")
	if err != nil || event.Title == nil || *event.Title != "Fixture" || event.GuestCount.Value != 2 || !event.HasGuests.Value {
		t.Fatal("event detail did not decode")
	}
	safeguards := event.Safeguards
	if safeguards.GuestAction.Value != "APPLY" || safeguards.Ticketing.Class != TicketingOptionalChipIn || safeguards.MaxCapacity.State != FieldNull || safeguards.RemainingCapacity.Value != 3 || safeguards.Password.State != FieldNull || safeguards.HostQuestionsState != HostQuestionsListed {
		t.Fatal("event safeguards did not decode")
	}
	if questions := safeguards.HostQuestions; len(questions) != 1 || !questions[0].Required || strings.Join(questions[0].Options, ",") != "First,Second" {
		t.Fatal("question options did not decode")
	}
}

func TestEventInfoErrors(t *testing.T) {
	for _, test := range []struct {
		name, body string
		status     int
		want       error
	}{
		{"not found", `{"error":{"status":"NOT_FOUND","message":"not found"}}`, 404, ErrEventNotFound},
		{"unreviewed 404", `{"error":{"status":"UNKNOWN","message":"not found"}}`, 404, ErrProtocolChanged},
		{"server error", `{}`, 500, ErrProtocolChanged},
		{"missing event", `{"result":{"data":{}}}`, 200, ErrProtocolChanged},
		{"unknown guest action", `{"result":{"data":{"event":{"guestAction":"NEW"}}}}`, 200, ErrProtocolChanged},
		{"invalid ticketing price", `{"result":{"data":{"event":{"ticketing":{"price":[]}}}}}`, 200, ErrProtocolChanged},
		{"invalid capacity", `{"result":{"data":{"event":{"guestCount":"two"}}}}`, 200, ErrProtocolChanged},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := loopbackClient(t, httpFixture{method: http.MethodPost, path: "/getEventInfo", status: test.status, body: test.body})
			_, err := client.GetEventInfo(context.Background(), "fixture-access", "fixture-device", "event-example")
			checkRemoteError(t, err, test.want)
		})
	}
}
