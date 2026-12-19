package remote

import (
	"context"
	"net/http"
	"testing"
)

func testMutationDispatch(t *testing.T, method, path, success, drift string, call func(Client) error) {
	t.Helper()
	for _, test := range []struct {
		name        string
		status      int
		body        string
		contentType string
		truncated   bool
		want        error
	}{
		{name: "success", body: success},
		{name: "client error", status: http.StatusBadRequest, body: success, want: ErrProtocolChanged},
		{name: "server error", status: http.StatusServiceUnavailable, body: success, want: ErrProtocolChanged},
		{name: "redirect not followed", status: http.StatusTemporaryRedirect, body: success, want: ErrProtocolChanged},
		{name: "interrupted response", body: `{`, truncated: true, want: ErrUnavailable},
		{name: "wrong media type", body: success, contentType: "text/plain", want: ErrProtocolChanged},
		{name: "protocol drift", body: drift, want: ErrProtocolChanged},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := loopbackClient(t, httpFixture{method: method, path: path, status: test.status, body: test.body, contentType: test.contentType, truncated: test.truncated})
			checkRemoteError(t, call(client), test.want)
		})
	}
}

func TestCreateTextBlastDispatch(t *testing.T) {
	testMutationDispatch(t, http.MethodPost, "/createTextBlast", `{"result":{"ok":true}}`, `{"data":null}`, func(client Client) error {
		return client.CreateTextBlast(context.Background(), "fixture-access", "fixture-device", "fixture-subject", CreateTextBlastParams{EventID: "event-example"})
	})
}

func TestCreateTextBlastCompletion(t *testing.T) {
	for _, test := range []struct {
		name, body string
		want       error
	}{
		{"alternate envelope", `{"data":true}`, nil},
		{"null result", `{"result":null}`, ErrProtocolChanged},
		{"missing completion", `{}`, ErrProtocolChanged},
		{"invalid document", `[]`, ErrProtocolChanged},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := loopbackClient(t, httpFixture{method: http.MethodPost, path: "/createTextBlast", body: test.body})
			checkRemoteError(t, client.CreateTextBlast(context.Background(), "fixture-access", "fixture-device", "fixture-subject", CreateTextBlastParams{}), test.want)
		})
	}
}
