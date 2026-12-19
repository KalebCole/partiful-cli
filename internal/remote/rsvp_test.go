package remote

import (
	"context"
	"net/http"
	"testing"
)

func TestGetCurrentGuest(t *testing.T) {
	for _, test := range []struct {
		name, guest string
		status      int
		present     bool
		want        error
	}{
		{name: "existing guest", guest: `{"id":"guest-example","name":"Fixture","status":"GOING","count":2}`, present: true},
		{name: "no guest", guest: `null`},
		{name: "unknown status", guest: `{"id":"guest-example","status":"NEW"}`, want: ErrProtocolChanged},
		{name: "invalid count", guest: `{"id":"guest-example","status":"GOING","count":null}`, want: ErrProtocolChanged},
		{name: "client error", guest: `null`, status: 401, want: ErrProtocolChanged},
		{name: "server error", guest: `null`, status: 503, want: ErrProtocolChanged},
	} {
		t.Run(test.name, func(t *testing.T) {
			body := `{"result":{"data":{"currentGuest":` + test.guest + `}}}`
			client := loopbackClient(t, httpFixture{method: http.MethodPost, path: "/getCurrentGuest", body: body, status: test.status})
			guest, err := client.GetCurrentGuest(context.Background(), "fixture-access", "fixture-device", "event-example")
			checkRemoteError(t, err, test.want)
			if guest.Present != test.present || test.present && (guest.ID != "guest-example" || guest.Status != "GOING" || guest.Count == nil || *guest.Count != 2) {
				t.Error("unexpected current guest projection")
			}
		})
	}
}

func TestAddGuestDispatch(t *testing.T) {
	guestID := "guest-example"
	params := AddGuestParams{EventID: "event-example", RSVP: RSVPDraft{GuestID: &guestID, Status: "GOING", Count: 1}}
	testMutationDispatch(t, http.MethodPost, "/addGuest", `{"result":{"data":{"id":"guest-example","status":"GOING"}}}`, `{"result":{"data":{"id":"wrong-guest","status":"GOING"}}}`, func(client Client) error {
		return client.AddGuest(context.Background(), "fixture-access", "fixture-device", "fixture-subject", 1, params)
	})
}
