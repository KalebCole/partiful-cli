package remote

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

const contactPageFixture = `{"result":{"data":[{"id":"fixture-subject","name":"Fixture","sharedEventCount":2}],"paging":{"nextCursor":"next-page"}}}`

func TestContactsPagination(t *testing.T) {
	checkCursor := func(want string) func(*http.Request) {
		return func(request *http.Request) {
			var payload struct {
				Data struct {
					Paging struct{ Cursor string }
				}
			}
			if json.NewDecoder(request.Body).Decode(&payload) != nil || payload.Data.Paging.Cursor != want {
				t.Error("unexpected contacts cursor")
			}
		}
	}
	client := loopbackClient(t,
		httpFixture{method: http.MethodPost, path: "/getContacts", body: contactPageFixture, check: checkCursor("")},
		httpFixture{method: http.MethodPost, path: "/getContacts", body: `{"result":{"data":[],"paging":{}}}`, check: checkCursor("next-page")},
	)
	result, err := client.GetContacts(context.Background(), "fixture-access", "fixture-device")
	if err != nil || len(result.Contacts) != 1 || result.Contacts[0] != (Contact{ID: "fixture-subject", Name: "Fixture", SharedEventCount: 2}) {
		t.Fatal("did not decode and retain the data page")
	}
}

func TestContactsErrors(t *testing.T) {
	for _, test := range []struct {
		name, body string
		status     int
		want       error
	}{
		{"reviewed unauthorized", `{"error":{"message":"denied","status":"UNAUTHENTICATED"}}`, 401, ErrUnauthenticated},
		{"unreviewed unauthorized", `{}`, 401, ErrProtocolChanged},
		{"server error", `{}`, 503, ErrProtocolChanged},
		{"trailing document", contactPageFixture + `{}`, 200, ErrProtocolChanged},
		{"null cursor", `{"result":{"data":[],"paging":{"nextCursor":null}}}`, 200, ErrProtocolChanged},
		{"empty continuation", `{"result":{"data":[],"paging":{"nextCursor":"next-page"}}}`, 200, ErrProtocolChanged},
		{"nonempty terminal", `{"result":{"data":[{}],"paging":{}}}`, 200, ErrProtocolChanged},
		{"invalid contact", `{"result":{"data":[{}],"paging":{"nextCursor":"next-page"}}}`, 200, ErrProtocolChanged},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := loopbackClient(t, httpFixture{method: http.MethodPost, path: "/getContacts", body: test.body, status: test.status})
			result, err := client.GetContacts(context.Background(), "fixture-access", "fixture-device")
			checkRemoteError(t, err, test.want)
			if len(result.Contacts) != 0 {
				t.Error("returned a partial contact catalog")
			}
		})
	}
	t.Run("repeated cursor", func(t *testing.T) {
		page := httpFixture{method: http.MethodPost, path: "/getContacts", body: contactPageFixture}
		client := loopbackClient(t, page, page)
		result, err := client.GetContacts(context.Background(), "fixture-access", "fixture-device")
		checkRemoteError(t, err, ErrProtocolChanged)
		if len(result.Contacts) != 0 {
			t.Error("returned a partial contact catalog after a repeated cursor")
		}
	})
}
